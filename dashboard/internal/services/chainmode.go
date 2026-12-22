// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	pb "decred.org/dcrwallet/v5/rpc/walletrpc"

	"dcrpulse/internal/config"
	"dcrpulse/internal/fsutil"
	"dcrpulse/internal/rpc"
	"dcrpulse/internal/types"
)

// Sync modes of the stack.
const (
	ChainModeFull = "full"
	ChainModeSPV  = "spv"
)

// ErrUnknownChainMode refuses a mode other than full or spv.
var ErrUnknownChainMode = errors.New(`mode must be "full" or "spv"`)

// The sync mode is refused while wallet work would be cut off by the restart.
var (
	ErrModeWhileMixing     = errors.New("stop the privacy mixer or ticket autobuyer before changing the sync mode")
	ErrModeWhilePurchasing = errors.New("wait for the ticket purchase to finish before changing the sync mode")
	ErrModeWhileTrading    = errors.New("cancel your DCRDEX orders, stop its bots and let matched trades settle before switching to SPV")
)

// chainModePath is a var so tests can point the pointer at a temp file.
var chainModePath = config.ChainPointerPath

var chainModeUnreadableOnce sync.Once

// chainModeMu serializes ReadChainMode -> writeChainMode transitions across
// SetChainMode, MarkHandoverIfNodeBehind, and completeHandover. Lock ordering:
// walletLifecycleMu (when taken) precedes chainModeMu so CreateNamedWallet ->
// CreateNewWallet -> MarkHandoverIfNodeBehind never self-deadlocks.
var chainModeMu sync.Mutex

// ReadChainMode returns the stack's sync mode. An absent pointer is a full node,
// as every install was before SPV existed; a damaged one also reads as full,
// the mode that keeps every page working.
func ReadChainMode() types.ChainMode {
	m := types.ChainMode{Mode: ChainModeFull}
	data, err := os.ReadFile(chainModePath())
	if errors.Is(err, fs.ErrNotExist) {
		return m
	}
	if err == nil {
		err = json.Unmarshal(data, &m)
	}
	if err != nil || (m.Mode != ChainModeFull && m.Mode != ChainModeSPV) {
		chainModeUnreadableOnce.Do(func() {
			settLog.Warnf("Sync mode setting %s is unreadable (%v); running as a full node until it is saved again", chainModePath(), err)
		})
		return types.ChainMode{Mode: ChainModeFull, Rev: m.Rev}
	}
	return m
}

func writeChainMode(m types.ChainMode) error {
	if err := os.MkdirAll(filepath.Dir(chainModePath()), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(chainModePath(), data, 0o644)
}

// spvSync reports whether a mode has the wallet syncing over SPV: SPV itself, or
// a full node that has not caught up yet.
func spvSync(m types.ChainMode) bool {
	return m.Mode == ChainModeSPV || m.Handover
}

// SPVActive reports whether the wallet syncs over SPV right now.
func SPVActive() bool { return spvSync(ReadChainMode()) }

// chainTip is the chain height the stack can see: the wallet's own tip while
// it syncs over SPV (dcrd is off, or still behind during a handover), else
// dcrd's. A var so tests can stand in for both.
var chainTip = func(ctx context.Context) (int64, error) {
	if SPVActive() {
		if rpc.WalletGrpcClient == nil {
			return 0, fmt.Errorf("wallet gRPC client not initialized")
		}
		resp, err := rpc.WalletGrpcClient.BestBlock(ctx, &pb.BestBlockRequest{})
		if err != nil {
			return 0, err
		}
		return int64(resp.Height), nil
	}
	if rpc.DcrdClient == nil {
		return 0, fmt.Errorf("dcrd client not initialized")
	}
	return rpc.DcrdClient.GetBlockCount(ctx)
}

// DcrdOff reports whether dcrd is switched off: SPV mode runs no node at all.
// During a handover dcrd runs, it is only still catching up.
func DcrdOff() bool { return ReadChainMode().Mode == ChainModeSPV }

// dcrdSynced reports whether dcrd has finished its initial block download. A var
// so tests can stand in for the node.
var dcrdSynced = func() bool {
	snap := GetNodeSyncSnapshot()
	return snap.Status == "running" && snap.SyncPhase == "synced"
}

// ChainModeStatus is the sync mode as the dashboard shows it.
func ChainModeStatus() types.ChainModeStatus {
	m := ReadChainMode()
	walletSync := "rpc"
	if spvSync(m) {
		walletSync = "spv"
	}
	return types.ChainModeStatus{
		Mode:       m.Mode,
		Handover:   m.Handover,
		DcrdSynced: dcrdSynced(),
		WalletSync: walletSync,
	}
}

// restartSyncAttempt ends the running sync stream so the supervisor opens the
// next one in the current mode, without pausing it.
func restartSyncAttempt() {
	syncCancelMu.Lock()
	if syncCancelFn != nil {
		syncCancelFn()
	}
	syncCancelMu.Unlock()
}

// SetChainMode switches the stack between a full node and SPV.
//
// To SPV, the wallet daemons restart so everything that connects to the wallet
// learns it is SPV now, as after a Tor switch. To full, the wallet keeps syncing
// over SPV until dcrd has caught up and then moves over in place.
func SetChainMode(ctx context.Context, mode string) error {
	if mode != ChainModeFull && mode != ChainModeSPV {
		return ErrUnknownChainMode
	}
	walletLifecycleMu.Lock()
	defer walletLifecycleMu.Unlock()
	chainModeMu.Lock()
	defer chainModeMu.Unlock()
	cur := ReadChainMode()
	if cur.Mode == mode {
		return nil
	}
	switch err := walletSwitchGuard(); {
	case errors.Is(err, ErrSwitchWhileMixing):
		return ErrModeWhileMixing
	case errors.Is(err, ErrSwitchWhilePurchasing):
		return ErrModeWhilePurchasing
	case err != nil:
		return err
	}
	// Only the switch to SPV restarts bisonw; to full it keeps running.
	if mode == ChainModeSPV {
		switch err := dexTradeGuard(ctx); {
		case errors.Is(err, ErrSwitchWhileTrading):
			return ErrModeWhileTrading
		case err != nil:
			return err
		}
	}
	if mode == ChainModeFull {
		next := types.ChainMode{Mode: ChainModeFull, Rev: cur.Rev, Handover: !dcrdSynced()}
		if err := writeChainMode(next); err != nil {
			return err
		}
		if spvSync(cur) != spvSync(next) {
			restartSyncAttempt()
		}
		return nil
	}
	// With dcrd off, the network can only be read back from disk; make sure it
	// is there while dcrd can still answer.
	if _, err := CurrentNetwork(ctx); err != nil {
		return fmt.Errorf("find the network before switching to SPV: %w", err)
	}
	next := types.ChainMode{Mode: ChainModeSPV, Rev: cur.Rev + 1}
	return restartWalletForChainMode(ctx, next)
}

// restartWalletForChainMode writes the new mode and carries the open wallet
// across the daemon restart it triggers, the way a wallet switch does.
func restartWalletForChainMode(ctx context.Context, next types.ChainMode) error {
	name := ActiveWalletName()
	loaded, _ := CheckWalletLoaded(ctx)
	if name == "" || !loaded {
		return writeChainMode(next)
	}
	PauseSync()
	defer ResumeSync()
	closeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	if err := CloseWallet(closeCtx); err != nil {
		wlltLog.Warnf("Sync mode: close wallet (continuing): %v", err)
	}
	cancel()
	if err := writeChainMode(next); err != nil {
		return err
	}
	if err := waitForWalletChainRev(ctx, next.Rev); err != nil {
		return err
	}
	if err := rpc.ReconnectWalletGrpc(); err != nil {
		return fmt.Errorf("reconnect after sync mode change: %w", err)
	}
	if err := rpc.WaitForWalletDaemon(ctx); err != nil {
		return fmt.Errorf("wait for wallet after sync mode change: %w", err)
	}
	// A wallet with a public passphrase stays closed; the wallet page asks for it.
	if err := OpenWallet(ctx, ""); err != nil {
		wlltLog.Warnf("Sync mode: reopen wallet: %v", err)
	}
	reconnectStackServices(ctx, name)
	return nil
}

// waitForWalletChainRev waits until the dcrwallet supervisor has relaunched for
// the given chain rev.
func waitForWalletChainRev(ctx context.Context, rev int) error {
	want := strconv.Itoa(rev)
	for {
		if st, err := readWalletState(); err == nil && st.ChainRev == want && st.PID > 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("timed out waiting for the wallet daemon to restart for the sync mode change")
		case <-time.After(time.Second):
		}
	}
}

// MarkHandoverIfNodeBehind keeps a new wallet on SPV while a full node is still
// downloading the chain, so it is usable before dcrd has caught up.
func MarkHandoverIfNodeBehind() {
	chainModeMu.Lock()
	defer chainModeMu.Unlock()
	m := ReadChainMode()
	if m.Mode != ChainModeFull || m.Handover || dcrdSynced() {
		return
	}
	m.Handover = true
	if err := writeChainMode(m); err != nil {
		wlltLog.Warnf("Sync mode: mark handover: %v", err)
	}
}

// completeHandover moves the wallet from SPV to dcrd once dcrd has caught up.
// It reports whether it did.
func completeHandover() bool {
	chainModeMu.Lock()
	defer chainModeMu.Unlock()
	m := ReadChainMode()
	if m.Mode != ChainModeFull || !m.Handover || !dcrdSynced() {
		return false
	}
	m.Handover = false
	if err := writeChainMode(m); err != nil {
		wlltLog.Warnf("Sync mode: finish handover: %v", err)
		return false
	}
	wlltLog.Info("Sync mode: the node has caught up; moving the wallet from SPV to the full node")
	restartSyncAttempt()
	return true
}

// WatchChainHandover finishes a pending handover as soon as dcrd is synced.
func WatchChainHandover(ctx context.Context) {
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		completeHandover()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
