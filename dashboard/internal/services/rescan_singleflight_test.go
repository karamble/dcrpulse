// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"testing"
	"time"
)

// The rescan slot admits one runner; concurrent requests coalesce into a
// single follow-up pass from the lowest begin height seen while busy.
func TestRescanSingleFlight(t *testing.T) {
	rescanRunMu.Lock()
	busy, from, queued, next := rescanBusy, rescanFrom, rescanQueued, rescanNext
	rescanBusy, rescanFrom, rescanQueued, rescanNext = false, 0, false, 0
	rescanRunMu.Unlock()
	t.Cleanup(func() {
		rescanRunMu.Lock()
		rescanBusy, rescanFrom, rescanQueued, rescanNext = busy, from, queued, next
		rescanRunMu.Unlock()
	})

	if !BeginRescan(1000) {
		t.Fatal("BeginRescan(1000) on an idle slot should run")
	}
	if BeginRescan(1000) {
		t.Fatal("duplicate BeginRescan(1000) should coalesce")
	}
	if BeginRescan(2000) {
		t.Fatal("BeginRescan(2000) should queue a follow-up, not run")
	}
	if BeginRescan(500) {
		t.Fatal("BeginRescan(500) should queue, not run")
	}
	if BeginRescan(400) {
		t.Fatal("BeginRescan(400) should lower the queued height, not run")
	}
	if BeginRescan(600) {
		t.Fatal("BeginRescan(600) should not displace the queued 400")
	}
	if got, again := EndRescan(); !again || got != 400 {
		t.Fatalf("EndRescan = (%d, %v), want (400, true)", got, again)
	}
	if got, again := EndRescan(); again || got != 0 {
		t.Fatalf("EndRescan = (%d, %v), want (0, false)", got, again)
	}
	if !BeginRescan(1000) {
		t.Fatal("BeginRescan(1000) should run after the slot is released")
	}
}

// A request made while a rescan runs gets its own pass even when it starts
// higher: the running pass may already be past where it is needed.
func TestRescanRequestDuringARunGetsAFollowUp(t *testing.T) {
	rescanRunMu.Lock()
	busy, from, queued, next := rescanBusy, rescanFrom, rescanQueued, rescanNext
	rescanBusy, rescanFrom, rescanQueued, rescanNext = false, 0, false, 0
	rescanRunMu.Unlock()
	t.Cleanup(func() {
		rescanRunMu.Lock()
		rescanBusy, rescanFrom, rescanQueued, rescanNext = busy, from, queued, next
		rescanRunMu.Unlock()
	})

	if !BeginRescan(700000) {
		t.Fatal("the first rescan should run")
	}
	if !RescanBusy() {
		t.Fatal("a running rescan does not read as busy")
	}
	if BeginRescan(750000) {
		t.Fatal("a second rescan ran beside the first")
	}
	if got, again := EndRescan(); !again || got != 750000 {
		t.Fatalf("EndRescan = (%d, %v), want a follow-up from 750000", got, again)
	}
	if _, again := EndRescan(); again {
		t.Fatal("a second follow-up appeared")
	}
	if RescanBusy() {
		t.Fatal("the slot stayed busy")
	}
}

// A request counts as covered only by a pass that started after it, from its
// height or lower, and ran to its end.
func TestRescanCoveredSince(t *testing.T) {
	rescanRunMu.Lock()
	saved := rescanDone
	rescanDone = nil
	rescanRunMu.Unlock()
	t.Cleanup(func() {
		rescanRunMu.Lock()
		rescanDone = saved
		rescanRunMu.Unlock()
	})

	asked := time.Now()
	RecordRescanCompleted(100, asked.Add(-time.Second))
	if RescanCoveredSince(100, asked) {
		t.Fatal("a pass that started before the request covered it")
	}
	RecordRescanCompleted(200, asked.Add(time.Second))
	if RescanCoveredSince(100, asked) {
		t.Fatal("a pass from a higher height covered the request")
	}
	RecordRescanCompleted(50, asked.Add(2*time.Second))
	if !RescanCoveredSince(100, asked) {
		t.Fatal("a later pass from a lower height did not cover the request")
	}
	for range rescanDoneKept + 5 {
		RecordRescanCompleted(999, asked.Add(3*time.Second))
	}
	rescanRunMu.Lock()
	kept := len(rescanDone)
	rescanRunMu.Unlock()
	if kept != rescanDoneKept {
		t.Fatalf("%d completed passes kept, want %d", kept, rescanDoneKept)
	}
}

func TestRescanCoveredSinceIsWalletScopedAndBlocksSwitch(t *testing.T) {
	rescanRunMu.Lock()
	savedDone := rescanDone
	busy, from, queued, next := rescanBusy, rescanFrom, rescanQueued, rescanNext
	rescanDone = nil
	rescanBusy, rescanFrom, rescanQueued, rescanNext = false, 0, false, 0
	rescanRunMu.Unlock()

	activeWalletMu.Lock()
	prevName, prevGen := activeWallet, activeWalletGeneration
	activeWalletMu.Unlock()

	t.Cleanup(func() {
		activeWalletMu.Lock()
		activeWallet, activeWalletGeneration = prevName, prevGen
		activeWalletMu.Unlock()
		rescanRunMu.Lock()
		rescanDone = savedDone
		rescanBusy, rescanFrom, rescanQueued, rescanNext = busy, from, queued, next
		rescanRunMu.Unlock()
	})

	asked := time.Now()
	setActiveWalletName("wallet-a")
	RecordRescanCompleted(0, asked.Add(time.Second))
	if !RescanCoveredSince(100, asked) {
		t.Fatal("expected rescan completed on wallet-a to cover wallet-a")
	}

	setActiveWalletName("wallet-b")
	if RescanCoveredSince(100, asked) {
		t.Fatal("rescan completed on wallet-a falsely satisfied RescanCoveredSince after switching to wallet-b")
	}

	if !BeginRescan(0) {
		t.Fatal("BeginRescan(0) should succeed on idle slot")
	}
	if err := walletSwitchGuard(); err != ErrSwitchWhileRescanning {
		t.Fatalf("walletSwitchGuard() while rescan busy = %v, want ErrSwitchWhileRescanning", err)
	}
	_, _ = EndRescan()

	done := BeginWalletMaintenance()
	if err := walletSwitchGuard(); err != ErrSwitchWhileRescanning {
		t.Fatalf("walletSwitchGuard() during xpub/rescan maintenance = %v, want ErrSwitchWhileRescanning", err)
	}
	done()
	if err := walletSwitchGuard(); err != nil {
		t.Fatalf("walletSwitchGuard() after maintenance ended = %v, want nil", err)
	}

	// A stale pass completing after a wallet switch must be discarded.
	oldGen := WalletGeneration()
	setActiveWalletName("wallet-c")
	RecordRescanCompletedForGen(oldGen, 0, asked.Add(5*time.Second))
	if RescanCoveredSince(0, asked) {
		t.Fatal("stale-generation rescan completion polluted newly active wallet")
	}
}
