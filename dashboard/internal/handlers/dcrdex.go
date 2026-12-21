// Copyright (c) 2015-2025 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"dcrpulse/internal/config"
	"dcrpulse/internal/dexassets"
	"dcrpulse/internal/middleware"
	"dcrpulse/internal/rpc"
	"dcrpulse/internal/services"
	"dcrpulse/internal/utils"
	"dcrpulse/pkg/bisonw"
	"dcrpulse/pkg/exchangerate"

	pb "decred.org/dcrwallet/v5/rpc/walletrpc"
	"github.com/decred/dcrd/chaincfg/chainhash"
	"github.com/decred/dcrd/dcrutil/v4"
	"github.com/gorilla/websocket"
)

// dexAccountName is the dedicated dcrwallet account DCRDEX trades from.
const dexAccountName = services.DexAccountName

// DcrdexStatus reports reachability and versions of the backend-only bisonw
// daemon. Richer onboarding state (initialized/logged-in/registered) is added
// alongside the init/login routes.
type DcrdexStatus struct {
	Reachable     bool   `json:"reachable"`
	Initialized   bool   `json:"initialized"`
	Unlocked      bool   `json:"unlocked"`
	SeedBackedUp  bool   `json:"seedBackedUp"`
	Stage         string `json:"stage"` // unavailable | needs-init | needs-unlock | ready
	BisonwVersion string `json:"bisonwVersion,omitempty"`
	RPCServerVer  string `json:"rpcServerVersion,omitempty"`
	Error         string `json:"error,omitempty"`
	// Message is a friendly explanation for the "unavailable" stage (daemon
	// down or still starting); the UI shows it instead of the raw Error.
	Message string `json:"message,omitempty"`
}

// GetDcrdexStatusHandler reports whether the bisonw RPC server is reachable and
// its versions, via the version route (no app initialization required).
func GetDcrdexStatusHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	st := DcrdexStatus{Initialized: dcrdexInitialized(), SeedBackedUp: dcrdexSeedBackedUp()}
	st.Unlocked = rpc.DcrdexUnlocked()

	client, err := rpc.DcrdexClient()
	if err != nil {
		st.Stage = "unavailable"
		st.Error = err.Error()
		hctx, hcancel := context.WithTimeout(r.Context(), 2*time.Second)
		st.Message = services.DaemonStartupHint(hctx, services.LogComponentDcrdex).Message
		hcancel()
		json.NewEncoder(w).Encode(st)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()

	v, err := client.Version(ctx)
	if err != nil {
		st.Stage = "unavailable"
		st.Error = err.Error()
		st.Message = services.DaemonStartupHint(ctx, services.LogComponentDcrdex).Message
		json.NewEncoder(w).Encode(st)
		return
	}

	st.Reachable = true
	if v.Bisonw != nil {
		st.BisonwVersion = v.Bisonw.VersionString
	}
	if v.RPCServerVersion != nil {
		st.RPCServerVer = formatSemver(v.RPCServerVersion.Major, v.RPCServerVersion.Minor, v.RPCServerVersion.Patch)
	}
	// A bisonw restart kills sessions server-side; verify before reporting
	// unlocked so the UI flips to needs-unlock on the next poll.
	if st.Unlocked {
		if web, werr := rpc.DcrdexWebClient(); werr == nil {
			if valid, verr := web.SessionValid(ctx); verr == nil {
				st.Unlocked = valid
			}
		}
	}
	switch {
	case !st.Initialized:
		st.Stage = "needs-init"
	case !st.Unlocked:
		st.Stage = "needs-unlock"
	default:
		if has, herr := client.HasWallet(ctx, bisonw.AssetDCR); herr == nil && !has {
			st.Stage = "needs-wallet"
		} else {
			st.Stage = "ready"
		}
	}
	json.NewEncoder(w).Encode(st)
}

// dexWalletCfg loads the active wallet's per-wallet config. DEX onboarding state
// is per wallet: each wallet has its own bisonw appdata, app seed, accounts, and
// bonds, so a freshly-switched wallet resolves to its own init/backup state.
func dexWalletCfg() (*config.WalletCfg, error) {
	net, err := services.CurrentNetwork(context.Background())
	if err != nil {
		return nil, err
	}
	return config.LoadWalletCfg(net, services.CurrentWalletName())
}

func dcrdexInitialized() bool {
	cfg, err := dexWalletCfg()
	if err != nil {
		return false
	}
	var b bool
	cfg.Get(config.KeyDcrdexInitialized, &b)
	return b
}

func setDcrdexInitialized() error {
	cfg, err := dexWalletCfg()
	if err != nil {
		return err
	}
	if err := cfg.Set(config.KeyDcrdexInitialized, true); err != nil {
		return err
	}
	return cfg.Save()
}

func dcrdexSeedBackedUp() bool {
	cfg, err := dexWalletCfg()
	if err != nil {
		return false
	}
	var b bool
	cfg.Get(config.KeyDcrdexSeedBackedUp, &b)
	return b
}

func setDcrdexSeedBackedUp(v bool) error {
	cfg, err := dexWalletCfg()
	if err != nil {
		return err
	}
	if err := cfg.Set(config.KeyDcrdexSeedBackedUp, v); err != nil {
		return err
	}
	return cfg.Save()
}

func formatSemver(major, minor, patch uint32) string {
	return fmt.Sprintf("%d.%d.%d", major, minor, patch)
}

type dcrdexAuthRequest struct {
	AppPass string `json:"appPass"`
	Seed    string `json:"seed,omitempty"`
}

// InitDcrdexHandler initializes bisonw with a user-supplied app password
// (optionally restoring from a seed) over the webserver, which also opens the
// cookie session. bisonw keeps the password; the dashboard keeps none.
func InitDcrdexHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if rejectWatchOnly(w, r) {
		return
	}
	if ready, reason := services.WalletReady(r.Context()); !ready {
		http.Error(w, reason, http.StatusServiceUnavailable)
		return
	}
	var req dcrdexAuthRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.AppPass == "" {
		http.Error(w, "appPass is required", http.StatusBadRequest)
		return
	}
	web, err := rpc.DcrdexWebClient()
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if err := web.InitApp(ctx, req.AppPass, req.Seed); err != nil {
		dexWriteErr(w, err)
		return
	}
	go ensureDexWalletSettings()
	go applyExchangeRatesToDex()
	if err := setDcrdexInitialized(); err != nil {
		dexcLog.Errorf("persist initialized flag: %v", err)
	}
	// A restored seed is already backed up by definition; a freshly generated one
	// is not, so the unlock nag prompts the user to back it up.
	if err := setDcrdexSeedBackedUp(req.Seed != ""); err != nil {
		dexcLog.Errorf("persist seed-backed-up flag: %v", err)
	}
	json.NewEncoder(w).Encode(map[string]bool{"ok": true})
}

// UnlockDcrdexHandler opens the webserver session with the supplied app
// password; bisonw caches it server-side, the dashboard keeps none.
func UnlockDcrdexHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	var req dcrdexAuthRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.AppPass == "" {
		http.Error(w, "appPass is required", http.StatusBadRequest)
		return
	}
	web, err := rpc.DcrdexWebClient()
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if err := web.Login(ctx, req.AppPass); err != nil {
		dexWriteErr(w, err)
		return
	}
	// Reconnects the wallet in bisonw, so it runs off the response.
	go ensureDexWalletSettings()
	go applyExchangeRatesToDex()
	json.NewEncoder(w).Encode(map[string]bool{"ok": true})
}

// LockDcrdexHandler locks bisonw. The webserver logout also revokes every
// session and bisonw's cached password; with no session left (dashboard
// restarted), the password-free RPC logout still forces a real lock.
func LockDcrdexHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	// Logout refuses (and locks nothing) while any order is still active; the
	// refusal must reach the user instead of a pretend lock.
	if web, err := rpc.DcrdexWebClient(); err == nil && web.LoggedIn() {
		err := web.Logout(ctx)
		if err == nil {
			json.NewEncoder(w).Encode(map[string]bool{"ok": true})
			return
		}
		if !errors.Is(err, bisonw.ErrDexLocked) {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		// Session died underneath us; the RPC lock below still applies.
	}
	if client, err := rpc.DcrdexClient(); err == nil {
		if err := client.Logout(ctx); err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
	}
	json.NewEncoder(w).Encode(map[string]bool{"ok": true})
}

// CreateDcrdexWalletHandler configures DCRDEX's Decred wallet against the
// dashboard's dcrwallet. It ensures a dedicated `dex` account exists (creating
// it with the supplied wallet passphrase if missing), then registers the
// dcrwalletRPC wallet in bisonw. Requires the DEX session to be unlocked.
func CreateDcrdexWalletHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if ready, reason := services.WalletReady(r.Context()); !ready {
		http.Error(w, reason, http.StatusServiceUnavailable)
		return
	}
	var req struct {
		WalletPass string `json:"walletPass"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.WalletPass == "" {
		http.Error(w, "walletPass is required", http.StatusBadRequest)
		return
	}
	web, ok := dexWebSession(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()

	walletPass := []byte(req.WalletPass)
	defer utils.Zero(walletPass)
	req.WalletPass = ""
	if err := ensureDexAccount(ctx, walletPass); err != nil {
		http.Error(w, "dex account: "+err.Error(), http.StatusBadGateway)
		return
	}

	cfg, err := dexDCRWalletCfg()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if err := web.NewWallet(ctx, bisonw.AssetDCR, bisonw.WalletTypeDcrwalletRPC, cfg.ConfigMap(), string(walletPass)); err != nil {
		dexWriteErr(w, err)
		return
	}
	json.NewEncoder(w).Encode(map[string]bool{"ok": true})
}

// dexDCRWalletCfg builds the dcrwalletRPC settings bisonw reaches dcrwallet
// with, taking the credentials from the dashboard's own dcrwallet connection.
// Host, port and certificate resolve inside the bisonw container.
func dexDCRWalletCfg() (bisonw.DCRWalletRPCConfig, error) {
	cfg := bisonw.DCRWalletRPCConfig{
		Account:   dexAccountName,
		Username:  rpc.WalletConfig.RPCUser,
		Password:  rpc.WalletConfig.RPCPassword,
		RPCListen: utils.EnvOr("DCRWALLET_RPC_HOST", rpc.WalletConfig.RPCHost) + ":" + utils.EnvOr("DCRWALLET_RPC_PORT", rpc.WalletConfig.RPCPort),
		RPCCert:   utils.EnvOr("DCRDEX_DCRWALLET_CERT", rpc.WalletConfig.RPCCert),
	}
	if cfg.Username == "" || cfg.Password == "" {
		return cfg, fmt.Errorf("dcrwallet RPC credentials are not configured")
	}
	return cfg, nil
}

// ErrDexLockedForPassphrase asks the caller to unlock DCRDEX first. bisonw
// stores the wallet passphrase, and updating it needs the app password, so
// rotating with DCRDEX locked would leave the two out of step.
var ErrDexLockedForPassphrase = errors.New("unlock DCRDEX before changing the wallet passphrase, so its stored wallet password can be updated too")

// ErrDexWalletPassphraseStale reports that the wallet passphrase was changed but
// bisonw still holds the previous one. Not recoverable by retrying the change:
// the wallet passphrase has already moved on.
var ErrDexWalletPassphraseStale = errors.New("the wallet passphrase was changed, but the DCRDEX wallet still holds the previous one and must be reconfigured")

// ErrDexWrongAppPassword rejects the DCRDEX app password supplied with a
// passphrase change. Raised before the change, so nothing has moved yet.
var ErrDexWrongAppPassword = errors.New("wrong DCRDEX app password")

// dexWalletPassphraseGate reports whether a wallet passphrase change may go
// ahead. Called before the change, which cannot be undone. Only one state
// blocks: bisonw holds a DCR wallet but is locked and no app password was
// given, so the new passphrase could not be handed to it afterwards. A
// provided app password opens a session instead; didLogin tells the caller to
// log back out once the sync is done. When DCRDEX is already unlocked the app
// password is deliberately not verified: the session authorizes the sync.
func dexWalletPassphraseGate(ctx context.Context, dexAppPass string) (didLogin bool, err error) {
	client, err := rpc.DcrdexClient()
	if err != nil {
		return false, nil // not deployed here
	}
	has, err := client.HasWallet(ctx, bisonw.AssetDCR)
	if err != nil {
		// bisonw is unreachable, so whether a wallet exists is unknown. Blocking
		// a wallet operation on an optional daemon that is down is too strict.
		dexcLog.Warnf("could not check for a dcr wallet before the passphrase change: %v", err)
		return false, nil
	}
	if !has {
		return false, nil
	}
	if rpc.DcrdexUnlocked() {
		return false, nil
	}
	if dexAppPass == "" {
		return false, ErrDexLockedForPassphrase
	}
	web, err := rpc.DcrdexWebClient()
	if err != nil {
		return false, ErrDexLockedForPassphrase
	}
	if err := web.Login(ctx, dexAppPass); err != nil {
		dexcLog.Warnf("DCRDEX login for the passphrase change failed: %v", err)
		return false, ErrDexWrongAppPassword
	}
	return true, nil
}

// dexPassphraseLogout closes the session dexWalletPassphraseGate opened, so a
// passphrase change never leaves DCRDEX more unlocked than the user had it.
// Runs on its own deadline: the request context may already be spent.
func dexPassphraseLogout() {
	web, err := rpc.DcrdexWebClient()
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := web.Logout(ctx); err != nil {
		dexcLog.Warnf("could not log DCRDEX back out after the passphrase change: %v", err)
	}
}

// syncDexWalletPassphrase hands bisonw the new wallet passphrase. Runs after a
// successful change; the gate above has already established that DCRDEX is
// unlocked if it holds a wallet.
func syncDexWalletPassphrase(ctx context.Context, newPass string) error {
	client, err := rpc.DcrdexClient()
	if err != nil {
		return nil
	}
	has, err := client.HasWallet(ctx, bisonw.AssetDCR)
	if err != nil || !has {
		return nil
	}
	if !rpc.DcrdexUnlocked() {
		return ErrDexWalletPassphraseStale
	}
	web, err := rpc.DcrdexWebClient()
	if err != nil {
		return ErrDexWalletPassphraseStale
	}
	// Reconfiguring replaces the config wholesale, so carry the stored one over
	// untouched and change only the password.
	stored, err := web.WalletSettings(ctx, bisonw.AssetDCR)
	if err != nil {
		// The error can carry the response body, which holds credentials.
		dexcLog.Warn("could not read dcr wallet settings; see the bisonw log")
		return ErrDexWalletPassphraseStale
	}
	if err := web.ReconfigureWallet(ctx, bisonw.AssetDCR, bisonw.WalletTypeDcrwalletRPC, stored, newPass); err != nil {
		dexcLog.Errorf("update dcr wallet password: %v", err)
		return ErrDexWalletPassphraseStale
	}
	dexcLog.Info("dcr wallet password updated")
	return nil
}

// applyExchangeRatesToDex repeats the exchange-rates setting once bisonw has
// a session, since toggling its rate sources needs one. It runs after the
// handler returns, so it has its own context.
func applyExchangeRatesToDex() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	services.ApplyExchangeRates(ctx)
}

// ensureDexWalletSettings pushes the dcrwalletRPC settings to bisonw when its
// stored copy differs from this deployment. Best effort; failures are logged
// and retried on the next unlock.
func ensureDexWalletSettings() {
	want, err := dexDCRWalletCfg()
	if err != nil {
		dexcLog.Warnf("check dcr wallet settings: %v", err)
		return
	}
	// Runs after the handler returns, so it needs its own context.
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// Only push credentials the dashboard's own connection proves work.
	if ready, reason := services.WalletReady(ctx); !ready {
		dexcLog.Infof("skip dcr wallet settings check: %s", reason)
		return
	}

	client, err := rpc.DcrdexClient()
	if err != nil {
		dexcLog.Warnf("check dcr wallet settings: %v", err)
		return
	}
	// Nothing to reconcile until the wallet has been created.
	has, err := client.HasWallet(ctx, bisonw.AssetDCR)
	if err != nil {
		dexcLog.Warnf("check dcr wallet settings: %v", err)
		return
	}
	if !has {
		return
	}
	web, err := rpc.DcrdexWebClient()
	if err != nil {
		dexcLog.Warnf("check dcr wallet settings: %v", err)
		return
	}
	stored, err := web.WalletSettings(ctx, bisonw.AssetDCR)
	if err != nil {
		// The error can carry the response body, which holds credentials.
		dexcLog.Warn("could not read dcr wallet settings; see the bisonw log")
		return
	}

	// Reconfiguring replaces the map wholesale; carry over the keys the
	// dashboard does not own.
	merged := make(map[string]string, len(stored)+len(want.ConfigMap()))
	for k, v := range stored {
		merged[k] = v
	}
	var drifted []string
	for k, v := range want.ConfigMap() {
		if merged[k] != v {
			drifted = append(drifted, k)
		}
		merged[k] = v
	}
	if len(drifted) == 0 {
		return
	}
	sort.Strings(drifted)
	// Log key names only; the values are credentials.
	dexcLog.Errorf("dcr wallet settings are stale (%s), updating", strings.Join(drifted, ", "))
	if err := web.ReconfigureWallet(ctx, bisonw.AssetDCR, bisonw.WalletTypeDcrwalletRPC, merged, ""); err != nil {
		dexcLog.Errorf("update dcr wallet settings: %v", err)
		return
	}
	dexcLog.Info("dcr wallet settings updated")
}

// ensureDexAccount makes sure the dedicated `dex` account exists in dcrwallet,
// creating it (with the wallet passphrase) if not present.
func ensureDexAccount(ctx context.Context, passphrase []byte) error {
	accts, err := services.FetchAllAccounts(ctx)
	if err != nil {
		return err
	}
	for _, a := range accts {
		if a.AccountName == dexAccountName {
			return nil
		}
	}
	_, err = services.CreateAccount(ctx, dexAccountName, passphrase)
	return err
}

// DcrdexWalletInfo is the read-only view of DCRDEX's Decred wallet used by the
// registration screen to show funding status. The balance is converted to DCR
// in the backend with dcrutil.
type DcrdexWalletInfo struct {
	Configured   bool    `json:"configured"`
	AvailableDcr float64 `json:"availableDcr"`
	Address      string  `json:"address"`
	Synced       bool    `json:"synced"`
	SyncProgress float32 `json:"syncProgress"`
}

// GetDcrdexWalletHandler returns the DCRDEX Decred wallet's available balance
// (in DCR) and deposit address, so the user can fund it before posting a bond.
func GetDcrdexWalletHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	client, ok := dexClient(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	raw, err := client.Wallets(ctx)
	if err != nil {
		dexWriteErr(w, err)
		return
	}
	var states []struct {
		AssetID      uint32  `json:"assetID"`
		Address      string  `json:"address"`
		Synced       bool    `json:"synced"`
		SyncProgress float32 `json:"syncProgress"`
		Balance      struct {
			Available uint64 `json:"available"`
		} `json:"balance"`
	}
	if err := json.Unmarshal(raw, &states); err != nil {
		http.Error(w, "decode wallets: "+err.Error(), http.StatusBadGateway)
		return
	}
	for _, s := range states {
		if s.AssetID == bisonw.AssetDCR {
			json.NewEncoder(w).Encode(DcrdexWalletInfo{
				Configured:   true,
				AvailableDcr: dcrutil.Amount(s.Balance.Available).ToCoin(),
				Address:      s.Address,
				Synced:       s.Synced,
				SyncProgress: s.SyncProgress,
			})
			return
		}
	}
	json.NewEncoder(w).Encode(DcrdexWalletInfo{Configured: false})
}

// GetDcrdexExchangesHandler returns the known/registered DEX servers (raw).
func GetDcrdexExchangesHandler(w http.ResponseWriter, r *http.Request) {
	dexCall(w, r, dexClient, 15*time.Second, func(ctx context.Context, client *bisonw.Client) (any, error) {
		return client.Exchanges(ctx)
	})
}

// atomsToConv converts an atomic amount to conventional units using the asset's
// conversion factor (from the embedded catalog). Decred's atoms-per-coin is used
// as a fallback for unknown assets.
func atomsToConv(atoms, convFactor uint64) float64 {
	if convFactor == 0 {
		convFactor = uint64(dcrutil.AtomsPerCoin)
	}
	return float64(atoms) / float64(convFactor)
}

// marketConvFactor is the conversion factor a market is sized with: the local
// asset driver's, as bisonw's own UI does, and the server's only for an asset
// the catalog does not know.
func marketConvFactor(assetID uint32, server uint64) uint64 {
	if cf := dexassets.ConvFactor(assetID); cf > 0 {
		return cf
	}
	return server
}

// marketFeeAsset returns the conversion factor and symbol of the asset that pays
// the network fee for assetID: the parent chain for a token, else the asset.
func marketFeeAsset(assetID uint32, convFactor uint64, symbol string) (uint64, string) {
	feeID := dexassets.FeeAsset(assetID)
	if feeID == assetID {
		return convFactor, symbol
	}
	return dexassets.ConvFactor(feeID), strings.ToUpper(dexassets.Symbol(feeID))
}

// dexAssetID parses the assetID query parameter, defaulting to Decred when it is
// absent. Only assets whose wallet is a NewAddresser (BTC, LTC, DCR) ever supply
// one; account-based chains reuse a static address and never reach this path.
func dexAssetID(r *http.Request) uint32 {
	v := r.URL.Query().Get("assetID")
	if v == "" {
		return bisonw.AssetDCR
	}
	id, err := strconv.ParseUint(v, 10, 32)
	if err != nil {
		return bisonw.AssetDCR
	}
	return uint32(id)
}

// NewDexDepositAddressHandler returns a fresh deposit address for the DEX wallet
// of the requested asset so the user can avoid reusing the persisted address. The
// new-address route lives only on bisonw's webserver, so this uses the web
// client; the asset backend manages the address index and returns its next unused
// one.
func NewDexDepositAddressHandler(w http.ResponseWriter, r *http.Request) {
	dexCall(w, r, dexWebSession, 30*time.Second, func(ctx context.Context, client *bisonw.WebClient) (any, error) {
		addr, err := client.NewDepositAddress(ctx, dexAssetID(r))
		if err != nil {
			return nil, err
		}
		return map[string]string{"address": addr}, nil
	})
}

// DexAddressUsedHandler reports whether an address has already received funds,
// used to warn against deposit-address reuse on the Wallets page.
func DexAddressUsedHandler(w http.ResponseWriter, r *http.Request) {
	addr := r.URL.Query().Get("addr")
	if addr == "" {
		http.Error(w, "addr is required", http.StatusBadRequest)
		return
	}
	dexCall(w, r, dexWebSession, 15*time.Second, func(ctx context.Context, client *bisonw.WebClient) (any, error) {
		used, err := client.AddressUsed(ctx, dexAssetID(r), addr)
		if err != nil {
			return nil, err
		}
		return map[string]bool{"used": used}, nil
	})
}

// DexWalletState is the funding view of a single DCRDEX-managed wallet. Balances
// are converted to conventional units in the backend.
type DexWalletState struct {
	AssetID      uint32  `json:"assetID"`
	Symbol       string  `json:"symbol"`
	WalletType   string  `json:"walletType"`
	Traits       uint64  `json:"traits"`
	Running      bool    `json:"running"`
	Open         bool    `json:"open"`
	Encrypted    bool    `json:"encrypted"`
	Disabled     bool    `json:"disabled"`
	Synced       bool    `json:"synced"`
	SyncProgress float32 `json:"syncProgress"`
	PeerCount    uint32  `json:"peerCount"`
	Units        string  `json:"units"`
	Address      string  `json:"address"`
	Available    float64 `json:"available"`
	Locked       float64 `json:"locked"`
	Immature     float64 `json:"immature"`
	OrderLocked  float64 `json:"orderLocked"`
	BondLocked   float64 `json:"bondLocked"`
	Total        float64 `json:"total"`
}

// GetDcrdexWalletsHandler returns the DCRDEX-managed wallets and their balances
// (in conventional units), so the Wallets tab can show the funding picture.
func GetDcrdexWalletsHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	client, ok := dexClient(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	raw, err := client.Wallets(ctx)
	if err != nil {
		dexWriteErr(w, err)
		return
	}
	var states []struct {
		AssetID      uint32  `json:"assetID"`
		Symbol       string  `json:"symbol"`
		WalletType   string  `json:"type"`
		Traits       uint64  `json:"traits"`
		Running      bool    `json:"running"`
		Open         bool    `json:"open"`
		Encrypted    bool    `json:"encrypted"`
		Disabled     bool    `json:"disabled"`
		Synced       bool    `json:"synced"`
		SyncProgress float32 `json:"syncProgress"`
		PeerCount    uint32  `json:"peerCount"`
		Units        string  `json:"units"`
		Address      string  `json:"address"`
		Balance      *struct {
			Available   uint64 `json:"available"`
			Immature    uint64 `json:"immature"`
			Locked      uint64 `json:"locked"`
			OrderLocked uint64 `json:"orderlocked"`
			BondLocked  uint64 `json:"bondlocked"`
		} `json:"balance"`
	}
	if err := json.Unmarshal(raw, &states); err != nil {
		http.Error(w, "decode wallets: "+err.Error(), http.StatusBadGateway)
		return
	}
	out := make([]DexWalletState, 0, len(states))
	for _, s := range states {
		ws := DexWalletState{
			AssetID:      s.AssetID,
			Symbol:       strings.ToUpper(s.Symbol),
			WalletType:   s.WalletType,
			Traits:       s.Traits,
			Running:      s.Running,
			Open:         s.Open,
			Encrypted:    s.Encrypted,
			Disabled:     s.Disabled,
			Synced:       s.Synced,
			SyncProgress: s.SyncProgress,
			PeerCount:    s.PeerCount,
			Units:        s.Units,
			Address:      s.Address,
		}
		if s.Balance != nil {
			cf := dexassets.ConvFactor(s.AssetID)
			ws.Available = atomsToConv(s.Balance.Available, cf)
			ws.Locked = atomsToConv(s.Balance.Locked, cf)
			ws.Immature = atomsToConv(s.Balance.Immature, cf)
			ws.OrderLocked = atomsToConv(s.Balance.OrderLocked, cf)
			ws.BondLocked = atomsToConv(s.Balance.BondLocked, cf)
			// Total mirrors bisonw's own definition (client/webserver assets.ts):
			// available + locked + immature. OrderLocked is already part of Locked,
			// so it is not added again.
			ws.Total = atomsToConv(s.Balance.Available+s.Balance.Locked+s.Balance.Immature, cf)
		}
		out = append(out, ws)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].AssetID < out[j].AssetID })
	json.NewEncoder(w).Encode(out)
}

// DexPendingBond is a bond awaiting confirmations.
type DexPendingBond struct {
	Symbol  string `json:"symbol"`
	AssetID uint32 `json:"assetID"`
	Confs   uint32 `json:"confs"`
}

// DexBondAsset is an asset a DEX accepts for bonds. Confs is the confirmations a
// bond in this asset needs before it counts toward tier (the denominator the UI
// shows while a bond is pending). AmtAtoms/Amt are the per-tier bond amount in the
// asset's own atoms and conventional units.
type DexBondAsset struct {
	Symbol   string  `json:"symbol"`
	AssetID  uint32  `json:"assetID"`
	Confs    uint32  `json:"confs"`
	AmtAtoms uint64  `json:"amtAtoms"`
	Amt      float64 `json:"amt"`
}

// DexAccount is the per-server account view (tier, reputation, bonds) for the
// Account tab. Bond amounts are converted to DCR in the backend.
type DexAccount struct {
	Host               string           `json:"host"`
	AcctID             string           `json:"acctID"`
	Registered         bool             `json:"registered"`
	ConnectionStatus   int              `json:"connectionStatus"`
	ViewOnly           bool             `json:"viewOnly"`
	Disabled           bool             `json:"disabled"`
	TargetTier         uint64           `json:"targetTier"`
	EffectiveTier      int64            `json:"effectiveTier"`
	BondedTier         int64            `json:"bondedTier"`
	Penalties          uint16           `json:"penalties"`
	Score              int32            `json:"score"`
	PenaltyThreshold   uint32           `json:"penaltyThreshold"`
	MaxScore           uint32           `json:"maxScore"`
	BondAssetID        uint32           `json:"bondAssetID"`
	BondAssetSymbol    string           `json:"bondAssetSymbol"`
	BondExpiryDays     int              `json:"bondExpiryDays"`
	BondPerTierAtoms   uint64           `json:"bondPerTierAtoms"`
	BondPerTierConv    float64          `json:"bondPerTierConv"`
	MaxBondedDcr       float64          `json:"maxBondedDcr"`
	PenaltyComps       uint16           `json:"penaltyComps"`
	BondsPendingRefund int              `json:"bondsPendingRefund"`
	BondAssets         []DexBondAsset   `json:"bondAssets"`
	AutoRenew          bool             `json:"autoRenew"`
	PendingBonds       []DexPendingBond `json:"pendingBonds"`
}

// dexBondOffer is one entry of a DEX server's bondAssets map.
type dexBondOffer struct {
	ID    uint32 `json:"id"`
	Confs uint32 `json:"confs"`
	Amt   uint64 `json:"amount"`
}

// dexBondAssets lists a server's bond offers by symbol, amounts converted with
// the local asset driver's factor.
func dexBondAssets(offers map[string]dexBondOffer) []DexBondAsset {
	out := make([]DexBondAsset, 0, len(offers))
	for sym, ba := range offers {
		out = append(out, DexBondAsset{
			Symbol:   strings.ToUpper(sym),
			AssetID:  ba.ID,
			Confs:    ba.Confs,
			AmtAtoms: ba.Amt,
			Amt:      atomsToConv(ba.Amt, dexassets.ConvFactor(ba.ID)),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Symbol < out[j].Symbol })
	return out
}

// resolveBondAsset picks the bond asset for display and per-tier amounts.
// bisonw treats bondAssetID as configured only while maintenance is on
// (targetTier >= 1); an unset id persists as zero, Bitcoin's real id.
func resolveBondAsset(targetTier uint64, bondAssetID uint32, offered map[string]dexBondOffer) (string, dexBondOffer) {
	sym := ""
	if targetTier > 0 {
		sym = dexassets.Symbol(bondAssetID)
	}
	if _, ok := offered[sym]; !ok {
		sym = "dcr"
	}
	return sym, offered[sym]
}

// GetDcrdexAccountHandler returns the account state (tier, reputation, bonds)
// for the DEX server given in the `host` query parameter.
func GetDcrdexAccountHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	host := r.URL.Query().Get("host")
	if host == "" {
		http.Error(w, "host is required", http.StatusBadRequest)
		return
	}
	client, ok := dexClient(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	raw, err := client.Exchanges(ctx)
	if err != nil {
		dexWriteErr(w, err)
		return
	}
	var xcs map[string]struct {
		Host             string                  `json:"host"`
		AcctID           string                  `json:"acctID"`
		ConnectionStatus int                     `json:"connectionStatus"`
		ViewOnly         bool                    `json:"viewOnly"`
		Disabled         bool                    `json:"disabled"`
		BondExpiry       uint64                  `json:"bondExpiry"`
		PenaltyThreshold uint32                  `json:"penaltyThreshold"`
		MaxScore         uint32                  `json:"maxScore"`
		BondAssets       map[string]dexBondOffer `json:"bondAssets"`
		Auth             struct {
			Rep struct {
				BondedTier int64  `json:"bondedTier"`
				Penalties  uint16 `json:"penalties"`
				Score      int32  `json:"score"`
			} `json:"rep"`
			BondAssetID   uint32     `json:"bondAssetID"`
			TargetTier    uint64     `json:"targetTier"`
			EffectiveTier int64      `json:"effectiveTier"`
			MaxBondedAmt  uint64     `json:"maxBondedAmt"`
			PenaltyComps  uint16     `json:"penaltyComps"`
			ExpiredBonds  []struct{} `json:"expiredBonds"`
			PendingBonds  []struct {
				Symbol  string `json:"symbol"`
				AssetID uint32 `json:"assetID"`
				Confs   uint32 `json:"confs"`
			} `json:"pendingBonds"`
		} `json:"auth"`
	}
	if err := json.Unmarshal(raw, &xcs); err != nil {
		http.Error(w, "decode exchanges: "+err.Error(), http.StatusBadGateway)
		return
	}
	xc, ok := xcs[host]
	if !ok {
		http.Error(w, "unknown DEX host", http.StatusNotFound)
		return
	}
	pending := make([]DexPendingBond, 0, len(xc.Auth.PendingBonds))
	for _, b := range xc.Auth.PendingBonds {
		pending = append(pending, DexPendingBond{Symbol: strings.ToUpper(b.Symbol), AssetID: b.AssetID, Confs: b.Confs})
	}
	bondAssets := dexBondAssets(xc.BondAssets)
	bondSym, perTier := resolveBondAsset(xc.Auth.TargetTier, xc.Auth.BondAssetID, xc.BondAssets)
	json.NewEncoder(w).Encode(DexAccount{
		Host:               host,
		AcctID:             xc.AcctID,
		Registered:         xc.AcctID != "",
		ConnectionStatus:   xc.ConnectionStatus,
		ViewOnly:           xc.ViewOnly,
		Disabled:           xc.Disabled,
		TargetTier:         xc.Auth.TargetTier,
		EffectiveTier:      xc.Auth.EffectiveTier,
		BondedTier:         xc.Auth.Rep.BondedTier,
		Penalties:          xc.Auth.Rep.Penalties,
		Score:              xc.Auth.Rep.Score,
		PenaltyThreshold:   xc.PenaltyThreshold,
		MaxScore:           xc.MaxScore,
		BondAssetID:        perTier.ID,
		BondAssetSymbol:    strings.ToUpper(bondSym),
		BondExpiryDays:     int(xc.BondExpiry / 86400),
		BondPerTierAtoms:   perTier.Amt,
		BondPerTierConv:    atomsToConv(perTier.Amt, dexassets.ConvFactor(perTier.ID)),
		MaxBondedDcr:       atomsToConv(xc.Auth.MaxBondedAmt, dexassets.ConvFactor(perTier.ID)),
		PenaltyComps:       xc.Auth.PenaltyComps,
		BondsPendingRefund: len(xc.Auth.ExpiredBonds),
		BondAssets:         bondAssets,
		AutoRenew:          xc.Auth.TargetTier > 0,
		PendingBonds:       pending,
	})
}

// SetDcrdexBondOptionsHandler updates a DEX account's auto-bond options. Any
// field left nil is unchanged; targetTier 0 disables auto-renewal. maxBondedDcr
// is conventional and converted to atoms here (0 resets to the server default).
// Requires the DEX session to be unlocked.
func SetDcrdexBondOptionsHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	var req struct {
		Host         string   `json:"host"`
		TargetTier   *int     `json:"targetTier"`
		MaxBondedDcr *float64 `json:"maxBondedDcr"`
		BondAssetID  *int     `json:"bondAssetID"`
		PenaltyComps *int     `json:"penaltyComps"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Host == "" {
		http.Error(w, "host is required", http.StatusBadRequest)
		return
	}
	// -1 leaves an option unchanged (see bisonw.SetBondOptions).
	targetTier, maxBonded, bondAsset, penaltyComps := -1, -1, -1, -1
	if req.BondAssetID != nil {
		bondAsset = *req.BondAssetID
	}
	if req.MaxBondedDcr != nil {
		assetID := bisonw.AssetDCR
		if bondAsset >= 0 {
			assetID = uint32(bondAsset)
		}
		atoms, err := dexassets.ToAtoms(assetID, *req.MaxBondedDcr)
		if err != nil {
			http.Error(w, "maxBondedDcr: "+err.Error(), http.StatusBadRequest)
			return
		}
		maxBonded = int(atoms)
	}
	web, ok := dexWebSession(w)
	if !ok {
		return
	}
	client, ok := dexClient(w)
	if !ok {
		return
	}

	if req.TargetTier != nil {
		targetTier = *req.TargetTier
	}
	if req.PenaltyComps != nil {
		penaltyComps = *req.PenaltyComps
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	// bondopts reserves funds in the bond asset, which requires that wallet to be
	// unlocked, but the bondopts RPC carries no password; openwallet (idempotent)
	// unlocks it first via the webserver session.
	unlockAsset := bondAsset
	if unlockAsset < 0 {
		unlockAsset = int(bisonw.AssetDCR)
	}
	if err := web.OpenWallet(ctx, uint32(unlockAsset)); err != nil {
		dexWriteErr(w, err)
		return
	}
	if err := client.SetBondOptions(ctx, req.Host, targetTier, maxBonded, bondAsset, penaltyComps); err != nil {
		dexWriteErr(w, err)
		return
	}
	json.NewEncoder(w).Encode(map[string]bool{"ok": true})
}

// DexConfigResponse is the registration-screen view of a DEX server's config.
// Amounts are converted to DCR in the backend with dcrutil so the frontend does
// not hardcode the atoms-per-coin ratio.
type DexMarket struct {
	Base            string   `json:"base"`
	Quote           string   `json:"quote"`
	BaseID          uint32   `json:"baseID"`
	QuoteID         uint32   `json:"quoteID"`
	LotSize         uint64   `json:"lotSize"`         // atomic
	RateStep        uint64   `json:"rateStep"`        // atomic message-rate
	BaseConvFactor  uint64   `json:"baseConvFactor"`  // base atoms per conventional unit
	QuoteConvFactor uint64   `json:"quoteConvFactor"` // quote atoms per conventional unit
	Spot            *DexSpot `json:"spot,omitempty"`  // last/24h snapshot, when connected

	// The asset paying each side's network fee: the parent chain for a token.
	BaseFeeConvFactor  uint64 `json:"baseFeeConvFactor"`
	QuoteFeeConvFactor uint64 `json:"quoteFeeConvFactor"`
	BaseFeeSymbol      string `json:"baseFeeSymbol"`
	QuoteFeeSymbol     string `json:"quoteFeeSymbol"`
}

// DexSpot is a market's current spot price plus 24h stats, mirroring
// decred.org/dcrdex/dex/msgjson.Spot. Rate/High24/Low24 are atomic message-rates
// and Change24 is a fraction (0.05 == +5%); the frontend converts to display
// units with the market's conversion factors.
type DexSpot struct {
	Rate       uint64  `json:"rate"`
	Change24   float64 `json:"change24"`
	Vol24      uint64  `json:"vol24"`
	High24     uint64  `json:"high24"`
	Low24      uint64  `json:"low24"`
	BookVolume uint64  `json:"bookVolume"`
	Stamp      uint64  `json:"stamp"`
}

type DexConfigResponse struct {
	Host             string         `json:"host"`
	ConnectionStatus int            `json:"connectionStatus"`
	Registered       bool           `json:"registered"`
	BondExpiryDays   int            `json:"bondExpiryDays"`
	BondConfs        uint32         `json:"bondConfs"`
	BondPerTierAtoms uint64         `json:"bondPerTierAtoms"`
	BondPerTierDcr   float64        `json:"bondPerTierDcr"`
	BondAssets       []DexBondAsset `json:"bondAssets"`
	MarketCount      int            `json:"marketCount"`
	Markets          []DexMarket    `json:"markets"`
	CandleDurs       []string       `json:"candleDurs"`
}

// dexConfigRaw returns a DEX server's config JSON for host. For a host the
// client is already connected to (registered/known), it returns the cached
// entry from exchanges() so NO new DEX-server connection is opened; only an
// unknown host (the pre-registration preview) triggers a one-shot getdexconfig
// fetch. This mirrors the reference client, which fetches config once and reuses
// its single persistent connection.
func dexConfigRaw(ctx context.Context, client *bisonw.Client, host string) (json.RawMessage, error) {
	if raw, err := client.Exchanges(ctx); err == nil {
		var xcs map[string]json.RawMessage
		if json.Unmarshal(raw, &xcs) == nil {
			if hostRaw, ok := xcs[host]; ok {
				return hostRaw, nil
			}
		}
	}
	return cachedDEXConfig(ctx, client, host)
}

// dexCfgEntry caches one host's getdexconfig result and serializes concurrent
// loads for that host so two registration-screen requests in short order open
// only one DEX-server connection.
type dexCfgEntry struct {
	mu  sync.Mutex
	raw json.RawMessage
	err error
	at  time.Time

	// Guarded by dexCfgMu for bounded eviction without holding e.mu.
	inflight  int
	cachedAt  time.Time
	cachedErr bool
}

var (
	dexCfgMu       sync.Mutex
	dexCfgCache    = map[string]*dexCfgEntry{}
	dexCfgFetching int

	errDexCfgBusy     = errors.New("too many concurrent dex config lookups")
	errInvalidDEXHost = errors.New("invalid host")
)

const (
	dexCfgTTL    = 5 * time.Minute  // config (markets, bond reqs) is near-static
	dexCfgErrTTL = 30 * time.Second // brief negative cache so a down/banning server is not hammered

	// bisonw's RPC server cannot write a response past its 10s WriteTimeout,
	// so patience beyond that only lengthens the hold on the per-host lock.
	dexCfgFetchTimeout = 15 * time.Second

	dexCfgMaxEntries  = 64
	dexCfgMaxInflight = 8
)

// validDEXHost rejects oversized, malformed, or URL-like host strings before
// they reach the config cache or bisonw's outbound GetDEXConfig dialer.
func validDEXHost(host string) bool {
	if len(host) == 0 || len(host) > 255 {
		return false
	}
	for i := 0; i < len(host); i++ {
		c := host[i]
		if c <= 0x20 || c >= 0x7f || c == '/' || c == '\\' || c == '?' || c == '#' || c == '@' {
			return false
		}
	}
	var hostname string
	switch {
	case strings.HasPrefix(host, "["):
		if strings.HasSuffix(host, "]") {
			return net.ParseIP(host[1:len(host)-1]) != nil
		}
		h, p, err := net.SplitHostPort(host)
		if err != nil || !validPort(p) {
			return false
		}
		return net.ParseIP(h) != nil
	case strings.Count(host, ":") == 1:
		h, p, err := net.SplitHostPort(host)
		if err != nil || !validPort(p) {
			return false
		}
		hostname = h
	case strings.Contains(host, ":"):
		return net.ParseIP(host) != nil
	default:
		hostname = host
	}
	if net.ParseIP(hostname) != nil {
		return true
	}
	if len(hostname) == 0 || strings.HasPrefix(hostname, ".") || strings.HasSuffix(hostname, ".") {
		return false
	}
	for _, label := range strings.Split(hostname, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-') {
				return false
			}
		}
	}
	return true
}

func validPort(p string) bool {
	n, err := strconv.Atoi(p)
	return err == nil && n >= 1 && n <= 65535
}

// evictDexCfgLocked trims expired or oldest idle entries so dexCfgCache stays
// below dexCfgMaxEntries. Caller must hold dexCfgMu.
func evictDexCfgLocked(now time.Time) {
	for k, ent := range dexCfgCache {
		if ent.inflight > 0 || ent.cachedAt.IsZero() {
			continue
		}
		ttl := dexCfgTTL
		if ent.cachedErr {
			ttl = dexCfgErrTTL
		}
		if now.Sub(ent.cachedAt) >= ttl {
			delete(dexCfgCache, k)
		}
	}
	for len(dexCfgCache) >= dexCfgMaxEntries {
		var oldestKey string
		var oldestAt time.Time
		found := false
		for k, ent := range dexCfgCache {
			if ent.inflight > 0 {
				continue
			}
			if !found || ent.cachedAt.Before(oldestAt) {
				oldestKey = k
				oldestAt = ent.cachedAt
				found = true
			}
		}
		if !found {
			return
		}
		delete(dexCfgCache, oldestKey)
	}
}

// cachedDEXConfig fetches a host's getdexconfig at most once per host per TTL,
// coalescing concurrent callers behind a per-host lock so a burst of requests
// opens only one DEX-server connection.
func cachedDEXConfig(ctx context.Context, client *bisonw.Client, host string) (json.RawMessage, error) {
	if !validDEXHost(host) {
		return nil, errInvalidDEXHost
	}
	dexCfgMu.Lock()
	e := dexCfgCache[host]
	if e == nil {
		if len(dexCfgCache) >= dexCfgMaxEntries {
			evictDexCfgLocked(time.Now())
			if len(dexCfgCache) >= dexCfgMaxEntries {
				dexCfgMu.Unlock()
				return nil, errDexCfgBusy
			}
		}
		e = &dexCfgEntry{}
		dexCfgCache[host] = e
	}
	e.inflight++
	dexCfgMu.Unlock()
	defer func() {
		dexCfgMu.Lock()
		e.inflight--
		dexCfgMu.Unlock()
	}()

	e.mu.Lock() // serialize loads for this host; a second caller blocks then hits the fresh cache
	defer e.mu.Unlock()
	if !e.at.IsZero() {
		age := time.Since(e.at)
		if e.err == nil && age < dexCfgTTL {
			return e.raw, nil
		}
		if e.err != nil && age < dexCfgErrTTL {
			return nil, e.err
		}
	}
	dexCfgMu.Lock()
	if dexCfgFetching >= dexCfgMaxInflight {
		if e.at.IsZero() && e.inflight == 1 && dexCfgCache[host] == e {
			delete(dexCfgCache, host)
		}
		dexCfgMu.Unlock()
		return nil, errDexCfgBusy
	}
	dexCfgFetching++
	dexCfgMu.Unlock()

	// The fetch is shared, so a caller that walks away must not cancel it out
	// from under the ones still waiting on it.
	fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), dexCfgFetchTimeout)
	defer cancel()
	raw, err := client.GetDEXConfig(fetchCtx, host, "")
	now := time.Now()
	e.raw, e.err, e.at = raw, err, now

	dexCfgMu.Lock()
	dexCfgFetching--
	e.cachedAt = now
	e.cachedErr = err != nil
	dexCfgMu.Unlock()
	return raw, err
}

// GetDcrdexConfigHandler fetches a DEX server's public configuration (markets,
// bond requirements) for the host given in the `host` query parameter, with the
// DCR bond amount converted to coins. Read-only; populates the registration screen.
func GetDcrdexConfigHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") ||
		(r.Header.Get("Origin") != "" && !middleware.SameOriginWS(r)) {
		http.Error(w, "cross-origin request rejected", http.StatusForbidden)
		return
	}
	host := r.URL.Query().Get("host")
	if host == "" {
		http.Error(w, "host is required", http.StatusBadRequest)
		return
	}
	if !validDEXHost(host) {
		http.Error(w, "invalid host", http.StatusBadRequest)
		return
	}
	client, ok := dexClient(w)
	if !ok {
		return
	}
	// Covers the exchanges probe plus a full wait on the shared config fetch;
	// bisonw cannot answer past its own 10s response write timeout anyway.
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	raw, err := dexConfigRaw(ctx, client, host)
	if err != nil {
		if errors.Is(err, errDexCfgBusy) {
			http.Error(w, err.Error(), http.StatusTooManyRequests)
			return
		}
		if errors.Is(err, errInvalidDEXHost) {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		dexWriteErr(w, err)
		return
	}

	var xc struct {
		Host             string                  `json:"host"`
		AcctID           string                  `json:"acctID"`
		ConnectionStatus int                     `json:"connectionStatus"`
		BondExpiry       uint64                  `json:"bondExpiry"`
		BinSizes         []string                `json:"binSizes"`
		CandleDurs       []string                `json:"candleDurs"`
		BondAssets       map[string]dexBondOffer `json:"bondAssets"`
		Markets          map[string]struct {
			BaseSymbol  string   `json:"basesymbol"`
			QuoteSymbol string   `json:"quotesymbol"`
			BaseID      uint32   `json:"baseid"`
			QuoteID     uint32   `json:"quoteid"`
			LotSize     uint64   `json:"lotsize"`
			RateStep    uint64   `json:"ratestep"`
			Spot        *DexSpot `json:"spot"`
		} `json:"markets"`
		Assets map[string]struct {
			UnitInfo struct {
				Conventional struct {
					ConversionFactor uint64 `json:"conversionFactor"`
				} `json:"conventional"`
			} `json:"unitInfo"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(raw, &xc); err != nil {
		http.Error(w, "decode dex config: "+err.Error(), http.StatusBadGateway)
		return
	}
	convFactor := func(assetID uint32) uint64 {
		return xc.Assets[strconv.FormatUint(uint64(assetID), 10)].UnitInfo.Conventional.ConversionFactor
	}
	dcr := xc.BondAssets["dcr"]
	cfgBondAssets := dexBondAssets(xc.BondAssets)
	markets := make([]DexMarket, 0, len(xc.Markets))
	for _, m := range xc.Markets {
		base, quote := strings.ToUpper(m.BaseSymbol), strings.ToUpper(m.QuoteSymbol)
		baseCF, quoteCF := marketConvFactor(m.BaseID, convFactor(m.BaseID)), marketConvFactor(m.QuoteID, convFactor(m.QuoteID))
		baseFeeCF, baseFeeSym := marketFeeAsset(m.BaseID, baseCF, base)
		quoteFeeCF, quoteFeeSym := marketFeeAsset(m.QuoteID, quoteCF, quote)
		markets = append(markets, DexMarket{
			Base:               base,
			Quote:              quote,
			BaseID:             m.BaseID,
			QuoteID:            m.QuoteID,
			LotSize:            m.LotSize,
			RateStep:           m.RateStep,
			BaseConvFactor:     baseCF,
			QuoteConvFactor:    quoteCF,
			BaseFeeConvFactor:  baseFeeCF,
			QuoteFeeConvFactor: quoteFeeCF,
			BaseFeeSymbol:      baseFeeSym,
			QuoteFeeSymbol:     quoteFeeSym,
			Spot:               m.Spot,
		})
	}
	sort.Slice(markets, func(i, j int) bool {
		if markets[i].Base != markets[j].Base {
			return markets[i].Base < markets[j].Base
		}
		return markets[i].Quote < markets[j].Quote
	})
	// getdexconfig reports bin sizes as "binSizes"; the cached exchanges() entry
	// uses "candleDurs".
	durs := xc.CandleDurs
	if len(durs) == 0 {
		durs = xc.BinSizes
	}
	cfgHost := xc.Host
	if cfgHost == "" {
		cfgHost = host
	}
	json.NewEncoder(w).Encode(DexConfigResponse{
		Host:             cfgHost,
		ConnectionStatus: xc.ConnectionStatus,
		Registered:       xc.AcctID != "",
		BondExpiryDays:   int(xc.BondExpiry / 86400),
		BondConfs:        dcr.Confs,
		BondPerTierAtoms: dcr.Amt,
		BondPerTierDcr:   dcrutil.Amount(dcr.Amt).ToCoin(),
		BondAssets:       cfgBondAssets,
		MarketCount:      len(markets),
		Markets:          markets,
		CandleDurs:       durs,
	})
}

// GetDcrdexBondsFeeBufferHandler returns the fee buffer bisonw recommends
// reserving (on top of the bond amount) to cover the bond transaction fees for
// the asset given in the `assetID` query parameter. The registration funding step
// adds it to the bond when checking the deposit covers a bond post. The amount is
// returned in the asset's conventional units.
func GetDcrdexBondsFeeBufferHandler(w http.ResponseWriter, r *http.Request) {
	assetID, err := strconv.ParseUint(r.URL.Query().Get("assetID"), 10, 32)
	if err != nil {
		http.Error(w, "assetID is required", http.StatusBadRequest)
		return
	}
	dexCall(w, r, dexWebSession, 30*time.Second, func(ctx context.Context, client *bisonw.WebClient) (any, error) {
		raw, err := client.BondsFeeBuffer(ctx, uint32(assetID))
		if err != nil {
			return nil, err
		}
		return map[string]float64{"feeBuffer": atomsToConv(raw, dexassets.ConvFactor(uint32(assetID)))}, nil
	})
}

// dexBondSession and postDexBondTx are the two calls a test cannot make for
// real: the session gate reads rpc's logged-in web client, and PostBond spends.
var (
	dexBondSession = dexWebSession
	postDexBondTx  = func(ctx context.Context, web *bisonw.WebClient, host string, bond uint64, assetID uint32, maintain *bool) error {
		return web.PostBond(ctx, host, "", bond, assetID, maintain)
	}
)

// dexBondPostTimeout stays under bisonw's 2min webserver write timeout, so a
// slow bond surfaces here instead of as a torn reply.
const dexBondPostTimeout = 110 * time.Second

// PostDcrdexBondHandler posts a fidelity bond to register/maintain a DEX
// account. This spends real funds on mainnet; the dashboard only calls it on
// explicit user action. It returns 202 immediately and posts the bond in a
// detached background goroutine (mirroring bisonw's postbond, which returns
// after broadcast); confirmation progress arrives over /api/dcrdex/notify and a
// pre-broadcast failure is exposed via /dcrdex/postbond/status. One post per
// host at a time: a second request while one is in flight gets 409 with a body
// whose phase is "submitting", which tells it apart from the locked 409.
func PostDcrdexBondHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	var req struct {
		Host         string  `json:"host"`
		Bond         uint64  `json:"bond"`
		AssetID      *uint32 `json:"assetID,omitempty"`
		MaintainTier *bool   `json:"maintainTier,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Host == "" || req.Bond == 0 {
		http.Error(w, "host and bond are required", http.StatusBadRequest)
		return
	}
	web, ok := dexBondSession(w)
	if !ok {
		return
	}
	// An omitted assetID means DCR; an explicit 0 is Bitcoin's real BIP-44 id.
	assetID := bisonw.AssetDCR
	if req.AssetID != nil {
		assetID = *req.AssetID
	}
	host := req.Host
	bond, maintain := req.Bond, req.MaintainTier
	if !services.BeginDexBondPost(host) {
		writeJSONStatus(w, http.StatusConflict, map[string]any{
			"success": false,
			"message": "a bond is already being posted to " + host,
			"phase":   "submitting",
		})
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), dexBondPostTimeout)
		defer cancel()
		err := postDexBondTx(ctx, web, host, bond, assetID, maintain)
		if err != nil {
			dexcLog.Errorf("DCRDEX PostBond(%s) failed: %v", host, err)
			if errors.Is(err, context.DeadlineExceeded) {
				// bisonw's postbond runs without a request context, so
				// our giving up does not stop it broadcasting.
				err = fmt.Errorf("bisonw gave no reply within %s; the bond may still broadcast. Check Pending bonds before posting again", dexBondPostTimeout)
			}
		}
		services.EndDexBondPost(host, err)
	}()
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]bool{"accepted": true})
}

// PostDcrdexBondStatusHandler reports the state of the most recent bond post
// for a host (query param "host"), so the UI can surface a pre-broadcast
// failure that bisonw does not emit as a notification.
func PostDcrdexBondStatusHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, services.DexBondPostState(r.URL.Query().Get("host")))
}

// DcrdexWSHandler is a transparent WebSocket relay between the browser and
// bisonw's RPC server /ws endpoint. The frontend speaks bisonw's msgjson
// protocol (loadmarket, loadcandles, ...) and receives the order book feed; the
// dashboard supplies the pinned TLS + auth to bisonw. The RPC server does not
// stream notifications; those are relayed separately by DcrdexNotifyWSHandler.
func DcrdexWSHandler(w http.ResponseWriter, r *http.Request) {
	client, ok := dexClient(w)
	if !ok {
		return
	}
	relayBisonwWS(w, r, client)
}

// DcrdexNotifyWSHandler relays bisonw's notification feed. The feed is broadcast
// only over the webserver's /ws endpoint (the RPC server never streams it), so
// this is the one place the dashboard uses the webserver socket: a bare
// connection receives the global `notify` push without subscribing to a market.
func DcrdexNotifyWSHandler(w http.ResponseWriter, r *http.Request) {
	client, err := rpc.DcrdexWSClient()
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	relayBisonwWS(w, r, client)
}

// relayBisonwWS upgrades the browser connection and pipes it bidirectionally to
// the given bisonw client's /ws endpoint, supplying the pinned TLS + auth.
func relayBisonwWS(w http.ResponseWriter, r *http.Request, client *bisonw.Client) {
	front, ok := upgradeWS(w, r, dexcLog, "dcrdex", wsDexMsgLimit)
	if !ok {
		return
	}
	defer front.Close()

	up, resp, err := rpc.DialDcrdexWS(r.Context(), client)
	if err != nil {
		msg := "dcrdex ws: " + err.Error()
		if resp != nil {
			msg += " (http " + strconv.Itoa(resp.StatusCode) + ")"
		}
		_ = wsWriteJSON(front, map[string]string{"error": msg})
		return
	}
	defer up.Close()

	errc := make(chan struct{}, 2)
	pipe := func(dst, src *websocket.Conn) {
		for {
			mt, data, err := src.ReadMessage()
			if err != nil {
				errc <- struct{}{}
				return
			}
			if err := wsWriteMessage(dst, mt, data); err != nil {
				errc <- struct{}{}
				return
			}
		}
	}
	go pipe(front, up) // bisonw -> browser
	go pipe(up, front) // browser -> bisonw
	<-errc
}

// GetDcrdexMyOrdersHandler returns the user's active and recent orders (raw),
// optionally filtered to the `host` query parameter.
func GetDcrdexMyOrdersHandler(w http.ResponseWriter, r *http.Request) {
	dexCall(w, r, dexClient, 15*time.Second, func(ctx context.Context, client *bisonw.Client) (any, error) {
		return client.MyOrders(ctx, r.URL.Query().Get("host"))
	})
}

// bwCoin/bwMatch/bwOrder mirror the core.Order JSON the webserver /api/orders
// route returns (numeric enums, qty/market field names), for normalizing into
// the string-shaped myorders JSON the dashboard already consumes.
type bwConfs struct {
	Count    int64 `json:"count"`
	Required int64 `json:"required"`
}
type bwCoin struct {
	StringID string   `json:"stringID"`
	AssetID  uint32   `json:"assetID"`
	Confs    *bwConfs `json:"confs"`
}
type bwMatch struct {
	MatchID       string  `json:"matchID"`
	Status        uint16  `json:"status"`
	Revoked       bool    `json:"revoked"`
	Rate          uint64  `json:"rate"`
	Qty           uint64  `json:"qty"`
	Side          uint8   `json:"side"`
	FeeRate       uint64  `json:"feeRate"`
	Swap          *bwCoin `json:"swap"`
	CounterSwap   *bwCoin `json:"counterSwap"`
	Redeem        *bwCoin `json:"redeem"`
	CounterRedeem *bwCoin `json:"counterRedeem"`
	Refund        *bwCoin `json:"refund"`
	Stamp         uint64  `json:"stamp"`
	IsCancel      bool    `json:"isCancel"`
	Active        bool    `json:"active"`
}
type bwOrder struct {
	Host         string     `json:"host"`
	MarketID     string     `json:"market"`
	BaseID       uint32     `json:"baseID"`
	QuoteID      uint32     `json:"quoteID"`
	ID           string     `json:"id"`
	Type         uint8      `json:"type"`
	Sell         bool       `json:"sell"`
	Stamp        uint64     `json:"stamp"`
	SubmitTime   uint64     `json:"submitTime"`
	Rate         uint64     `json:"rate"`
	Qty          uint64     `json:"qty"`
	Filled       uint64     `json:"filled"`
	Status       uint16     `json:"status"`
	Cancelling   bool       `json:"cancelling"`
	Canceled     bool       `json:"canceled"`
	TimeInForce  uint8      `json:"tif"`
	Matches      []*bwMatch `json:"matches"`
	FundingCoins []*bwCoin  `json:"fundingCoins"`
}

// dexHistMatch/dexHistOrder mirror the bisonw myorders JSON (string enums) the
// dashboard DexOrder/DexMatch types consume.
// dexMatch and dexOrder are one shape over two coin renderings: history
// carries the coin id as a string, the richer view carries asset and confs.
type dexMatch[C any] struct {
	MatchID       string `json:"matchID"`
	Status        string `json:"status"`
	Revoked       bool   `json:"revoked"`
	Rate          uint64 `json:"rate"`
	Qty           uint64 `json:"qty"`
	Side          string `json:"side"`
	FeeRate       uint64 `json:"feeRate"`
	Swap          C      `json:"swap,omitempty"`
	CounterSwap   C      `json:"counterSwap,omitempty"`
	Redeem        C      `json:"redeem,omitempty"`
	CounterRedeem C      `json:"counterRedeem,omitempty"`
	Refund        C      `json:"refund,omitempty"`
	Stamp         uint64 `json:"stamp"`
	IsCancel      bool   `json:"isCancel"`
}

type dexOrder[C any] struct {
	Host        string         `json:"host"`
	MarketName  string         `json:"marketName"`
	BaseID      uint32         `json:"baseID"`
	QuoteID     uint32         `json:"quoteID"`
	ID          string         `json:"id"`
	Type        string         `json:"type"`
	Sell        bool           `json:"sell"`
	Stamp       uint64         `json:"stamp"`
	SubmitTime  uint64         `json:"submitTime"`
	Rate        uint64         `json:"rate,omitempty"`
	Quantity    uint64         `json:"quantity"`
	Filled      uint64         `json:"filled"`
	Settled     uint64         `json:"settled"`
	Status      string         `json:"status"`
	Cancelling  bool           `json:"cancelling,omitempty"`
	Canceled    bool           `json:"canceled,omitempty"`
	TimeInForce string         `json:"tif,omitempty"`
	Matches     []*dexMatch[C] `json:"matches,omitempty"`
}

type dexHistMatch = dexMatch[string]
type dexHistOrder = dexOrder[string]

// Enum -> string maps mirroring dcrdex's order/match String() methods
// (dex/order status.go, order.go, match.go), so the normalized history matches
// the myorders shape exactly.
var (
	dexOrderTypeNames   = map[uint8]string{1: "limit", 2: "market", 3: "cancel"}
	dexOrderStatusNames = map[uint16]string{0: "unknown", 1: "epoch", 2: "booked", 3: "executed", 4: "canceled", 5: "revoked"}
	dexStatusByName     = map[string]uint16{"unknown": 0, "epoch": 1, "booked": 2, "executed": 3, "canceled": 4, "revoked": 5}
	dexTifNames         = map[uint8]string{0: "immediate", 1: "standing"}
	dexMatchStatusNames = map[uint16]string{0: "NewlyMatched", 1: "MakerSwapCast", 2: "TakerSwapCast", 3: "MakerRedeemed", 4: "MatchComplete", 5: "MatchConfirmed"}
	dexMatchSideNames   = map[uint8]string{0: "Maker", 1: "Taker"}
)

func bwCoinString(c *bwCoin) string {
	if c == nil {
		return ""
	}
	return c.StringID
}

// normalizeDexHistOrder maps a webserver core.Order into the myorders shape,
// mirroring rpcserver parseCoreOrder/parseMatches (settled = matched value past
// the redeem step; cancelling cleared once executed).
func normalizeDexOrder[C any](o *bwOrder, coin func(*bwCoin) C) *dexOrder[C] {
	matches := make([]*dexMatch[C], 0, len(o.Matches))
	var settled uint64
	for _, m := range o.Matches {
		if (m.Side == 0 && m.Status >= 3) || (m.Side != 0 && m.Status >= 4) {
			settled += m.Qty
		}
		matches = append(matches, &dexMatch[C]{
			MatchID:       m.MatchID,
			Status:        dexMatchStatusNames[m.Status],
			Revoked:       m.Revoked,
			Rate:          m.Rate,
			Qty:           m.Qty,
			Side:          dexMatchSideNames[m.Side],
			FeeRate:       m.FeeRate,
			Swap:          coin(m.Swap),
			CounterSwap:   coin(m.CounterSwap),
			Redeem:        coin(m.Redeem),
			CounterRedeem: coin(m.CounterRedeem),
			Refund:        coin(m.Refund),
			Stamp:         m.Stamp,
			IsCancel:      m.IsCancel,
		})
	}
	cancelling := o.Cancelling
	if o.Status >= 3 {
		cancelling = false
	}
	return &dexOrder[C]{
		Host:        o.Host,
		MarketName:  o.MarketID,
		BaseID:      o.BaseID,
		QuoteID:     o.QuoteID,
		ID:          o.ID,
		Type:        dexOrderTypeNames[o.Type],
		Sell:        o.Sell,
		Stamp:       o.Stamp,
		SubmitTime:  o.SubmitTime,
		Rate:        o.Rate,
		Quantity:    o.Qty,
		Filled:      o.Filled,
		Settled:     settled,
		Status:      dexOrderStatusNames[o.Status],
		Cancelling:  cancelling,
		Canceled:    o.Canceled,
		TimeInForce: dexTifNames[o.TimeInForce],
		Matches:     matches,
	}
}

func normalizeDexHistOrder(o *bwOrder) *dexHistOrder {
	return normalizeDexOrder(o, bwCoinString)
}

// GetDcrdexOrdersHandler returns the user's full order history, including
// canceled/executed/revoked orders, from the webserver /api/orders archive route
// (the RPC myorders route returns only active + recently-tracked orders). It
// supports a status filter, a market filter, and offset-based pagination, and
// normalizes the result to the myorders shape the dashboard consumes.
func GetDcrdexOrdersHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	var req struct {
		Host   string `json:"host"`
		N      int    `json:"n"`
		Offset string `json:"offset"`
		Status string `json:"status"`
		Market *struct {
			BaseID  uint32 `json:"baseID"`
			QuoteID uint32 `json:"quoteID"`
		} `json:"market"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	n := req.N
	if n <= 0 {
		n = 50
	}
	filter := map[string]any{"n": n}
	if req.Host != "" {
		filter["hosts"] = []string{req.Host}
	}
	if req.Offset != "" {
		filter["offset"] = req.Offset
	}
	if s, ok := dexStatusByName[req.Status]; ok {
		filter["statuses"] = []uint16{s}
	}
	if req.Market != nil {
		filter["market"] = map[string]any{"baseID": req.Market.BaseID, "quoteID": req.Market.QuoteID}
	}

	client, ok := dexWebSession(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	raw, err := client.Orders(ctx, filter)
	if err != nil {
		dexWriteErr(w, err)
		return
	}
	var in []*bwOrder
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &in); err != nil {
			http.Error(w, "decode orders: "+err.Error(), http.StatusBadGateway)
			return
		}
	}
	out := make([]*dexHistOrder, 0, len(in))
	for _, o := range in {
		out = append(out, normalizeDexHistOrder(o))
	}
	json.NewEncoder(w).Encode(out)
}

// dexFullCoin/dexFullMatch/dexFullOrder mirror the myorders shape but keep each
// swap coin as an object with its asset and live confirmation counts, which the
// single-order route provides (for active orders) and the order-detail swap
// tracker needs.
type dexFullCoin struct {
	StringID string   `json:"stringID"`
	AssetID  uint32   `json:"assetID"`
	Confs    *bwConfs `json:"confs,omitempty"`
}
type dexFullMatch = dexMatch[*dexFullCoin]
type dexFullOrder = dexOrder[*dexFullCoin]

func fullCoin(c *bwCoin) *dexFullCoin {
	if c == nil || c.StringID == "" {
		return nil
	}
	return &dexFullCoin{StringID: c.StringID, AssetID: c.AssetID, Confs: c.Confs}
}

// normalizeDexFullOrder maps a webserver core.Order into the rich (confs-bearing)
// shape, mirroring rpcserver parseCoreOrder/parseMatches but preserving each
// coin's asset and confirmation counts.
func normalizeDexFullOrder(o *bwOrder) *dexFullOrder {
	return normalizeDexOrder(o, fullCoin)
}

// GetDcrdexSingleOrderHandler returns one order with live swap-coin confirmation
// counts, from the webserver /api/order route (core.Order). The RPC myorders feed
// and the orders archive omit confs; this is the only source of live confs, used
// by the order-detail swap tracker.
func GetDcrdexSingleOrderHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID == "" {
		http.Error(w, "id is required", http.StatusBadRequest)
		return
	}
	dexCall(w, r, dexWebSession, 30*time.Second, func(ctx context.Context, client *bisonw.WebClient) (any, error) {
		raw, err := client.Order(ctx, req.ID)
		if err != nil {
			return nil, err
		}
		var o bwOrder
		if err := json.Unmarshal(raw, &o); err != nil {
			return nil, fmt.Errorf("decode order: %w", err)
		}
		return normalizeDexFullOrder(&o), nil
	})
}

// CancelDcrdexOrderHandler cancels an active order by its hex order ID.
func CancelDcrdexOrderHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OrderID string `json:"orderID"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.OrderID == "" {
		http.Error(w, "orderID is required", http.StatusBadRequest)
		return
	}
	dexDo(w, r, dexUnlockedClient, 30*time.Second, func(ctx context.Context, client *bisonw.Client) error {
		return client.Cancel(ctx, req.OrderID)
	})
}

// PlaceDcrdexOrderHandler places a limit or market order. Qty and Rate are in
// atomic units. This spends real funds on mainnet; the dashboard calls it only
// on explicit user action.
func PlaceDcrdexOrderHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Host    string            `json:"host"`
		IsLimit bool              `json:"isLimit"`
		Sell    bool              `json:"sell"`
		Base    uint32            `json:"base"`
		Quote   uint32            `json:"quote"`
		Qty     uint64            `json:"qty"`
		Rate    uint64            `json:"rate"`
		TifNow  bool              `json:"tifNow"`
		Options map[string]string `json:"options"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Host == "" || req.Qty == 0 {
		http.Error(w, "host and qty are required", http.StatusBadRequest)
		return
	}
	dexCall(w, r, dexWebSession, 60*time.Second, func(ctx context.Context, client *bisonw.WebClient) (any, error) {
		return client.Trade(ctx, req.Host, req.IsLimit, req.Sell, req.Base, req.Quote, req.Qty, req.Rate, req.TifNow, req.Options)
	})
}

// GetDcrdexActionsHandler returns the actions bisonw is waiting on the user
// for. The daemon raises these as notifications at a severity it never stores,
// so a dashboard that was not connected when one fired can only discover it
// here; this list, not the notification, is what the UI recovers from.
func GetDcrdexActionsHandler(w http.ResponseWriter, r *http.Request) {
	dexCall(w, r, dexWebSession, 30*time.Second, func(ctx context.Context, client *bisonw.WebClient) (any, error) {
		return client.PendingActions(ctx)
	})
}

// TakeDcrdexActionHandler answers one of those requests. The action body is
// opaque here and forwarded as the daemon defines it per action kind.
func TakeDcrdexActionHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	var req struct {
		AssetID  uint32          `json:"assetID"`
		ActionID string          `json:"actionID"`
		Action   json.RawMessage `json:"action"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ActionID == "" {
		http.Error(w, "actionID is required", http.StatusBadRequest)
		return
	}
	client, ok := dexWebSession(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	if err := client.TakeAction(ctx, req.AssetID, req.ActionID, req.Action); err != nil {
		dexWriteErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PreDcrdexAccelerateHandler returns what accelerating this order would look
// like: the swap chain's current effective fee rate, the network suggestion,
// the fundable rate range, and a warning when the previous swap or acceleration
// was under an hour ago. Read-only, no password. Every failure here is terminal
// for the attempt (no change to spend, already confirmed, accelerated ten times
// already, change locked by another order), so the caller shows the error
// rather than a disabled control.
func PreDcrdexAccelerateHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OrderID string `json:"orderID"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.OrderID == "" {
		http.Error(w, "orderID is required", http.StatusBadRequest)
		return
	}
	dexCall(w, r, dexWebSession, 30*time.Second, func(ctx context.Context, client *bisonw.WebClient) (any, error) {
		return client.PreAccelerate(ctx, req.OrderID)
	})
}

// DcrdexAccelerationEstimateHandler returns the fee an acceleration to newRate
// would cost, in atoms of the order's from asset. Read-only, no password.
func DcrdexAccelerationEstimateHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OrderID string `json:"orderID"`
		NewRate uint64 `json:"newRate"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.OrderID == "" || req.NewRate == 0 {
		http.Error(w, "orderID and newRate are required", http.StatusBadRequest)
		return
	}
	dexCall(w, r, dexWebSession, 30*time.Second, func(ctx context.Context, client *bisonw.WebClient) (any, error) {
		fee, err := client.AccelerationEstimate(ctx, req.OrderID, req.NewRate)
		if err != nil {
			return nil, err
		}
		return map[string]uint64{"fee": fee}, nil
	})
}

// AccelerateDcrdexOrderHandler broadcasts a child transaction lifting the
// order's unconfirmed swap chain to newRate, returning its id. bisonw would
// take the password from the session cache; this spends a fee, so it is
// demanded per call as the send route does.
func AccelerateDcrdexOrderHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OrderID string `json:"orderID"`
		NewRate uint64 `json:"newRate"`
		AppPass string `json:"appPass"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.OrderID == "" || req.NewRate == 0 {
		http.Error(w, "orderID and newRate are required", http.StatusBadRequest)
		return
	}
	if req.AppPass == "" {
		http.Error(w, "appPass is required", http.StatusBadRequest)
		return
	}
	dexCall(w, r, dexWebSession, 60*time.Second, func(ctx context.Context, client *bisonw.WebClient) (any, error) {
		txID, err := client.AccelerateOrder(ctx, req.AppPass, req.OrderID, req.NewRate)
		if err != nil {
			return nil, err
		}
		return map[string]string{"txID": txID}, nil
	})
}

// PreDcrdexOrderHandler returns bisonw's pre-order estimate (swap + redeem fee
// estimates and the per-asset order options) for a prospective order, so the
// order form can show fees and options before the user commits. Read-only; goes
// through the webserver, which the RPC server has no equivalent for.
func PreDcrdexOrderHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Host    string            `json:"host"`
		IsLimit bool              `json:"isLimit"`
		Sell    bool              `json:"sell"`
		Base    uint32            `json:"base"`
		Quote   uint32            `json:"quote"`
		Qty     uint64            `json:"qty"`
		Rate    uint64            `json:"rate"`
		TifNow  bool              `json:"tifNow"`
		Options map[string]string `json:"options"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Host == "" || req.Qty == 0 {
		http.Error(w, "host and qty are required", http.StatusBadRequest)
		return
	}
	dexCall(w, r, dexWebSession, 30*time.Second, func(ctx context.Context, client *bisonw.WebClient) (any, error) {
		return client.PreOrder(ctx, req.Host, req.IsLimit, req.Sell, req.Base, req.Quote, req.Qty, req.Rate, req.TifNow, req.Options)
	})
}

// MaxDcrdexBuyHandler returns the largest buy order fundable at the given rate on
// the market, with fee estimates. Webserver-only route.
func MaxDcrdexBuyHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Host  string `json:"host"`
		Base  uint32 `json:"base"`
		Quote uint32 `json:"quote"`
		Rate  uint64 `json:"rate"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Host == "" || req.Rate == 0 {
		http.Error(w, "host and rate are required", http.StatusBadRequest)
		return
	}
	dexCall(w, r, dexWebSession, 30*time.Second, func(ctx context.Context, client *bisonw.WebClient) (any, error) {
		return client.MaxBuy(ctx, req.Host, req.Base, req.Quote, req.Rate)
	})
}

// MaxDcrdexSellHandler returns the largest sell order fundable on the market,
// with fee estimates. Webserver-only route.
func MaxDcrdexSellHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Host  string `json:"host"`
		Base  uint32 `json:"base"`
		Quote uint32 `json:"quote"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Host == "" {
		http.Error(w, "host is required", http.StatusBadRequest)
		return
	}
	dexCall(w, r, dexWebSession, 30*time.Second, func(ctx context.Context, client *bisonw.WebClient) (any, error) {
		return client.MaxSell(ctx, req.Host, req.Base, req.Quote)
	})
}

// GetDcrdexAssetsHandler serves the embedded DCRDEX supported-asset catalog
// (wallet definitions and config-option schemas), which the bisonw RPC does not
// expose. Used by the frontend to drive the create-wallet forms.
func GetDcrdexAssetsHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Write(dexassets.Raw())
}

// CreateDcrdexAssetWalletHandler creates a wallet for an arbitrary asset from a
// schema-driven config map. The DCR onboarding wallet has its own dedicated
// handler (CreateDcrdexWalletHandler) that wires the pinned dex account; this
// generic path serves every other asset. Requires the DEX session unlocked.
func CreateDcrdexAssetWalletHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AssetID    uint32            `json:"assetID"`
		WalletType string            `json:"walletType"`
		Config     map[string]string `json:"config"`
		WalletPass string            `json:"walletPass"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.WalletType == "" {
		http.Error(w, "assetID and walletType are required", http.StatusBadRequest)
		return
	}
	// bisonw's webserver cuts responses at its 2min write timeout.
	dexDo(w, r, dexWebSession, 110*time.Second, func(ctx context.Context, client *bisonw.WebClient) error {
		return client.NewWallet(ctx, req.AssetID, req.WalletType, req.Config, req.WalletPass)
	})
}

// DexWalletTx is a wallet transaction with amounts converted to conventional
// units in the backend.
type DexWalletTx struct {
	Type        uint32  `json:"type"`
	ID          string  `json:"id"`
	Amount      float64 `json:"amount"`
	Fees        float64 `json:"fees"`
	BlockNumber uint64  `json:"blockNumber"`
	Timestamp   uint64  `json:"timestamp"`
	Recipient   string  `json:"recipient,omitempty"`
	TokenID     *uint32 `json:"tokenID,omitempty"`
	// FeeSymbol names the fee's asset when it is not the wallet's own: a
	// token wallet pays its fees in the parent chain's coin.
	FeeSymbol string `json:"feeSymbol,omitempty"`
}

type rawWalletTx struct {
	Type        uint32  `json:"type"`
	ID          string  `json:"id"`
	Amount      uint64  `json:"amount"`
	Fees        uint64  `json:"fees"`
	BlockNumber uint64  `json:"blockNumber"`
	Timestamp   uint64  `json:"timestamp"`
	TokenID     *uint32 `json:"tokenID"`
	Recipient   *string `json:"recipient"`
}

func convWalletTx(assetID uint32, t rawWalletTx) DexWalletTx {
	amtFactor := dexassets.ConvFactor(assetID)
	if t.TokenID != nil {
		amtFactor = dexassets.ConvFactor(*t.TokenID)
	}
	feeAsset := dexassets.FeeAsset(assetID)
	out := DexWalletTx{
		Type:        t.Type,
		ID:          t.ID,
		Amount:      atomsToConv(t.Amount, amtFactor),
		Fees:        atomsToConv(t.Fees, dexassets.ConvFactor(feeAsset)),
		BlockNumber: t.BlockNumber,
		Timestamp:   t.Timestamp,
		TokenID:     t.TokenID,
	}
	if feeAsset != assetID {
		out.FeeSymbol = dexassets.Symbol(feeAsset)
	}
	if t.Recipient != nil {
		out.Recipient = *t.Recipient
	}
	return out
}

// pendingDexTx builds a pending (mempool) wallet transaction for the dcrwallet
// "dex" account from a gRPC transaction detail, classifying it as a receive or
// send by the net change to the account. bisonw's txhistory only records
// external receives once they are mined, so these surface incoming deposits (and
// outgoing sends) that are still in the mempool.
func pendingDexTx(assetID uint32, t *pb.TransactionDetails, txid string, credit, debit int64) DexWalletTx {
	conv := dexassets.ConvFactor(assetID)
	var typ uint32
	var amtAtoms, feeAtoms uint64
	if credit >= debit {
		typ = 2 // Receive
		amtAtoms = uint64(credit - debit)
	} else {
		typ = 1 // Send
		fee := t.GetFee()
		feeAtoms = uint64(fee)
		spent := debit - credit // amount sent + fee
		if spent > fee {
			amtAtoms = uint64(spent - fee)
		} else {
			amtAtoms = uint64(spent)
		}
	}
	return DexWalletTx{
		Type:        typ,
		ID:          txid,
		Amount:      atomsToConv(amtAtoms, conv),
		Fees:        atomsToConv(feeAtoms, conv),
		BlockNumber: 0,
		Timestamp:   uint64(t.GetTimestamp()),
	}
}

// dexTxIDs caches the set of txids belonging to the dcrwallet "dex" account, used
// to scope the DEX Decred wallet history (bisonw's txhistory is wallet-wide and
// carries no account field), plus the account's current unmined txs so mempool
// deposits surface before bisonw records them. Refreshed on first-page loads and
// after a short TTL.
var (
	dexTxIDMu     sync.Mutex
	dexTxIDSet    map[string]struct{}
	dexUnminedTxs []DexWalletTx
	dexTxIDAt     time.Time
	// dexTxIDHeight is the wallet tip as of the last scan; the next scan
	// resumes just below it instead of walking the whole history again.
	// dexTxIDClient is the client the cache was built against - a wallet
	// switch swaps it, and the old wallet's txids must not scope the new one.
	dexTxIDHeight int32
	dexTxIDClient pb.WalletServiceClient
)

const (
	dexTxIDTTL = 30 * time.Second
	// dexTxIDReorgDepth is how far below the last tip a rescan starts, so a
	// shallow reorg is re-attributed. Mirrors bisonw's own blockQueryBuffer.
	dexTxIDReorgDepth = 3
)

// dexAccountTxIDs returns the txids in the dcrwallet "dex" account via
// listtransactions (account-scoped). fresh forces a recompute (used on first-page
// loads so new deposits appear); otherwise a cached set is reused across "Load
// more" pagination.
func dexAccountTxIDs(ctx context.Context, fresh bool) (map[string]struct{}, []DexWalletTx, error) {
	dexTxIDMu.Lock()
	defer dexTxIDMu.Unlock()
	if rpc.WalletGrpcClient != dexTxIDClient {
		dexTxIDSet, dexUnminedTxs, dexTxIDAt, dexTxIDHeight = nil, nil, time.Time{}, 0
		dexTxIDClient = rpc.WalletGrpcClient
	}
	if !fresh && dexTxIDSet != nil && time.Since(dexTxIDAt) < dexTxIDTTL {
		return dexTxIDSet, dexUnminedTxs, nil
	}
	if rpc.WalletGrpcClient == nil {
		return nil, nil, fmt.Errorf("wallet gRPC client not initialized")
	}
	// Resolve the dcrwallet "dex" account number. (listtransactions cannot filter
	// by account, and its per-entry account tag is unreliable for sends to
	// non-wallet scripts like fidelity bonds, so use GetTransactions instead.)
	accts, err := rpc.WalletGrpcClient.Accounts(ctx, &pb.AccountsRequest{})
	if err != nil {
		return nil, nil, err
	}
	var dexAcct uint32
	found := false
	for _, a := range accts.GetAccounts() {
		if a.GetAccountName() == dexAccountName {
			dexAcct = a.GetAccountNumber()
			found = true
			break
		}
	}
	if !found {
		// The account may appear later; dexTxIDHeight stays 0 so the first
		// scan after that is a full one.
		set := map[string]struct{}{}
		dexTxIDSet, dexUnminedTxs, dexTxIDAt = set, nil, time.Now()
		return set, nil, nil
	}

	// Read the tip before streaming so a block landing mid-stream falls inside
	// the next scan's overlap rather than being skipped.
	best, err := rpc.WalletGrpcClient.BestBlock(ctx, &pb.BestBlockRequest{})
	if err != nil {
		return nil, nil, err
	}

	// Resume just below the last scanned tip: txids never leave an account, so
	// the set only grows, and the overlap re-attributes a shallow reorg. A tx
	// that conflicts away leaves a stale entry, which is harmless - the set
	// only selects which bisonw history rows are shown, and a vanished tx has
	// no row. Cold caches scan the whole history once.
	var start int32
	if dexTxIDSet != nil && dexTxIDHeight > dexTxIDReorgDepth {
		start = dexTxIDHeight - dexTxIDReorgDepth
	}

	// Stream the wallet's transactions (only the wallet's own, across all
	// accounts) and keep those that credit or spend the dex account. Per-tx
	// Credits[].Account / Debits[].PreviousAccount reliably attribute bond
	// posts, swaps and deposits to the dex account; the net of the two also
	// sizes the unmined txs for the pending rows.
	stream, err := rpc.WalletGrpcClient.GetTransactions(ctx, &pb.GetTransactionsRequest{
		StartingBlockHeight: start,
		EndingBlockHeight:   -1,
	})
	if err != nil {
		return nil, nil, err
	}
	set := map[string]struct{}{}
	for txid := range dexTxIDSet {
		set[txid] = struct{}{}
	}
	var pending []DexWalletTx
	add := func(details []*pb.TransactionDetails, unmined bool) {
		for _, t := range details {
			var credit, debit int64
			touches := false
			for _, c := range t.GetCredits() {
				if c.GetAccount() == dexAcct {
					credit += c.GetAmount()
					touches = true
				}
			}
			for _, d := range t.GetDebits() {
				if d.GetPreviousAccount() == dexAcct {
					debit += d.GetPreviousAmount()
					touches = true
				}
			}
			if !touches {
				continue
			}
			h, herr := chainhash.NewHash(t.GetHash())
			if herr != nil {
				continue
			}
			txid := h.String()
			set[txid] = struct{}{}
			if unmined {
				pending = append(pending, pendingDexTx(bisonw.AssetDCR, t, txid, credit, debit))
			}
		}
	}
	for {
		resp, rerr := stream.Recv()
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return nil, nil, rerr
		}
		if mined := resp.GetMinedTransactions(); mined != nil {
			add(mined.GetTransactions(), false)
		}
		add(resp.GetUnminedTransactions(), true)
	}
	dexTxIDSet, dexUnminedTxs, dexTxIDAt = set, pending, time.Now()
	dexTxIDHeight = int32(best.GetHeight())
	return set, pending, nil
}

// GetDcrdexWalletTxsHandler returns a wallet's transaction history (amounts in
// conventional units). Query: assetID (required), n, refID, past. For the Decred
// wallet the history is scoped to the dcrwallet "dex" account.
func GetDcrdexWalletTxsHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	assetID, err := strconv.ParseUint(r.URL.Query().Get("assetID"), 10, 32)
	if err != nil {
		http.Error(w, "assetID is required", http.StatusBadRequest)
		return
	}
	num, _ := strconv.Atoi(r.URL.Query().Get("n"))
	refID := r.URL.Query().Get("refID")
	past := r.URL.Query().Get("past") == "true"
	client, ok := dexClient(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	if uint32(assetID) != bisonw.AssetDCR {
		raw, err := client.TxHistory(ctx, uint32(assetID), num, refID, past)
		if err != nil {
			dexWriteErr(w, err)
			return
		}
		var txs []rawWalletTx
		if err := json.Unmarshal(raw, &txs); err != nil {
			http.Error(w, "decode txs: "+err.Error(), http.StatusBadGateway)
			return
		}
		out := make([]DexWalletTx, 0, len(txs))
		for _, t := range txs {
			out = append(out, convWalletTx(uint32(assetID), t))
		}
		json.NewEncoder(w).Encode(out)
		return
	}

	// Decred: keep only txs belonging to the "dex" account. bisonw returns the
	// whole wallet's history with no account field, so accumulate across bisonw
	// pages until we have a full page of dex-account txs (the frontend treats a
	// short page as "no more"). refID == "" means a first-page load/reload.
	want := num
	if want <= 0 {
		want = 25
	}
	if want > 500 {
		want = 500
	}
	dexSet, dexPending, err := dexAccountTxIDs(ctx, refID == "")
	if err != nil {
		dexWriteErr(w, err)
		return
	}
	cursor, cursorPast := refID, past
	out := make([]DexWalletTx, 0, want)
	const maxPages = 20
	for i := 0; i < maxPages && len(out) < want; i++ {
		raw, err := client.TxHistory(ctx, uint32(assetID), want, cursor, cursorPast)
		if err != nil {
			dexWriteErr(w, err)
			return
		}
		var txs []rawWalletTx
		if err := json.Unmarshal(raw, &txs); err != nil {
			http.Error(w, "decode txs: "+err.Error(), http.StatusBadGateway)
			return
		}
		if len(txs) == 0 {
			break
		}
		for _, t := range txs {
			if _, ok := dexSet[t.ID]; ok {
				out = append(out, convWalletTx(uint32(assetID), t))
			}
		}
		if len(txs) < want {
			break // bisonw history exhausted
		}
		cursor, cursorPast = txs[len(txs)-1].ID, true
	}
	// On a first-page load, prepend any unmined dex-account txs that bisonw's
	// history does not have yet (an incoming deposit still in the mempool) so they
	// show as pending, newest first.
	if refID == "" && len(dexPending) > 0 {
		have := make(map[string]bool, len(out))
		for _, t := range out {
			have[t.ID] = true
		}
		pend := make([]DexWalletTx, 0, len(dexPending))
		for _, u := range dexPending {
			if !have[u.ID] {
				pend = append(pend, u)
			}
		}
		sort.Slice(pend, func(i, j int) bool { return pend[i].Timestamp > pend[j].Timestamp })
		out = append(pend, out...)
	}
	if len(out) > want {
		out = out[:want]
	}
	json.NewEncoder(w).Encode(out)
}

// dexSendSession and sendDexWalletTx are the two calls a test cannot make for
// real: the session gate reads rpc's logged-in web client, and Send spends.
var (
	dexSendSession  = dexWebSession
	sendDexWalletTx = func(ctx context.Context, web *bisonw.WebClient, appPass string, assetID uint32, atoms uint64, address string, subtract bool) (string, error) {
		return web.Send(ctx, appPass, assetID, atoms, address, subtract)
	}
)

// SendDcrdexWalletHandler sends a conventional amount of an asset to an address.
// The amount is converted to atoms in the backend. Spends real funds; bisonw's
// send route refuses the session password cache, so the app password is
// re-entered in the request body for this action. Subtract has bisonw take the
// network fee out of the amount.
func SendDcrdexWalletHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AssetID  uint32  `json:"assetID"`
		Value    float64 `json:"value"`
		Address  string  `json:"address"`
		AppPass  string  `json:"appPass"`
		Subtract bool    `json:"subtract"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Address == "" || req.Value <= 0 {
		http.Error(w, "assetID, value and address are required", http.StatusBadRequest)
		return
	}
	if req.AppPass == "" {
		http.Error(w, "appPass is required", http.StatusBadRequest)
		return
	}
	atoms, err := dexassets.ToAtoms(req.AssetID, req.Value)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	dexCall(w, r, dexSendSession, 60*time.Second, func(ctx context.Context, client *bisonw.WebClient) (any, error) {
		coin, err := sendDexWalletTx(ctx, client, req.AppPass, req.AssetID, atoms, req.Address, req.Subtract)
		if err != nil {
			return nil, err
		}
		return map[string]string{"coin": coin}, nil
	})
}

// EstimateDcrdexSendFeeHandler estimates the network fee to send from a wallet and
// validates the address, over the bisonw webserver (the RPC server does not expose
// fee estimation). The fee is returned in conventional units of the fee asset (the
// parent chain for a token), with that asset's symbol.
func EstimateDcrdexSendFeeHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AssetID  uint32  `json:"assetID"`
		Value    float64 `json:"value"`
		Address  string  `json:"address"`
		Subtract bool    `json:"subtract"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Address == "" || req.Value <= 0 {
		http.Error(w, "assetID, value and address are required", http.StatusBadRequest)
		return
	}
	atoms, err := dexassets.ToAtoms(req.AssetID, req.Value)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	dexCall(w, r, dexWebSession, 30*time.Second, func(ctx context.Context, client *bisonw.WebClient) (any, error) {
		txFee, validAddr, err := client.EstimateSendTxFee(ctx, req.AssetID, req.Address, atoms, req.Subtract, false)
		if err != nil {
			return nil, err
		}
		feeAsset := dexassets.FeeAsset(req.AssetID)
		return map[string]any{
			"fee":          atomsToConv(txFee, dexassets.ConvFactor(feeAsset)),
			"feeSymbol":    dexassets.Symbol(feeAsset),
			"validAddress": validAddr,
		}, nil
	})
}

// dexWalletAction is the body every simple wallet action posts. Each handler
// reads the fields it needs.
type dexWalletAction struct {
	AssetID uint32 `json:"assetID"`
	Force   bool   `json:"force"`
	Disable bool   `json:"disable"`
	Address string `json:"address"`
}

func dexWalletActionBody(r *http.Request) (dexWalletAction, error) {
	var req dexWalletAction
	err := json.NewDecoder(r.Body).Decode(&req)
	return req, err
}

// OpenDcrdexWalletHandler unlocks a wallet. Requires the DEX session unlocked.
func OpenDcrdexWalletHandler(w http.ResponseWriter, r *http.Request) {
	req, err := dexWalletActionBody(r)
	if err != nil {
		http.Error(w, "assetID is required", http.StatusBadRequest)
		return
	}
	dexDo(w, r, dexWebSession, 30*time.Second, func(ctx context.Context, client *bisonw.WebClient) error {
		return client.OpenWallet(ctx, req.AssetID)
	})
}

// CloseDcrdexWalletHandler locks a wallet.
func CloseDcrdexWalletHandler(w http.ResponseWriter, r *http.Request) {
	dexWalletExec(w, r, func(ctx context.Context, client *bisonw.Client, req dexWalletAction) error {
		return client.CloseWallet(ctx, req.AssetID)
	})
}

// ToggleDcrdexWalletHandler enables or disables a wallet.
func ToggleDcrdexWalletHandler(w http.ResponseWriter, r *http.Request) {
	dexWalletExec(w, r, func(ctx context.Context, client *bisonw.Client, req dexWalletAction) error {
		return client.ToggleWalletStatus(ctx, req.AssetID, req.Disable)
	})
}

// dexWalletExec is the shared body of the simple wallet actions, which differ
// only in the bisonw call.
func dexWalletExec(w http.ResponseWriter, r *http.Request,
	act func(ctx context.Context, client *bisonw.Client, req dexWalletAction) error) {
	req, err := dexWalletActionBody(r)
	if err != nil {
		http.Error(w, "assetID is required", http.StatusBadRequest)
		return
	}
	dexDo(w, r, dexUnlockedClient, 30*time.Second, func(ctx context.Context, client *bisonw.Client) error {
		return act(ctx, client, req)
	})
}

// RescanDcrdexWalletHandler triggers a wallet rescan.
func RescanDcrdexWalletHandler(w http.ResponseWriter, r *http.Request) {
	dexWalletExec(w, r, func(ctx context.Context, client *bisonw.Client, req dexWalletAction) error {
		return client.RescanWallet(ctx, req.AssetID, req.Force)
	})
}

// GetDcrdexWalletPeersHandler returns a wallet's peers (raw). Query: assetID.
func GetDcrdexWalletPeersHandler(w http.ResponseWriter, r *http.Request) {
	assetID, err := strconv.ParseUint(r.URL.Query().Get("assetID"), 10, 32)
	if err != nil {
		http.Error(w, "assetID is required", http.StatusBadRequest)
		return
	}
	dexCall(w, r, dexClient, 15*time.Second, func(ctx context.Context, client *bisonw.Client) (any, error) {
		return client.WalletPeers(ctx, uint32(assetID))
	})
}

// dexWalletPeerExec is the shared body of the peer add/remove pair.
func dexWalletPeerExec(w http.ResponseWriter, r *http.Request,
	act func(ctx context.Context, client *bisonw.Client, assetID uint32, addr string) error) {
	req, err := dexWalletActionBody(r)
	if err != nil || req.Address == "" {
		http.Error(w, "assetID and address are required", http.StatusBadRequest)
		return
	}
	dexDo(w, r, dexUnlockedClient, 30*time.Second, func(ctx context.Context, client *bisonw.Client) error {
		return act(ctx, client, req.AssetID, req.Address)
	})
}

// AddDcrdexWalletPeerHandler adds a persistent peer to a wallet.
func AddDcrdexWalletPeerHandler(w http.ResponseWriter, r *http.Request) {
	dexWalletPeerExec(w, r, func(ctx context.Context, client *bisonw.Client, assetID uint32, addr string) error {
		return client.AddWalletPeer(ctx, assetID, addr)
	})
}

// RemoveDcrdexWalletPeerHandler removes a persistent peer from a wallet.
func RemoveDcrdexWalletPeerHandler(w http.ResponseWriter, r *http.Request) {
	dexWalletPeerExec(w, r, func(ctx context.Context, client *bisonw.Client, assetID uint32, addr string) error {
		return client.RemoveWalletPeer(ctx, assetID, addr)
	})
}

// GetDcrdexNotificationsHandler returns up to `n` recent bisonw notifications
// (raw: type, topic, subject, details, severity, stamp, acked, id) for the
// notifications panel. Defaults to 50.
func GetDcrdexNotificationsHandler(w http.ResponseWriter, r *http.Request) {
	n := 50
	if v, err := strconv.Atoi(r.URL.Query().Get("n")); err == nil && v > 0 {
		n = v
	}
	dexCall(w, r, dexClient, 15*time.Second, func(ctx context.Context, client *bisonw.Client) (any, error) {
		return client.Notifications(ctx, n)
	})
}

// dexRateCache caches Kraken USD rates across requests.
var dexRateCache = exchangerate.New(services.ExternalTransport())

// GetDcrdexRatesHandler returns a map of asset symbol to USD price for the DEX
// fiat display. Rates come from Kraken (direct USD pair, or BTC pair converted
// via BTC/USD); if Kraken is unreachable it falls back to Bison Relay's feed
// for DCR and BTC.
func GetDcrdexRatesHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	// Exchange rates turned off: no price, and nobody is asked for one.
	if !services.ExchangeRatesEnabled() {
		writeJSON(w, map[string]float64{})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	rates, err := dexRateCache.USD(ctx)
	if err != nil || len(rates) == 0 {
		rates = map[string]float64{}
		if raw, berr := rpc.BrclientdRates(ctx); berr == nil {
			var br struct {
				DcrUsd float64 `json:"dcr_usd"`
				BtcUsd float64 `json:"btc_usd"`
			}
			if json.Unmarshal(raw, &br) == nil {
				if br.DcrUsd > 0 {
					rates["dcr"] = br.DcrUsd
				}
				if br.BtcUsd > 0 {
					rates["btc"] = br.BtcUsd
				}
			}
		}
	}
	json.NewEncoder(w).Encode(rates)
}

// ExportDcrdexSeedHandler returns the bisonw application seed for backup. The
// app password must be re-entered in the request body (not taken from the
// session) for this sensitive action. The seed is never persisted.
func ExportDcrdexSeedHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AppPass string `json:"appPass"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.AppPass == "" {
		http.Error(w, "appPass is required", http.StatusBadRequest)
		return
	}
	dexCall(w, r, dexClient, 15*time.Second, func(ctx context.Context, client *bisonw.Client) (any, error) {
		seed, err := client.AppSeed(ctx, req.AppPass)
		if err != nil {
			return nil, err
		}
		return map[string]string{"seed": seed}, nil
	})
}

// MarkDcrdexSeedBackedUpHandler records that the user has backed up the app seed,
// clearing the unlock backup reminder. dcrdex keeps no such flag, so it lives in
// the dashboard config.
func MarkDcrdexSeedBackedUpHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if err := setDcrdexSeedBackedUp(true); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	json.NewEncoder(w).Encode(map[string]bool{"ok": true})
}

// DiscoverDcrdexAccountHandler re-discovers the account on a DEX server (used
// after a seed restore, since a restored client has no record of which servers
// it registered with) and reports whether it is already paid, i.e. has a live
// fidelity bond. A successful discover records the account locally, so the UI
// can then treat the account as registered and skip bond posting.
func DiscoverDcrdexAccountHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Host string `json:"host"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Host == "" {
		http.Error(w, "host is required", http.StatusBadRequest)
		return
	}
	// bisonw's webserver cuts responses at its 2min write timeout.
	dexCall(w, r, dexWebSession, 110*time.Second, func(ctx context.Context, client *bisonw.WebClient) (any, error) {
		paid, err := client.DiscoverAccount(ctx, req.Host, "")
		if err != nil {
			return nil, err
		}
		return map[string]bool{"paid": paid}, nil
	})
}
