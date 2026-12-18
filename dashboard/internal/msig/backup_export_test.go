// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package msig

import (
	"context"
	"strings"
	"testing"
	"time"
)

// A card records the coin type of the active wallet, so a record of another
// wallet is never exported, and that coin type is never even read.
func TestExportOnlyFromTheOwningWallet(t *testing.T) {
	hd := newHDHarness(t, "alice", "bob")
	tempID := hd.createHD(t, 2, "alice", "bob")
	hd.acceptAll(t, tempID, "bob")
	hd.settle(t, tempID, "alice", "bob")

	read := false
	orig := coinTypeSeam
	t.Cleanup(func() { coinTypeSeam = orig })
	coinTypeSeam = func(context.Context) (uint32, error) {
		read = true
		return 7, nil
	}
	hd.current = &hsNode{wallet: "w-elsewhere", uid: strings.Repeat("ee", 16), nick: "elsewhere"}
	card, err := ExportBackupCard(hd.ctx, tempID)
	if err == nil || !strings.Contains(err.Error(), "switch to it first") {
		t.Fatalf("export from another wallet: card %v, err %v", card, err)
	}
	if read {
		t.Error("the refused export read the active wallet's coin type")
	}
}

func TestExportRecordsWhenTheCardWasTaken(t *testing.T) {
	hd := newHDHarness(t, "alice", "bob")
	tempID := hd.createHD(t, 2, "alice", "bob")
	hd.acceptAll(t, tempID, "bob")
	hd.settle(t, tempID, "alice", "bob")
	hd.as("alice")
	if rec := hd.record("alice", tempID); rec.BackupExportedAt != 0 {
		t.Fatalf("a fresh wallet says its card was taken at %d", rec.BackupExportedAt)
	}
	before := time.Now().Unix()
	card, err := ExportBackupCard(hd.ctx, tempID)
	if err != nil {
		t.Fatal(err)
	}
	after := time.Now().Unix()
	if got := hd.record("alice", tempID).BackupExportedAt; got < before || got > after {
		t.Errorf("export time %d, want between %d and %d", got, before, after)
	}
	if card.Record.BackupExportedAt != 0 {
		t.Errorf("the card carries the export time %d", card.Record.BackupExportedAt)
	}
	// A later card is taken from a record that already holds the time.
	again, err := ExportBackupCard(hd.ctx, tempID)
	if err != nil {
		t.Fatal(err)
	}
	if again.Record.BackupExportedAt != 0 {
		t.Errorf("a second card carries the export time %d", again.Record.BackupExportedAt)
	}
}

func TestRestoreLeavesTheExportTimeUnset(t *testing.T) {
	hd, raw := restoreHarness(t)
	card := cardFrom(t, raw)
	card.Record.BackupExportedAt = time.Now().Add(-time.Hour).Unix()
	rec, err := ImportBackupCard(hd.ctx, card, nil)
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if rec.BackupExportedAt != 0 {
		t.Errorf("the restored wallet says its card was taken at %d", rec.BackupExportedAt)
	}
}
