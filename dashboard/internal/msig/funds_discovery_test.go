// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package msig

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/decred/dcrd/chaincfg/v3"
)

// A card from the wallet's creation finds funds that sit past addresses used
// and spent since: each completed rescan marks every address the wallet saw
// paid as used, widens the window a gap past it, and rescans again until a
// full gap is unused.
func TestRestoreFindsFundsPastSpentAddresses(t *testing.T) {
	hd, raw := restoreHarness(t)
	card := cardFrom(t, raw)
	params := chaincfg.SimNetParams()
	addrAt := func(branch, index uint32) string {
		a, err := AddressAt(card.Record.M, card.Record.Xpubs, branch, index, params)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	// Ever paid: ext 0-25 and int 0-12 (all spent), plus the two outputs
	// still unspent at ext 30 and int 15.
	paid := map[string]bool{}
	for i := range uint32(26) {
		paid[addrAt(BranchExternal, i)] = true
	}
	for i := range uint32(13) {
		paid[addrAt(BranchInternal, i)] = true
	}
	ext30, int15 := addrAt(BranchExternal, 30), addrAt(BranchInternal, 15)
	paid[ext30], paid[int15] = true, true
	unspent := map[string]UTXO{
		ext30: {TxID: strings.Repeat("aa", 32), Vout: 0, Atoms: 5e8, Address: ext30, Confirmations: 100},
		int15: {TxID: strings.Repeat("bb", 32), Vout: 1, Atoms: 7e8, Address: int15, Confirmations: 100},
	}

	origList, origReceived, origCovered, origBusy := listUTXOsMultiSeam, addressesReceivedSeam, rescanCoveredSeam, rescanBusySeam
	t.Cleanup(func() {
		listUTXOsMultiSeam, addressesReceivedSeam, rescanCoveredSeam, rescanBusySeam = origList, origReceived, origCovered, origBusy
	})
	listUTXOsMultiSeam = func(ctx context.Context, addrs []string) ([]UTXO, error) {
		var out []UTXO
		for _, a := range addrs {
			if u, ok := unspent[a]; ok {
				out = append(out, u)
			}
		}
		return out, nil
	}
	addressesReceivedSeam = func(ctx context.Context, addrs []string) (map[string]bool, error) {
		out := map[string]bool{}
		for _, a := range addrs {
			if paid[a] {
				out[a] = true
			}
		}
		return out, nil
	}
	// Every rescan asked for runs to its end at once.
	rescans := 0
	rescanSeam = func(int64) { rescans++ }
	rescanCoveredSeam = func(int64, time.Time) bool { return true }
	rescanBusySeam = func() bool { return false }

	rec, err := ImportBackupCard(hd.ctx, card, nil)
	if err != nil {
		t.Fatal(err)
	}
	store := hd.store("twin")
	for range 10 {
		settleRescans(hd.ctx, store, time.Now())
		if r, _ := store.Wallet(rec.TempID); r.PendingRescan == nil {
			break
		}
	}
	after, _ := store.Wallet(rec.TempID)
	if after.PendingRescan != nil {
		t.Fatalf("discovery never settled: %+v", after.PendingRescan)
	}
	if after.Ext.LastUsed != 31 || after.Int.LastUsed != 16 {
		t.Fatalf("last used ext %d int %d, want 31 and 16", after.Ext.LastUsed, after.Int.LastUsed)
	}
	if after.Ext.ImportedThrough < 31+GapExt || after.Int.ImportedThrough < 16+GapInt {
		t.Fatalf("windows end at ext %d int %d, short of a gap past the last used", after.Ext.ImportedThrough, after.Int.ImportedThrough)
	}
	if rescans < 3 {
		t.Fatalf("%d rescans; finding funds two windows out takes the restore's and two more", rescans)
	}
	utxos, err := WindowUTXOs(hd.ctx, rec.TempID)
	if err != nil {
		t.Fatal(err)
	}
	if len(utxos) != 2 {
		t.Fatalf("%d of the 2 unspent outputs are visible", len(utxos))
	}
}

// A cosigner's wallet history starts when it verified the roster, before any
// address could exist, and its activation leaves a rescan from there owed.
func TestCosignerHeightComesFromTheRoster(t *testing.T) {
	hd := newHDHarness(t, "alice", "bob")
	tip := int64(1000)
	tipHeightSeam = func(context.Context) (int64, error) { tip++; return tip, nil }
	var rescans []int64
	origRescan := rescanSeam
	t.Cleanup(func() { rescanSeam = origRescan })
	rescanSeam = func(h int64) { rescans = append(rescans, h) }

	tempID := hd.createHD(t, 2, "alice", "bob")
	hd.acceptAll(t, tempID, "bob")
	hd.as("alice")
	if err := ActivateRound(hd.ctx, tempID, []byte("wallet-pass")); err != nil {
		t.Fatal(err)
	}
	hd.pumpTo("bob")
	hd.as("bob")
	if err := ConfirmRoster(hd.ctx, tempID, []byte("wallet-pass")); err != nil {
		t.Fatal(err)
	}
	hd.pumpTo("alice")
	hd.as("alice")
	if _, _, err := AllocateReceiveAddress(hd.ctx, tempID); err != nil {
		t.Fatal(err)
	}
	fundedAt := tip + 3
	tip += 10
	hd.pump()

	b := hd.record("bob", tempID)
	if b.Status != StatusActive {
		t.Fatalf("bob is %s, want active", b.Status)
	}
	if b.CreatedHeight > fundedAt {
		t.Fatalf("bob's history starts at %d, after the funding at %d", b.CreatedHeight, fundedAt)
	}
	if b.PendingRescan == nil || b.PendingRescan.From != b.CreatedHeight-1 {
		t.Fatalf("bob owes no rescan from %d: %+v", b.CreatedHeight-1, b.PendingRescan)
	}
	asked := false
	for _, h := range rescans {
		if h == b.CreatedHeight-1 {
			asked = true
		}
	}
	if !asked {
		t.Fatalf("no rescan from %d was asked for: %v", b.CreatedHeight-1, rescans)
	}
}

// An owed rescan outlives a restart, is asked for again when no rescan runs,
// waits while one does, clears once a covering pass ran, and belongs to the
// active wallet only.
func TestOwedRescanIsKeptUntilDone(t *testing.T) {
	hd, raw := restoreHarness(t)
	origCovered, origBusy, origReceived := rescanCoveredSeam, rescanBusySeam, addressesReceivedSeam
	t.Cleanup(func() {
		rescanCoveredSeam, rescanBusySeam, addressesReceivedSeam = origCovered, origBusy, origReceived
	})
	rescans := 0
	rescanSeam = func(int64) { rescans++ }
	covered, busy := false, false
	rescanCoveredSeam = func(int64, time.Time) bool { return covered }
	rescanBusySeam = func() bool { return busy }
	addressesReceivedSeam = func(context.Context, []string) (map[string]bool, error) { return nil, nil }

	rec, err := ImportBackupCard(hd.ctx, cardFrom(t, raw), nil)
	if err != nil {
		t.Fatal(err)
	}
	store := hd.store("twin")
	reopened, err := openStore(store.path, store.walletName)
	if err != nil {
		t.Fatal(err)
	}
	if r, _ := reopened.Wallet(rec.TempID); r.PendingRescan == nil || r.PendingRescan.From != rec.CreatedHeight-1 {
		t.Fatalf("the owed rescan did not survive reopening: %+v", r.PendingRescan)
	}
	requestRescan(store, rec.TempID, rec.CreatedHeight+100)
	if r, _ := store.Wallet(rec.TempID); r.PendingRescan.From != rec.CreatedHeight-1 {
		t.Fatalf("a later request raised the owed height to %d", r.PendingRescan.From)
	}

	start := rescans
	settleRescans(hd.ctx, store, time.Now())
	if rescans != start {
		t.Fatal("asked again before its pass had time to run")
	}
	later := time.Now().Add(2 * rescanRetryAfter)
	busy = true
	settleRescans(hd.ctx, store, later)
	if rescans != start {
		t.Fatal("asked again while a rescan runs")
	}
	busy = false
	settleRescans(hd.ctx, store, later)
	if rescans != start+1 {
		t.Fatal("not asked again once no rescan runs")
	}

	hd.as("alice")
	covered = true
	settleRescans(hd.ctx, store, later)
	if r, _ := store.Wallet(rec.TempID); r.PendingRescan == nil {
		t.Fatal("an inactive wallet's rescan was settled")
	}
	hd.as("twin")
	settleRescans(hd.ctx, store, later)
	if r, _ := store.Wallet(rec.TempID); r.PendingRescan != nil {
		t.Fatalf("a covered rescan stayed owed: %+v", r.PendingRescan)
	}
}
