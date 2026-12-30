// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"dcrpulse/internal/alerts"
	"dcrpulse/internal/config"
	"dcrpulse/internal/rpc"
	"github.com/karamble/dcrairgap"
)

var walletNameRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// walletLifecycleMu serializes wallet switch, close, create, delete, and
// chain-mode restart transitions so supervisor pointer updates, filesystem
// removals, and gRPC client reconnections never interleave.
var walletLifecycleMu sync.Mutex

// ValidateWalletName enforces a safe, filesystem-friendly wallet name. The
// "imported" name is reserved by dcrwallet for its private-key bucket.
func ValidateWalletName(name string) error {
	if !walletNameRe.MatchString(name) {
		return fmt.Errorf("wallet name must be 1-64 characters of letters, numbers, dash or underscore")
	}
	if name == "imported" {
		return fmt.Errorf("%q is a reserved wallet name", name)
	}
	return nil
}

// SwitchWallet makes name the active wallet: it pauses sync, closes the current
// wallet, repoints the supervisor at the new wallet's appdata, waits for the
// daemon to relaunch, reconnects gRPC, and opens the new wallet.
func SwitchWallet(ctx context.Context, name, publicPass string) error {
	if err := ValidateWalletName(name); err != nil {
		return err
	}
	walletLifecycleMu.Lock()
	defer walletLifecycleMu.Unlock()
	// Refused before any lookup so a busy wallet reports the worker holding it
	// rather than whichever daemon call fails first. Re-selecting the active
	// wallet only reloads it, so it is exempt: the workers already belong to it.
	if name != ActiveWalletName() {
		if err := walletSwitchGuard(); err != nil {
			return err
		}
		if err := dexTradeGuard(ctx); err != nil {
			return err
		}
	}
	network, err := CurrentNetwork(ctx)
	if err != nil {
		return err
	}
	if !walletExistsByName(name, network) {
		return fmt.Errorf("wallet %q not found", name)
	}

	if ActiveWalletName() == name {
		if loaded, _ := CheckWalletLoaded(ctx); loaded {
			return nil
		}
	}

	PauseSync()
	defer ResumeSync()

	// Clean unload of the current wallet before its daemon is killed.
	closeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	if err := CloseWallet(closeCtx); err != nil {
		wlltLog.Warnf("Switch wallet: close current (continuing): %v", err)
	}
	cancel()

	reconnected := false
	defer func() {
		if !reconnected && ActiveWalletName() == name {
			rctx, rcancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer rcancel()
			reconnectStackServices(rctx, name)
		}
	}()
	if err := SetActiveWallet(name, network); err != nil {
		return fmt.Errorf("select wallet: %w", err)
	}

	if err := waitForSupervisor(ctx, name); err != nil {
		return err
	}
	if err := rpc.ReconnectWalletGrpc(); err != nil {
		return fmt.Errorf("reconnect after switch: %w", err)
	}
	if err := rpc.WaitForWalletDaemon(ctx); err != nil {
		return fmt.Errorf("wait for daemon after switch: %w", err)
	}
	if err := OpenWallet(ctx, publicPass); err != nil {
		return err
	}
	touchLastAccess(network, name)
	reconnected = true
	reconnectStackServices(ctx, name)
	return nil
}

// reconnectStackServices repoints the dcrlnd / DEX / Bison Relay clients at the
// newly active wallet's per-wallet certs (including watch-only wallets, or
// empty paths when no wallet is active) and clears secrets carried from the
// previous profile. The daemons relaunch independently (driven by the shared
// control pointer); these clients reconnect best-effort and each service's
// status machine resolves the rest (needs-unlock / needs-setup / syncing).
func reconnectStackServices(ctx context.Context, name string) {
	// Per-wallet daemon conditions from the previous wallet no longer apply,
	// and event watchers must reseed on the new wallet's state instead of
	// flooding its history as "new".
	alerts.ResolveCategories(alerts.CategoryLightning, alerts.CategoryDex, alerts.CategoryBisonrelay)
	resetAlertWatcherBaselines()
	rpc.DropDcrdexSession()
	dropLightningGraphSnapshot()
	if name == "" {
		rpc.ReconnectDcrlnd("", "")
		rpc.UpdateDcrdexCertPaths("", "")
		rpc.UpdateBrclientdCerts("", "", "")
		ReconnectBrclientdNotifs()
		return
	}
	rpc.ReconnectDcrlnd(config.DcrlndTLSCert(name), config.DcrlndMacaroon(name))
	rpc.UpdateDcrdexCertPaths(config.DcrdexCert(name), config.DcrdexWSCert(name))
	_, network := DaemonWalletSelection()
	if network == "" {
		if n, err := CurrentNetwork(ctx); err == nil && n != "" {
			network = n
		} else {
			network = "mainnet"
		}
	}
	rpc.UpdateBrclientdCerts(
		config.BrclientdServerCert(name, network),
		config.BrclientdClientCert(name, network),
		config.BrclientdClientKey(name, network),
	)
	ReconnectBrclientdNotifs()
}

// CloseActiveWallet closes the current wallet and idles the supervisor so the UI
// returns to the wallet list.
func CloseActiveWallet(ctx context.Context) error {
	walletLifecycleMu.Lock()
	defer walletLifecycleMu.Unlock()
	if err := walletSwitchGuard(); err != nil {
		return err
	}
	if err := dexTradeGuard(ctx); err != nil {
		return err
	}

	PauseSync()
	defer ResumeSync()

	closeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	if err := CloseWallet(closeCtx); err != nil {
		wlltLog.Warnf("Close active wallet (continuing): %v", err)
	}
	cancel()

	// The previous profile's DEX session and daemon certs must not leak after close.
	defer func() {
		if ActiveWalletName() == "" {
			rctx, rcancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer rcancel()
			reconnectStackServices(rctx, "")
		}
	}()
	rpc.DropDcrdexSession()
	return ClearActiveWallet()
}

// CreateNamedWallet creates a new seed-based wallet under the given name,
// switching the daemon to its appdata first, then running the standard
// create/restore flow.
func CreateNamedWallet(ctx context.Context, name, publicPass string, privatePass []byte, seedHex string, discoverAccounts bool) error {
	walletLifecycleMu.Lock()
	defer walletLifecycleMu.Unlock()
	network, err := newWalletSlot(ctx, name)
	if err != nil {
		return err
	}

	PauseSync()
	defer ResumeSync()

	if err := switchDaemonToNewWallet(ctx, name, network); err != nil {
		return err
	}
	// The active wallet is already this one, so the stack clients must be
	// repointed at its certs even when the create below fails. Skipping that on
	// the error path leaves them serving the previous wallet's paths, which
	// strands Lightning behind a cert it can no longer verify.
	defer func() {
		rctx, rcancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer rcancel()
		finishWalletCreate(rctx, network, name)
	}()

	return CreateNewWallet(ctx, publicPass, privatePass, seedHex, discoverAccounts)
}

// CreateNamedWatchOnlyWallet creates a watching-only wallet (from an xpub) under
// the given name, using the same supervisor handshake as a seed-based create.
// accountIndex optionally records the BIP44 index of the xpub's device account
// for the wallet's default account 0, so offline signing derives against the
// right account even when the wallet was created from a non-zero device account.
func CreateNamedWatchOnlyWallet(ctx context.Context, name, publicPass, xpub string, accountIndex *uint32, device dcrairgap.Device) error {
	walletLifecycleMu.Lock()
	defer walletLifecycleMu.Unlock()
	network, err := newWalletSlot(ctx, name)
	if err != nil {
		return err
	}
	if err := CheckAccountXpub(ctx, xpub); err != nil {
		return err
	}

	PauseSync()
	defer ResumeSync()

	if err := switchDaemonToNewWallet(ctx, name, network); err != nil {
		return err
	}
	defer func() {
		rctx, rcancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer rcancel()
		finishWalletCreate(rctx, network, name)
	}()
	if err := CreateWatchOnlyWallet(ctx, publicPass, xpub); err != nil {
		return err
	}
	// CreateWatchingOnlyWallet opens the wallet; ensure it is loaded for the
	// supervisor's sync, then tag the per-wallet config. dcrwallet reports
	// WatchingOnly=true, so the OpenWallet capture reconfirms it on every open.
	if err := OpenWallet(ctx, publicPass); err != nil {
		wlltLog.Warnf("Watch-only create: ensure open: %v", err)
	}
	cacheWatchOnly(ctx, true)
	if device.String() != "" {
		if err := SetSigningDevice(ctx, device); err != nil {
			wlltLog.Warnf("Watch-only create: record signing device %s: %v", device, err)
		}
	}
	if accountIndex != nil {
		if err := SetXpubAccountIndex(ctx, 0, *accountIndex); err != nil {
			wlltLog.Warnf("Watch-only create: record account index %d: %v", *accountIndex, err)
		}
	}
	return nil
}

// newWalletSlot validates a new wallet name and ensures it does not already
// exist, returning the current network. Shared by the create paths.
func newWalletSlot(ctx context.Context, name string) (string, error) {
	if err := ValidateWalletName(name); err != nil {
		return "", err
	}
	network, err := CurrentNetwork(ctx)
	if err != nil {
		return "", err
	}
	if walletExistsByName(name, network) {
		return "", fmt.Errorf("wallet %q already exists", name)
	}
	if err := claimWalletServiceData(name); err != nil {
		return "", err
	}
	return network, nil
}

// claimWalletServiceData refuses a new wallet name while service data filed
// under it remains, and otherwise clears a stale removal marker so no
// supervisor removes the new wallet's trees.
func claimWalletServiceData(name string) error {
	if left := leftoverWalletData(name); len(left) > 0 {
		if purgePending(name) {
			return fmt.Errorf("wallet %q is still being removed (%s data remain); try again shortly", name, strings.Join(left, ", "))
		}
		return fmt.Errorf("%s data of an earlier wallet named %q remain; choose another name", strings.Join(left, ", "), name)
	}
	if err := os.Remove(walletPurgeMarker(name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("clear removal marker: %w", err)
	}
	return nil
}

// walletServiceDir is a daemon's data tree filed under a wallet's name. local
// trees sit on a read-write mount the dashboard removes itself; the others are
// removed by their own supervisor.
type walletServiceDir struct {
	label string
	dir   string
	local bool
}

const (
	lightningDataLabel  = "Lightning"
	bisonRelayDataLabel = "Bison Relay"
	dexDataLabel        = "DCRDEX"
)

// walletServiceDirs lists the service trees kept under a wallet's name; a var
// so tests can point it at temp dirs.
var walletServiceDirs = func(name string) []walletServiceDir {
	return []walletServiceDir{
		{lightningDataLabel, config.DcrlndDir(name), true},
		{bisonRelayDataLabel, config.BrclientdDir(name), false},
		{dexDataLabel, config.DcrdexDir(name), false},
	}
}

// walletPurgeDir holds one marker per deleted wallet; the brclientd and dcrdex
// supervisors remove that wallet's trees when they see it.
var walletPurgeDir = func() string { return filepath.Join(config.StackControlDir(), "purge") }

func walletPurgeMarker(name string) string { return filepath.Join(walletPurgeDir(), name) }

func purgePending(name string) bool { return fileExists(walletPurgeMarker(name)) }

// leftoverWalletData names the service trees on disk for a wallet name. The
// default wallet's trees are the service roots, so it has none of its own.
func leftoverWalletData(name string) []string {
	if name == config.DefaultWalletName {
		return nil
	}
	var left []string
	for _, d := range walletServiceDirs(name) {
		if walletDirExists(d.dir) {
			left = append(left, d.label)
		}
	}
	return left
}

// removeWalletServiceData leaves a marker for the supervisors that own a
// deleted wallet's other trees, then removes its local ones.
func removeWalletServiceData(name string) error {
	if err := os.MkdirAll(walletPurgeDir(), 0o755); err != nil {
		return fmt.Errorf("mark wallet for removal: %w", err)
	}
	if err := os.WriteFile(walletPurgeMarker(name), nil, 0o644); err != nil {
		return fmt.Errorf("mark wallet for removal: %w", err)
	}
	for _, d := range walletServiceDirs(name) {
		if d.local {
			if err := os.RemoveAll(d.dir); err != nil {
				return fmt.Errorf("remove %s data: %w", d.label, err)
			}
		}
	}
	return nil
}

// switchDaemonToNewWallet runs the supervisor handshake that brings a fresh
// dcrwallet up against a new wallet's appdata: close the current wallet, point
// the supervisor at the new one, wait for the relaunch, reconnect the gRPC
// clients, and wait for the loader to answer. Caller must hold PauseSync.
func switchDaemonToNewWallet(ctx context.Context, name, network string) (retErr error) {
	if err := walletSwitchGuard(); err != nil {
		return err
	}
	if err := dexTradeGuard(ctx); err != nil {
		return err
	}

	closeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	if err := CloseWallet(closeCtx); err != nil {
		wlltLog.Warnf("Create wallet: close current (continuing): %v", err)
	}
	cancel()

	defer func() {
		if retErr != nil && ActiveWalletName() == name {
			rctx, rcancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer rcancel()
			reconnectStackServices(rctx, name)
		}
	}()
	if err := SetActiveWallet(name, network); err != nil {
		return fmt.Errorf("select new wallet: %w", err)
	}
	if err := waitForSupervisor(ctx, name); err != nil {
		return err
	}
	if err := rpc.ReconnectWalletGrpc(); err != nil {
		return fmt.Errorf("reconnect for new wallet: %w", err)
	}
	if err := rpc.WaitForWalletDaemon(ctx); err != nil {
		return fmt.Errorf("wait for daemon for new wallet: %w", err)
	}
	return nil
}

// finishWalletCreate runs the post-create steps shared by every create path:
// stamp last-access and repoint the dcrlnd / DEX / Bison Relay clients at the new
// wallet's per-wallet certs, exactly as a switch does; without this the clients
// stay pinned to the previously active wallet's certs (cert-mismatch on DEX,
// wrong node for Lightning).
func finishWalletCreate(ctx context.Context, network, name string) {
	touchLastAccess(network, name)
	reconnectStackServices(ctx, name)
}

// DeleteWallet permanently removes a non-active wallet's data, its dashboard
// config and its Lightning, Bison Relay and DCRDEX data, as Decrediton removes a
// wallet's folder. This is irreversible and does NOT back up: the UI gates it
// behind a typed "DELETE" confirmation. The default wallet cannot be deleted; it is the
// fallback wallet and its appdata root holds the shared control dirs.
func DeleteWallet(ctx context.Context, name string) error {
	if err := ValidateWalletName(name); err != nil {
		return err
	}
	if name == config.DefaultWalletName {
		return fmt.Errorf("the default wallet cannot be deleted")
	}
	walletLifecycleMu.Lock()
	defer walletLifecycleMu.Unlock()
	if name == ActiveWalletName() {
		return fmt.Errorf("close the wallet before deleting it")
	}
	network, err := CurrentNetwork(ctx)
	if err != nil {
		return err
	}

	dataDir := config.WalletAppdataDir(name)
	if !walletDirExists(dataDir) {
		return fmt.Errorf("wallet %q not found", name)
	}

	return removeWalletFiles(name, dataDir, config.WalletDir(network, name))
}

// removeWalletFiles removes a wallet's appdata (wallet.db and all data) last:
// until then the wallet is still listed, so a delete cut short, by a shutdown
// or a failure, can simply be repeated.
func removeWalletFiles(name, dataDir, cfgDir string) error {
	if err := removeWalletServiceData(name); err != nil {
		return err
	}
	// The dashboard-side config directory holds metadata only.
	if err := os.RemoveAll(cfgDir); err != nil {
		wlltLog.Warnf("Delete wallet: remove config dir: %v", err)
	}
	if err := os.RemoveAll(dataDir); err != nil {
		return fmt.Errorf("remove wallet data: %w", err)
	}
	wlltLog.Infof("Permanently deleted wallet %q (%s)", name, dataDir)
	return nil
}

// waitForSupervisor blocks until the dcrwallet entrypoint supervisor reports it
// is running the named wallet, or ctx expires.
func waitForSupervisor(ctx context.Context, name string) error {
	want := config.ResolveWalletAppdata(name)
	for {
		if st, err := readWalletState(); err == nil {
			if st.Running == name && st.Appdata == want && st.PID > 0 {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("timed out waiting for wallet daemon to switch to %q", name)
		case <-time.After(1 * time.Second):
		}
	}
}

func touchLastAccess(network, name string) {
	cfg, err := config.LoadWalletCfg(network, name)
	if err != nil {
		wlltLog.Warnf("Touch last access: load cfg: %v", err)
		return
	}
	if err := cfg.SetLastAccess(time.Now().Unix()); err != nil {
		wlltLog.Warnf("Touch last access: set: %v", err)
		return
	}
	if err := cfg.Save(); err != nil {
		wlltLog.Warnf("Touch last access: save: %v", err)
	}
}
