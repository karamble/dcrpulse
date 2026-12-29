// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package handlers

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"dcrpulse/internal/msig"
	"dcrpulse/internal/rpc"
	"dcrpulse/internal/services"
	"dcrpulse/internal/types"
	"dcrpulse/internal/utils"

	"github.com/decred/dcrd/dcrutil/v4"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "decred.org/dcrwallet/v5/rpc/walletrpc"
)

// StartWalletRescan exposes the gRPC rescan starter to subsystems that
// cannot import handlers (the msig ladder schedules deferred rescans for
// imports that may postdate their funding).
func StartWalletRescan(beginHeight int64) {
	if beginHeight < 0 {
		beginHeight = 0
	}
	startGen := services.WalletGeneration()
	go startRescanForGen(startGen, int32(beginHeight))
}

// startRescanViaGrpc runs one rescan at a time; overlapping requests coalesce
// into a single follow-up pass from the lowest requested begin height.
func startRescanViaGrpc(beginHeight int32) {
	startRescanForGen(services.WalletGeneration(), beginHeight)
}

func startRescanForGen(startGen uint64, beginHeight int32) {
	if services.WalletGeneration() != startGen {
		return
	}
	if !services.BeginRescan(int64(beginHeight)) {
		return
	}
	for {
		if services.WalletGeneration() != startGen {
			_, _ = services.EndRescan()
			return
		}
		started := time.Now()
		if rescanStream(beginHeight) {
			services.RecordRescanCompletedForGen(startGen, int64(beginHeight), started)
		}
		next, again := services.EndRescan()
		if !again {
			return
		}
		if services.WalletGeneration() != startGen {
			_, _ = services.EndRescan()
			return
		}
		beginHeight = int32(next)
	}
}

// rescanStream initiates a blockchain rescan using gRPC and broadcasts progress.
// It reports whether the rescan ran to its end.
func rescanStream(beginHeight int32) bool {
	if rpc.WalletGrpcClient == nil {
		wlltLog.Error("Cannot start gRPC rescan: gRPC client not initialized")
		return false
	}

	ctx := context.Background()
	req := &pb.RescanRequest{
		BeginHeight: beginHeight,
	}

	stream, err := rpc.WalletGrpcClient.Rescan(ctx, req)
	if err != nil {
		wlltLog.Errorf("Failed to start gRPC rescan: %v", err)
		return false
	}
	completed := false

	wlltLog.Info("gRPC rescan stream started - broadcasting progress updates")

	// Receive and broadcast progress updates
	for {
		update, err := stream.Recv()
		if err == io.EOF {
			wlltLog.Info("gRPC rescan stream completed")
			completed = true
			break
		}
		if err != nil {
			wlltLog.Errorf("gRPC rescan stream error: %v", err)
			break
		}

		// Update the unified SyncSnapshot so all subscribers (incl. the
		// WebSocket fan-out below) see consistent rescan state.
		services.MarkRescanProgress(update.RescannedThrough)

		wlltLog.Debugf("Rescan progress: block %d", update.RescannedThrough)
	}

	services.MarkRescanFinished()
	wlltLog.Info("Rescan completed - all transactions imported")
	return completed
}

// Pending rescan tracking is now in services package

// GetWalletStatusHandler handles requests for wallet status
func GetWalletStatusHandler(w http.ResponseWriter, r *http.Request) {
	if !walletRPCReady(w) || !dcrdReadyForWallet(w) {
		return
	}

	status, err := services.FetchWalletStatus(r.Context())
	if err != nil {
		wlltLog.Errorf("Error fetching wallet status: %v", err)
		respondDaemonError(w, r, services.LogComponentDcrwallet, err)
		return
	}

	writeJSON(w, status)
}

// fetchWalletDashboard is a seam so the timeout path can be tested without a
// wallet; mirrors stopAgentSurface in auth.go.
var fetchWalletDashboard = services.FetchWalletDashboardData

// GetWalletDashboardHandler handles requests for complete wallet dashboard data
func GetWalletDashboardHandler(w http.ResponseWriter, r *http.Request) {
	if !walletRPCReady(w) || !dcrdReadyForWallet(w) {
		return
	}

	// 20s accommodates wallet rescans, which slow every RPC.
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	data, err := fetchWalletDashboard(ctx)
	// Checked before err: a fetch cut short by the deadline carries zeroed
	// balances with no error, and a 200 would render them as real. 408 keeps
	// the page's last good figures.
	if ctx.Err() != nil {
		wlltLog.Warn("Wallet dashboard request timed out")
		http.Error(w, "Wallet dashboard request timed out - wallet may be rescanning", http.StatusRequestTimeout)
		return
	}
	if err != nil {
		wlltLog.Errorf("Error fetching wallet dashboard data: %v", err)
		respondDaemonError(w, r, services.LogComponentDcrwallet, err)
		return
	}
	writeJSON(w, data)
}

// ImportXpubHandler handles xpub import requests
// rejectWatchOnly writes a 400 and returns true when the active wallet is
// watching-only. Spend/sign handlers call it as an upfront guard so the user
// gets a clear "watch-only" message instead of a deep dcrwallet signing error;
// the frontend also hides these actions for watch-only wallets.
func rejectWatchOnly(w http.ResponseWriter, r *http.Request) bool {
	if services.ActiveWalletIsWatchOnly(r.Context()) {
		http.Error(w, "This wallet is watch-only and cannot spend or sign.", http.StatusBadRequest)
		return true
	}
	return false
}

func ImportXpubHandler(w http.ResponseWriter, r *http.Request) {
	if !walletRPCReady(w) {
		return
	}

	var req types.ImportXpubRequest
	if !decodeRequest(w, r, &req) {
		return
	}

	// Decode the key for the connected network: another network's key, a
	// corrupt one or a private one is refused.
	if err := services.CheckAccountXpub(r.Context(), strings.TrimSpace(req.Xpub)); err != nil {
		writeJSON(w, types.ImportXpubResponse{Success: false, Message: err.Error()})
		return
	}

	// Validate the account name. An xpub import creates its own new watch-only
	// account, so it must never reuse a reserved system account (imported/mixed/
	// unmixed/lightning/dex) or an existing account name.
	accountName := strings.TrimSpace(req.AccountName)
	if accountName == "" {
		http.Error(w, "accountName required", http.StatusBadRequest)
		return
	}
	if len(accountName) > 50 {
		http.Error(w, "accountName must be 50 characters or fewer", http.StatusBadRequest)
		return
	}
	// AccountIndex is optional (only set when the user will spend from this account
	// via offline signing). When provided it must be a valid hardened account index
	// that no existing account already maps - a duplicate index would make offline
	// signing ambiguous about which account to derive against.
	if req.AccountIndex != nil {
		if *req.AccountIndex >= 1<<31 {
			http.Error(w, "accountIndex must be a BIP44 account index (0 to 2147483647)", http.StatusBadRequest)
			return
		}
		guardCtx, guardCancel := context.WithTimeout(r.Context(), 5*time.Second)
		acct, used := services.Bip44IndexInUse(guardCtx, *req.AccountIndex)
		guardCancel()
		if used {
			http.Error(w, fmt.Sprintf("BIP44 account index %d is already imported (wallet account %s)", *req.AccountIndex, acct), http.StatusConflict)
			return
		}
	}
	if services.IsReservedAccountName(accountName) {
		http.Error(w, fmt.Sprintf("%q is a reserved account name", accountName), http.StatusBadRequest)
		return
	}
	checkCtx, checkCancel := context.WithTimeout(r.Context(), 5*time.Second)
	accts, aerr := services.FetchAllAccounts(checkCtx)
	checkCancel()
	if aerr != nil {
		wlltLog.Errorf("Import xpub: list accounts: %v", aerr)
		http.Error(w, "failed to check existing accounts", http.StatusBadGateway)
		return
	}
	for _, a := range accts {
		if strings.EqualFold(a.AccountName, accountName) {
			http.Error(w, "An account with that name already exists", http.StatusConflict)
			return
		}
	}
	// Reject re-importing a key that already backs an existing account, under
	// any name or index (compared by pubkey, so metadata cannot mask it).
	dupCtx, dupCancel := context.WithTimeout(r.Context(), 10*time.Second)
	dupAcct, dup, dupErr := services.XpubAlreadyImported(dupCtx, strings.TrimSpace(req.Xpub))
	dupCancel()
	if dupErr == nil && dup {
		http.Error(w, fmt.Sprintf("this xpub is already imported as account %q", dupAcct), http.StatusConflict)
		return
	}

	// Import the xpub asynchronously
	// We run it in a goroutine and return immediately so the frontend doesn't timeout
	wlltLog.Infof("Starting xpub import for account: %s", accountName)

	startGen := services.WalletGeneration()
	doneMaint := services.BeginWalletMaintenance()

	// Start the import in a goroutine
	// WebSocket stream will automatically detect and show rescan progress
	go func() {
		defer doneMaint()
		ctx := context.Background()
		if services.WalletGeneration() != startGen {
			return
		}

		// Step 1: Import xpub
		// Encode params with json.Marshal so a quote or backslash in the account
		// name or xpub cannot break the JSON-RPC request.
		acctParam, _ := json.Marshal(accountName)
		xpubParam, _ := json.Marshal(req.Xpub)
		params := []json.RawMessage{acctParam, xpubParam}

		wlltLog.Infof("Step 1/3: Importing xpub for account '%s'", accountName)
		result, err := rpc.WalletClient.RawRequest(ctx, "importxpub", params)
		if err != nil {
			wlltLog.Errorf("Failed to import xpub: %v", err)
			return
		}
		wlltLog.Infof("Xpub import completed: %v", string(result))

		if services.WalletGeneration() != startGen {
			wlltLog.Warnf("Aborting xpub post-import setup for %q: active wallet changed", accountName)
			return
		}

		// If the user supplied a BIP44 account index, record it so offline signing
		// derives against the right account on the device. The imported account's
		// dcrwallet number (>= 2^31) is resolved by name. Omitted for a monitor-only
		// xpub - no mapping is stored.
		if req.AccountIndex != nil {
			accts, aerr := services.FetchAllAccounts(ctx)
			if aerr != nil {
				wlltLog.Warnf("Failed to resolve imported account %q to record BIP44 index: %v", accountName, aerr)
			} else if services.WalletGeneration() == startGen {
				for _, a := range accts {
					if strings.EqualFold(a.AccountName, accountName) && a.AccountNumber >= importedAccountNumber {
						if serr := services.SetXpubAccountIndex(ctx, a.AccountNumber, *req.AccountIndex); serr != nil {
							wlltLog.Warnf("Failed to record BIP44 index for account %q: %v", accountName, serr)
						}
						break
					}
				}
			}
		}

		if services.WalletGeneration() != startGen {
			return
		}

		// Step 2: Discover address usage
		wlltLog.Info("Step 2/3: Discovering address usage across blockchain...")
		_, err = rpc.WalletClient.RawRequest(ctx, "discoverusage", nil)
		if err != nil {
			wlltLog.Errorf("Failed to discover address usage: %v", err)
			return
		}
		wlltLog.Info("Address discovery completed - wallet database updated")

		// Step 3: Wait for wallet to be ready, then rescan from block 0 via gRPC
		wlltLog.Info("Step 3/3: Waiting 5 seconds for wallet to load transaction filter...")
		time.Sleep(5 * time.Second)
		if services.WalletGeneration() != startGen {
			return
		}

		// Start gRPC rescan from genesis
		wlltLog.Info("Starting gRPC rescan from block 0...")
		startRescanForGen(startGen, 0)
	}()

	// Return immediately - the frontend will poll wallet status to track rescan progress
	response := types.ImportXpubResponse{
		Success: true,
		Message: fmt.Sprintf("Xpub import started for account '%s'. Now discovering addresses and rescanning blockchain. This typically takes 5-30 minutes.", accountName),
	}

	writeJSON(w, response)
}

// RescanWalletHandler handles wallet rescan requests
func RescanWalletHandler(w http.ResponseWriter, r *http.Request) {
	if !walletRPCReady(w) {
		return
	}

	var req types.RescanRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		// Default to full rescan from genesis
		req.BeginHeight = 0
	}

	// Start rescan in a goroutine - it's a long-running operation
	// The gRPC Rescan() method will stream progress updates that the WebSocket handler can forward
	wlltLog.Infof("Starting wallet rescan from block %d via gRPC", req.BeginHeight)

	startGen := services.WalletGeneration()
	doneMaint := services.BeginWalletMaintenance()

	go func() {
		defer doneMaint()
		ctx := context.Background()
		if services.WalletGeneration() != startGen {
			return
		}

		// Step 1: Discover address usage via JSON-RPC. This scans the gap limit
		// across every existing account (including imported xpub accounts) for a
		// watch-only wallet, and re-derives addresses for a seeded wallet. Account
		// discovery is intentionally not requested: it needs the seed's cointype
		// private key, which a watch-only wallet does not have, and a seeded wallet
		// only discovers accounts during the restore wizard.
		wlltLog.Info("Step 1/2: Discovering address usage across blockchain for all accounts...")
		_, err := rpc.WalletClient.RawRequest(ctx, "discoverusage", nil)
		if err != nil {
			wlltLog.Errorf("Failed to discover address usage: %v", err)
			return
		}
		wlltLog.Info("Address discovery completed - wallet database updated")

		// Step 2: Wait for wallet to load transaction filter
		wlltLog.Info("Step 2/2: Waiting 5 seconds for wallet to load transaction filter...")
		time.Sleep(5 * time.Second)
		if services.WalletGeneration() != startGen {
			return
		}

		// Step 3: Start rescan via gRPC - this provides a progress stream
		wlltLog.Infof("Starting gRPC rescan from block %d...", req.BeginHeight)
		startRescanForGen(startGen, int32(req.BeginHeight))
	}()

	// Return immediately so frontend can start polling for progress
	response := types.RescanResponse{
		Success: true,
		Message: fmt.Sprintf("Discovering addresses and rescanning blockchain from block %d. This may take 30+ minutes.", req.BeginHeight),
	}

	writeJSON(w, response)
}

func GetSyncProgressHandler(w http.ResponseWriter, r *http.Request) {
	snap := services.GetSyncSnapshot()
	payload := snapshotPayload(snap)
	writeJSON(w, payload)
}

// ListTransactionsHandler handles requests for wallet transaction history
func ListTransactionsHandler(w http.ResponseWriter, r *http.Request) {
	if !walletRPCReady(w) {
		return
	}

	// Parse query parameters
	query := r.URL.Query()
	count := 50 // default
	from := 0   // default

	if c := query.Get("count"); c != "" {
		if parsed, err := fmt.Sscanf(c, "%d", &count); err == nil && parsed == 1 {
			// count parsed successfully
		}
	}
	if f := query.Get("from"); f != "" {
		if parsed, err := fmt.Sscanf(f, "%d", &from); err == nil && parsed == 1 {
			// from parsed successfully
		}
	}

	// Create context with timeout
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	// Fetch transactions
	transactions, err := services.ListTransactions(ctx, count, from)
	if err != nil {
		wlltLog.Errorf("Error listing transactions: %v", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	annotateDexSwaps(ctx, transactions.Transactions)

	writeJSON(w, transactions)
}

// ExportTransactionsHandler serves a Decrediton-format CSV export of the
// wallet's transaction history or statistics. Query: type (one of
// transactions, tickets, votetime, balances, dailybalances; default
// transactions). The CSV is built fully before sending so a failure mid-build
// surfaces as a clean error instead of a truncated download.
func ExportTransactionsHandler(w http.ResponseWriter, r *http.Request) {
	if !walletGRPCReady(w) {
		return
	}

	typ := r.URL.Query().Get("type")
	if typ == "" {
		typ = "transactions"
	}
	if !services.ExportTypes[typ] {
		http.Error(w, "Unknown export type", http.StatusBadRequest)
		return
	}

	// Full-history replay (Balances/Daily Balances) can take well beyond the
	// 10s used for the paged listing, so allow a generous window.
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()

	var buf bytes.Buffer
	if err := services.ExportWalletCSV(ctx, &buf, typ); err != nil {
		wlltLog.Errorf("Error exporting %s CSV: %v", typ, err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	filename := fmt.Sprintf("dcrpulse-%s-%d.csv", typ, time.Now().Unix())
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=\""+filename+"\"")
	w.Write(buf.Bytes())
}

// snapshotPayload renders a SyncSnapshot as the WebSocket / sync-progress JSON.
func snapshotPayload(snap services.SyncSnapshot) map[string]interface{} {
	isRescanning := snap.Phase == services.SyncPhaseFetchingCfilters ||
		snap.Phase == services.SyncPhaseFetchingHeaders ||
		snap.Phase == services.SyncPhaseDiscoverAddresses ||
		snap.Phase == services.SyncPhaseRescanning

	scanHeight, chainHeight := phaseProgress(snap)
	progress := snap.RescanProgressPc
	switch snap.Phase {
	case services.SyncPhaseRescanning:
		// progress = snap.RescanProgressPc (already assigned)
	case services.SyncPhaseFetchingHeaders:
		// Time-based ratio, mirroring Decrediton's
		// AnimatedLinearProgressFull: how far through the blockchain's
		// timestamp range we have synced.
		if snap.FirstHeaderTime > 0 && snap.LastHeaderTime > snap.FirstHeaderTime {
			now := time.Now().Unix()
			denom := now - snap.FirstHeaderTime
			if denom > 0 {
				p := float64(snap.LastHeaderTime-snap.FirstHeaderTime) / float64(denom) * 100
				if p > 100 {
					p = 100
				}
				progress = p
			}
		} else {
			progress = 0
		}
	default:
		if chainHeight > 0 {
			progress = float64(scanHeight) / float64(chainHeight) * 100
			if progress > 100 {
				progress = 100
			}
		}
	}
	message := ""
	switch snap.Phase {
	case services.SyncPhaseRescanning:
		message = fmt.Sprintf("Rescanning... %d/%d blocks (%.1f%%)", snap.RescanThrough, snap.RescanFrom, snap.RescanProgressPc)
	case services.SyncPhaseFetchingCfilters:
		if snap.CfiltersEnd > snap.CfiltersStart {
			message = fmt.Sprintf("Fetching committed filters (block %d → %d)", snap.CfiltersStart, snap.CfiltersEnd)
		} else {
			message = "Fetching committed filters"
		}
	case services.SyncPhaseFetchingHeaders:
		if snap.HeadersCount > 0 {
			message = fmt.Sprintf("Fetching block headers (%d fetched)", snap.HeadersCount)
		} else {
			message = "Fetching block headers"
		}
	case services.SyncPhaseDiscoverAddresses:
		message = "Discovering addresses"
	case services.SyncPhaseSynced:
		message = "Synced"
	case services.SyncPhaseUnsynced:
		message = "Not yet synced"
	default:
		message = "Sync state unknown"
	}
	if !snap.DaemonConnected {
		message = "Disconnected from dcrd"
	}
	return map[string]interface{}{
		"isRescanning":    isRescanning,
		"scanHeight":      scanHeight,
		"chainHeight":     chainHeight,
		"progress":        progress,
		"message":         message,
		"phase":           string(snap.Phase),
		"daemonConnected": snap.DaemonConnected,
		"peerCount":       snap.PeerCount,
		"cfiltersStart":   snap.CfiltersStart,
		"cfiltersEnd":     snap.CfiltersEnd,
		"headersCount":    snap.HeadersCount,
		"firstHeaderTime": snap.FirstHeaderTime,
		"lastHeaderTime":  snap.LastHeaderTime,
	}
}

// phaseProgress returns (numerator, denominator) for the progress bar in the current sync phase.
func phaseProgress(snap services.SyncSnapshot) (int64, int64) {
	chainTip := int64(0)
	if rpc.DcrdClient != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		if h, err := rpc.DcrdClient.GetBlockCount(ctx); err == nil {
			chainTip = h
		}
		cancel()
	}
	switch snap.Phase {
	case services.SyncPhaseRescanning:
		return int64(snap.RescanThrough), snap.RescanFrom
	case services.SyncPhaseFetchingHeaders:
		// HeadersCount is fetched-this-session; FetchHeadersNotification
		// has no usable height for a block-of-block bar. Time-based
		// progress is computed in snapshotPayload; return (0, 0) so the
		// frontend hides the "Block X of Y" line.
		return 0, 0
	case services.SyncPhaseFetchingCfilters:
		return int64(snap.CfiltersEnd), chainTip
	default:
		return 0, chainTip
	}
}

func GetAccountsHandler(w http.ResponseWriter, r *http.Request) {
	if !walletRPCReady(w) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	accounts, err := services.FetchAllAccounts(ctx)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	shared := msig.SharedAccounts(ctx)
	for i := range accounts {
		accounts[i].SharedWallet = shared[accounts[i].AccountNumber]
	}
	writeJSON(w, accounts)
}

// importedAccountNumber is dcrwallet's reserved bucket for unencrypted
// private-key imports. It cannot be renamed and is never returned by
// NextAccount.
const importedAccountNumber uint32 = 2147483647

func CreateAccountHandler(w http.ResponseWriter, r *http.Request) {
	if !walletGRPCReady(w) {
		return
	}
	if rejectWatchOnly(w, r) {
		return
	}

	var req struct {
		AccountName string `json:"accountName"`
		Passphrase  string `json:"passphrase"`
	}
	if !decodeRequest(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.AccountName)
	if name == "" {
		http.Error(w, "accountName required", http.StatusBadRequest)
		return
	}
	if len(name) > 50 {
		http.Error(w, "accountName must be 50 characters or fewer", http.StatusBadRequest)
		return
	}
	if strings.EqualFold(name, "imported") {
		http.Error(w, "'imported' is a reserved account name", http.StatusBadRequest)
		return
	}
	if req.Passphrase == "" {
		http.Error(w, "passphrase required", http.StatusBadRequest)
		return
	}
	passphrase := []byte(req.Passphrase)
	defer utils.Zero(passphrase)
	req.Passphrase = ""

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	num, err := services.CreateAccount(ctx, name, passphrase)
	if err != nil {
		switch {
		case isWrongPassphrase(err):
			http.Error(w, "Wrong passphrase", http.StatusUnauthorized)
		case strings.Contains(strings.ToLower(err.Error()), "already"):
			http.Error(w, "An account with that name already exists", http.StatusConflict)
		default:
			wlltLog.Errorf("CreateAccount failed: %v", err)
			http.Error(w, "create account failed", http.StatusInternalServerError)
		}
		return
	}
	writeJSON(w, map[string]uint32{"accountNumber": num})
}

func RenameAccountHandler(w http.ResponseWriter, r *http.Request) {
	if !walletGRPCReady(w) {
		return
	}

	var req struct {
		AccountNumber uint32 `json:"accountNumber"`
		NewName       string `json:"newName"`
	}
	if !decodeRequest(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.NewName)
	if name == "" {
		http.Error(w, "newName required", http.StatusBadRequest)
		return
	}
	if len(name) > 50 {
		http.Error(w, "newName must be 50 characters or fewer", http.StatusBadRequest)
		return
	}
	if req.AccountNumber == importedAccountNumber {
		http.Error(w, "the imported account cannot be renamed", http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	// dcrwallet's own private-key bucket is never a valid target.
	if strings.EqualFold(name, "imported") {
		http.Error(w, `"imported" is a reserved account name`, http.StatusBadRequest)
		return
	}

	// A reserved name may be claimed while it is still free, so a restored
	// account can be handed back the role it was created for before the feature
	// is enabled. Once a name is in use - or, for lightning, once dcrlnd has
	// bound to an account number - it is refused.
	if services.IsReservedAccountName(name) {
		claimable, cerr := services.IsClaimableReservedName(ctx, name)
		if cerr != nil {
			wlltLog.Errorf("Rename account: claimable check: %v", cerr)
			http.Error(w, "rename failed", http.StatusInternalServerError)
			return
		}
		if !claimable {
			http.Error(w, fmt.Sprintf("%q is already in use", name), http.StatusBadRequest)
			return
		}
	}

	// Block renaming the special accounts other daemons bind to by name
	// (mixed/unmixed/lightning/dex); renaming them breaks those bindings.
	accts, aerr := services.FetchAllAccounts(ctx)
	if aerr != nil {
		wlltLog.Errorf("Rename account: list accounts: %v", aerr)
		http.Error(w, "rename failed", http.StatusInternalServerError)
		return
	}
	for _, a := range accts {
		if a.AccountNumber == req.AccountNumber && services.IsReservedAccountName(a.AccountName) {
			http.Error(w, "this account is reserved and cannot be renamed", http.StatusBadRequest)
			return
		}
		if a.AccountNumber != req.AccountNumber && strings.EqualFold(a.AccountName, name) {
			http.Error(w, "An account with that name already exists", http.StatusConflict)
			return
		}
	}

	if err := services.RenameAccount(ctx, req.AccountNumber, name); err != nil {
		msg := err.Error()
		lower := strings.ToLower(msg)
		switch {
		case strings.Contains(lower, "already"):
			http.Error(w, "An account with that name already exists", http.StatusConflict)
		case strings.Contains(lower, "not found"):
			http.Error(w, "account not found", http.StatusNotFound)
		default:
			wlltLog.Errorf("RenameAccount failed: %v", err)
			http.Error(w, "rename failed", http.StatusInternalServerError)
		}
		return
	}
	writeJSON(w, struct{}{})
}

// ClaimableAccountNamesHandler lists the reserved account names a rename may
// still claim, so the accounts UI can offer them instead of guessing. Shares its
// rule with the rename handler.
func ClaimableAccountNamesHandler(w http.ResponseWriter, r *http.Request) {
	if !walletGRPCReady(w) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	names, err := services.ClaimableReservedNames(ctx)
	if err != nil {
		wlltLog.Errorf("ClaimableReservedNames failed: %v", err)
		http.Error(w, "failed to list claimable account names", http.StatusInternalServerError)
		return
	}
	writeJSON(w, names)
}

type privacyStatusResponse struct {
	Configured    bool    `json:"configured"`
	MixedAccount  *uint32 `json:"mixedAccount,omitempty"`
	ChangeAccount *uint32 `json:"changeAccount,omitempty"`
	MixerRunning  bool    `json:"mixerRunning"`
	LastError     string  `json:"lastError,omitempty"`
}

func PrivacyStatusHandler(w http.ResponseWriter, r *http.Request) {
	if !walletGRPCReady(w) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	mixed, change, configured, err := services.FindPrivacyAccounts(ctx)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	resp := privacyStatusResponse{
		Configured:   configured,
		MixerRunning: services.IsMixerRunning(),
		LastError:    services.LastMixerError(),
	}
	if configured {
		m, c := mixed, change
		resp.MixedAccount = &m
		resp.ChangeAccount = &c
	}

	writeJSON(w, resp)
}

func PrivacySetupHandler(w http.ResponseWriter, r *http.Request) {
	if ready, reason := services.WalletReady(r.Context()); !ready {
		http.Error(w, reason, http.StatusServiceUnavailable)
		return
	}
	if !walletGRPCReady(w) {
		return
	}
	if rejectWatchOnly(w, r) {
		return
	}

	var req struct {
		Passphrase string `json:"passphrase"`
	}
	if !decodeRequest(w, r, &req) {
		return
	}
	if req.Passphrase == "" {
		http.Error(w, "passphrase required", http.StatusBadRequest)
		return
	}
	passphrase := []byte(req.Passphrase)
	defer utils.Zero(passphrase)
	req.Passphrase = ""

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	mixed, change, err := services.SetupPrivacyAccounts(ctx, passphrase)
	if err != nil {
		switch {
		case isWrongPassphrase(err):
			http.Error(w, "Wrong passphrase", http.StatusUnauthorized)
		default:
			wlltLog.Errorf("PrivacySetup failed: %v", err)
			http.Error(w, "privacy setup failed", http.StatusInternalServerError)
		}
		return
	}
	writeJSON(w, map[string]uint32{
		"mixedAccount":  mixed,
		"changeAccount": change,
	})
}

func PrivacyStartHandler(w http.ResponseWriter, r *http.Request) {
	if rpc.AccountMixerClient == nil {
		walletUnavailable(w)
		return
	}
	if rejectWatchOnly(w, r) {
		return
	}

	if services.IsMixerRunning() {
		http.Error(w, "mixer already running", http.StatusConflict)
		return
	}
	// The mixer, the autobuyer, and a manual ticket purchase all spend the
	// mixed account, so the mixer must not start while any of them is active
	// (the autobuyer mixes its buys inline; a manual purchase pauses and
	// restarts the mixer itself).
	if services.IsAutobuyerRunning() {
		http.Error(w, "stop the ticket autobuyer before starting the mixer", http.StatusConflict)
		return
	}
	if services.IsTicketPurchaseInProgress() {
		http.Error(w, "a ticket purchase is in progress; try again once it finishes", http.StatusConflict)
		return
	}

	var req struct {
		Passphrase string `json:"passphrase"`
	}
	if !decodeRequest(w, r, &req) {
		return
	}
	if req.Passphrase == "" {
		http.Error(w, "passphrase required", http.StatusBadRequest)
		return
	}
	passphrase := []byte(req.Passphrase)
	defer utils.Zero(passphrase)
	req.Passphrase = ""

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	mixed, change, configured, err := services.FindPrivacyAccounts(ctx)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if !configured {
		http.Error(w, "privacy not configured — run setup first", http.StatusBadRequest)
		return
	}

	if err := services.StartMixer(passphrase, mixed, 0, change); err != nil {
		if isWrongPassphrase(err) {
			http.Error(w, "Wrong passphrase", http.StatusUnauthorized)
			return
		}
		wlltLog.Errorf("StartMixer failed: %v", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, struct{}{})
}

func PrivacyStopHandler(w http.ResponseWriter, r *http.Request) {
	services.StopMixer()
	writeJSON(w, struct{}{})
}

// MixerDebugHandler reads or toggles MIXC + TKBY debug logging on dcrwallet.
func MixerDebugHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		writeJSON(w, map[string]bool{"enabled": services.MixerDebugEnabled()})
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if !decodeRequest(w, r, &req) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if err := services.SetMixerDebug(ctx, req.Enabled); err != nil {
		wlltLog.Errorf("SetMixerDebug failed: %v", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]bool{"enabled": req.Enabled})
}

func StreamMixerEventsHandler(w http.ResponseWriter, r *http.Request) {
	streamEventsWS(w, r, wlltLog, "mixer-events",
		services.LastMixerEvents(200), services.SubscribeMixerEvents)
}

// MixpoolHandler serves the tracker's latest mixpool snapshot.
func MixpoolHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, services.MixpoolLatest())
}

// MixpoolHistoryHandler serves the closed mix rounds, oldest first.
func MixpoolHistoryHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, services.MixpoolRounds())
}

func GetAccountExtendedPubKeyHandler(w http.ResponseWriter, r *http.Request) {
	if !walletGRPCReady(w) {
		return
	}
	accountStr := r.URL.Query().Get("accountNumber")
	if accountStr == "" {
		http.Error(w, "accountNumber required", http.StatusBadRequest)
		return
	}
	accountU64, err := strconv.ParseUint(accountStr, 10, 32)
	if err != nil {
		http.Error(w, "invalid accountNumber", http.StatusBadRequest)
		return
	}
	accountNum := uint32(accountU64)
	if accountNum == importedAccountNumber {
		http.Error(w, "the imported account has no extended pubkey", http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	xpub, err := services.GetAccountExtendedPubKey(ctx, accountNum)
	if err != nil {
		wlltLog.Errorf("GetAccountExtendedPubKey failed: %v", err)
		http.Error(w, "failed to fetch extended pubkey", http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]string{"xpub": xpub})
}

func ValidateAddressHandler(w http.ResponseWriter, r *http.Request) {
	if !walletGRPCReady(w) {
		return
	}
	address := r.URL.Query().Get("address")
	if address == "" {
		http.Error(w, "address required", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	resp, err := services.ValidateAddress(ctx, address)
	if err != nil {
		http.Error(w, fmt.Sprintf("validate failed: %v", err), http.StatusInternalServerError)
		return
	}
	writeJSON(w, types.ValidateAddressResponse{
		IsValid:       resp.IsValid,
		IsMine:        resp.IsMine,
		AccountNumber: resp.AccountNumber,
		IsInternal:    resp.IsInternal,
		Index:         resp.Index,
	})
}

// Seams so the sign and verify handlers can be tested without a wallet.
var (
	signAddressMessage   = services.SignAddressMessage
	verifyAddressMessage = services.VerifyMessage
)

// SignMessageHandler signs a message with the key behind one of the wallet's
// addresses. The message is signed exactly as sent: trimming it would change
// what the signature covers.
func SignMessageHandler(w http.ResponseWriter, r *http.Request) {
	if !walletGRPCReady(w) || rejectWatchOnly(w, r) {
		return
	}
	var req types.SignMessageRequest
	if !decodeRequest(w, r, &req) {
		return
	}
	address := strings.TrimSpace(req.Address)
	if address == "" || req.Message == "" || req.Passphrase == "" {
		http.Error(w, "address, message and passphrase are required", http.StatusBadRequest)
		return
	}
	if len(req.Passphrase) > 1024 {
		http.Error(w, "Passphrase too long", http.StatusBadRequest)
		return
	}
	passphrase := []byte(req.Passphrase)
	defer utils.Zero(passphrase)
	req.Passphrase = ""
	sig, err := signAddressMessage(r.Context(), address, req.Message, passphrase)
	switch {
	case err == nil:
		writeJSON(w, types.SignMessageResponse{Signature: sig})
	case errors.Is(err, services.ErrInvalidAddress),
		errors.Is(err, services.ErrAddressNotOwned),
		errors.Is(err, services.ErrAddressWatchOnly):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case isWrongPassphrase(err):
		http.Error(w, "Wrong passphrase", http.StatusUnauthorized)
	default:
		respondDaemonError(w, r, services.LogComponentDcrwallet, err)
	}
}

// VerifyMessageHandler checks a base64 signature against an address and
// message. It needs no keys, so a locked or watch-only wallet can verify.
func VerifyMessageHandler(w http.ResponseWriter, r *http.Request) {
	if !walletGRPCReady(w) {
		return
	}
	var req types.VerifyMessageRequest
	if !decodeRequest(w, r, &req) {
		return
	}
	address := strings.TrimSpace(req.Address)
	if address == "" || req.Signature == "" {
		http.Error(w, "address and signature are required", http.StatusBadRequest)
		return
	}
	valid, err := verifyAddressMessage(r.Context(), address, req.Message, req.Signature)
	switch {
	case err == nil:
		writeJSON(w, types.VerifyMessageResponse{Valid: valid})
	case errors.Is(err, services.ErrBadSignatureEncoding):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case status.Code(err) == codes.InvalidArgument:
		http.Error(w, status.Convert(err).Message(), http.StatusBadRequest)
	default:
		respondDaemonError(w, r, services.LogComponentDcrwallet, err)
	}
}

// maxTxAtoms is the total DCR supply in atoms; no single amount or transaction
// total can legitimately exceed it.
const maxTxAtoms = int64(dcrutil.MaxAmount)

// resolveTxOutputs normalizes and validates a construct request into the list of
// recipients to pay. It accepts either the Outputs slice or the legacy single
// Address/AmountAtoms pair. Send-all takes exactly one recipient and ignores its
// amount. Every recipient address is checked for valid format.
func resolveTxOutputs(ctx context.Context, req *types.ConstructTransactionRequest) ([]types.TxRecipient, error) {
	var recipients []types.TxRecipient
	if len(req.Outputs) > 0 {
		recipients = req.Outputs
	} else {
		recipients = []types.TxRecipient{{Address: req.Address, AmountAtoms: req.AmountAtoms}}
	}

	if req.SendAll {
		// Checked before the address lookup so it needs no RPC. Collapsing to
		// the first recipient here would quietly reinterpret the request.
		if len(recipients) != 1 {
			return nil, utils.ErrSendAllSingleRecipient
		}
		if strings.TrimSpace(recipients[0].Address) == "" {
			return nil, fmt.Errorf("address required")
		}
		if vResp, err := services.ValidateAddress(ctx, recipients[0].Address); err != nil || !vResp.IsValid {
			return nil, fmt.Errorf("address has invalid format")
		}
		return []types.TxRecipient{{Address: recipients[0].Address}}, nil
	}

	var total int64
	for _, o := range recipients {
		if strings.TrimSpace(o.Address) == "" {
			return nil, fmt.Errorf("address required")
		}
		if o.AmountAtoms <= 0 {
			return nil, fmt.Errorf("amount must be positive")
		}
		total += o.AmountAtoms
		if o.AmountAtoms > maxTxAtoms || total > maxTxAtoms {
			return nil, fmt.Errorf("amount exceeds total supply")
		}
		if vResp, err := services.ValidateAddress(ctx, o.Address); err != nil || !vResp.IsValid {
			return nil, fmt.Errorf("address has invalid format")
		}
	}
	return recipients, nil
}

func ConstructTransactionHandler(w http.ResponseWriter, r *http.Request) {
	if rpc.WalletGrpcClient == nil || rpc.DecodeMessageClient == nil {
		walletUnavailable(w)
		return
	}
	// Constructing an unsigned transaction uses no private keys, so it is allowed
	// for watch-only wallets to export for offline signing. Signing stays gated in
	// SignPublishTransactionHandler (and dcrwallet rejects signing without keys).
	var req types.ConstructTransactionRequest
	if !decodeRequest(w, r, &req) {
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	recipients, err := resolveTxOutputs(ctx, &req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	resp, err := services.ConstructUnsignedTx(ctx, req.SourceAccount, recipients, req.SendAll)
	if err != nil {
		if services.IsDaemonUnreachable(err) {
			respondDaemonError(w, r, services.LogComponentDcrwallet, err)
			return
		}
		wlltLog.Errorf("ConstructUnsignedTx failed: %v", err)
		http.Error(w, fmt.Sprintf("construct failed: %v", err), http.StatusInternalServerError)
		return
	}

	writeJSON(w, resp)
}

func SignPublishTransactionHandler(w http.ResponseWriter, r *http.Request) {
	if !walletGRPCReady(w) {
		return
	}
	if rejectWatchOnly(w, r) {
		return
	}

	var req types.SignPublishTransactionRequest
	if !decodeRequest(w, r, &req) {
		return
	}
	if req.UnsignedTxHex == "" || req.Passphrase == "" {
		http.Error(w, "unsignedTxHex and passphrase required", http.StatusBadRequest)
		return
	}
	if len(req.Passphrase) > 1024 {
		http.Error(w, "passphrase too long", http.StatusBadRequest)
		return
	}
	txBytes, err := hex.DecodeString(req.UnsignedTxHex)
	if err != nil {
		http.Error(w, "invalid unsigned tx hex", http.StatusBadRequest)
		return
	}
	passphrase := []byte(req.Passphrase)
	defer utils.Zero(passphrase)
	req.Passphrase = ""

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	txHash, err := services.SignAndPublishTransaction(ctx, req.SourceAccount, txBytes, passphrase)
	if err != nil {
		msg := err.Error()
		lower := strings.ToLower(msg)
		switch {
		case errors.Is(err, services.ErrSpendWhileMixing),
			errors.Is(err, services.ErrSpendWhilePurchasing):
			http.Error(w, msg, http.StatusConflict)
		case strings.Contains(lower, "watching only"), strings.Contains(lower, "watchingonly"):
			http.Error(w, "This account is watch-only — cannot sign", http.StatusBadRequest)
		case isWrongPassphrase(err):
			http.Error(w, "Wrong passphrase", http.StatusUnauthorized)
		default:
			wlltLog.Errorf("SignAndPublishTransaction failed: %v", err)
			http.Error(w, "sign/publish failed", http.StatusInternalServerError)
		}
		return
	}
	writeJSON(w, types.SignPublishTransactionResponse{TxHash: txHash})
}

func NextAddressHandler(w http.ResponseWriter, r *http.Request) {
	if rpc.WalletClient == nil || rpc.WalletGrpcClient == nil {
		walletUnavailable(w)
		return
	}
	accountStr := r.URL.Query().Get("account")
	if accountStr == "" {
		accountStr = "0"
	}
	accountU64, err := strconv.ParseUint(accountStr, 10, 32)
	if err != nil {
		http.Error(w, "invalid account", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	addr, index, err := services.NextReceiveAddress(ctx, uint32(accountU64))
	if err != nil {
		wlltLog.Errorf("NextAddress RPC failed: %v", err)
		http.Error(w, fmt.Sprintf("failed to derive address: %v", err), http.StatusInternalServerError)
		return
	}
	writeJSON(w, types.NextAddressResponse{
		Address:       addr,
		AccountNumber: uint32(accountU64),
		Index:         index,
	})
}
