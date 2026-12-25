// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"context"
	"sync"
	"sync/atomic"
)

// switchInProgress parks the RpcSync supervisor while a wallet switch tears the
// dcrwallet process down and brings a different wallet up. dcrwallet permits one
// syncer at a time; without this gate the supervisor would race to grab the slot
// against the relaunching daemon and the post-switch OpenWallet. Mirrors the
// restoreDiscoveryActive gate used during a seed restore.
var (
	switchInProgress atomic.Int32

	syncCancelMu sync.Mutex
	syncCancelFn context.CancelFunc
)

// PauseSync marks a wallet switch as owning the RpcSync slot and cancels any
// in-flight sync stream so the supervisor parks promptly. Reference-counted so
// nested or overlapping pause holders do not release the gate early.
func PauseSync() {
	syncCancelMu.Lock()
	switchInProgress.Add(1)
	if syncCancelFn != nil {
		syncCancelFn()
	}
	syncCancelMu.Unlock()
}

// ResumeSync releases one PauseSync hold so the supervisor reconnects RpcSync
// once the last holder finishes.
func ResumeSync() {
	for {
		cur := switchInProgress.Load()
		if cur <= 0 {
			return
		}
		if switchInProgress.CompareAndSwap(cur, cur-1) {
			return
		}
	}
}

// SyncPaused reports whether a wallet switch currently owns the slot.
func SyncPaused() bool { return switchInProgress.Load() > 0 }

// RegisterSyncCancel stores the cancel for the current RpcSync attempt so a
// switch can interrupt the otherwise-blocking stream. If a pause is already in
// effect when the attempt registers, cancel is invoked immediately so a racing
// PauseSync cannot be missed.
func RegisterSyncCancel(cancel context.CancelFunc) {
	syncCancelMu.Lock()
	syncCancelFn = cancel
	paused := switchInProgress.Load() > 0
	syncCancelMu.Unlock()
	if paused && cancel != nil {
		cancel()
	}
}
