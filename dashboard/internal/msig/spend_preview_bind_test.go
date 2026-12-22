// Copyright (c) 2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package msig

import (
	"context"
	"strings"
	"testing"

	"dcrpulse/internal/services"
)

func TestProposeSpendCheckedRejectsSweepShiftAfterLockedUTXOAbort(t *testing.T) {
	sh, tempID := newSpendHarness(t, 2, "alice", "bob")
	rec := sh.record("alice", tempID)
	bobUID := sh.nodeByNick("bob").uid
	aliceUID := sh.nodeByNick("alice").uid

	// Fund two UTXOs: 1 DCR on index 0 and 100 DCR on index 1.
	sh.fundIndex(t, "alice", tempID, 0, 100_000_000, 0)
	addr1 := sh.fundIndex(t, "alice", tempID, 1, 10_000_000_000, 1)

	// Bob proposes a 90 DCR spend, which selects and locks the 100 DCR UTXO on Alice.
	sh.as("bob")
	bobProp, err := ProposeSpend(sh.ctx, tempID,
		[]Recipient{{Address: addr1, Atoms: 9_000_000_000}},
		false,
		[]string{aliceUID},
		"",
		DefaultHopTTL,
		[]byte("pass"),
	)
	if err != nil {
		t.Fatalf("bob ProposeSpend: %v", err)
	}
	sh.pump()

	// Alice previews "Send all" while only the 1 DCR UTXO is unlocked.
	sh.as("alice")
	preview, err := PreviewSpend(sh.ctx, tempID, []Recipient{{Address: rec.Address, Atoms: 0}}, true)
	if err != nil {
		t.Fatalf("alice PreviewSpend: %v", err)
	}
	if preview.TotalAtoms != 100_000_000 {
		t.Fatalf("alice preview TotalAtoms = %d, want 100000000", preview.TotalAtoms)
	}

	// Before Alice submits her passphrase, Bob aborts his proposal, unlocking the 100 DCR UTXO.
	sh.as("bob")
	if err := AbortProposal(sh.ctx, tempID, bobProp.TxID); err != nil {
		t.Fatalf("bob AbortProposal: %v", err)
	}
	sh.pump()

	// Track whether signSeam is invoked when ProposeSpendChecked runs with the 1 DCR preview bounds.
	origSign := signSeam
	signCalled := false
	signSeam = func(ctx context.Context, rawTxHex string, prevs []services.MsigPrevInput, account uint32, pass []byte) (string, error) {
		signCalled = true
		return origSign(ctx, rawTxHex, prevs, account, pass)
	}
	defer func() { signSeam = origSign }()

	sh.as("alice")
	_, err = ProposeSpendChecked(
		sh.ctx,
		tempID,
		[]Recipient{{Address: rec.Address, Atoms: 0}},
		true,
		[]string{bobUID},
		"",
		DefaultHopTTL,
		preview.TotalAtoms,
		preview.FeeAtoms,
		[]byte("pass"),
	)
	if err == nil || !strings.Contains(err.Error(), "changed since preview") {
		t.Fatalf("ProposeSpendChecked should reject unlocked UTXO sweep expansion, got err = %v", err)
	}
	if signCalled {
		t.Fatalf("signSeam was called despite preview total mismatch")
	}

	// When Alice refreshes her preview and signs with the updated totals, ProposeSpendChecked succeeds.
	refreshed, err := PreviewSpend(sh.ctx, tempID, []Recipient{{Address: rec.Address, Atoms: 0}}, true)
	if err != nil {
		t.Fatalf("refreshed PreviewSpend: %v", err)
	}
	if refreshed.TotalAtoms != 10_100_000_000 {
		t.Fatalf("refreshed TotalAtoms = %d, want 10100000000", refreshed.TotalAtoms)
	}
	prop, err := ProposeSpendChecked(
		sh.ctx,
		tempID,
		[]Recipient{{Address: rec.Address, Atoms: 0}},
		true,
		[]string{bobUID},
		"",
		DefaultHopTTL,
		refreshed.TotalAtoms,
		refreshed.FeeAtoms,
		[]byte("pass"),
	)
	if err != nil {
		t.Fatalf("ProposeSpendChecked with refreshed preview failed: %v", err)
	}
	if got := prop.FeeAtoms + payoutAtoms(prop.Outputs); got != 10_100_000_000 {
		t.Fatalf("signed proposal total = %d, want 10100000000", got)
	}
}
