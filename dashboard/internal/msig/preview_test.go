// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package msig

import (
	"bytes"
	"context"
	"os"
	"reflect"
	"strings"
	"testing"

	"dcrpulse/internal/services"
)

// A preview builds exactly the payment a proposal then signs: same inputs,
// same outputs and change address, same fee.
func TestPreviewMatchesTheProposedPayment(t *testing.T) {
	sh, tempID := newSpendHarness(t, 2, "alice", "bob")
	sh.fundIndex(t, "alice", tempID, 0, 300_000_000, 0)
	sh.fundIndex(t, "alice", tempID, 1, 200_000_000, 1)
	payee := payeeAddress(t)
	sh.as("alice")

	preview, err := PreviewSpend(sh.ctx, tempID, []Recipient{{Address: payee, Atoms: 350_000_000}}, false)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	prop, err := ProposeSpend(sh.ctx, tempID, []Recipient{{Address: payee, Atoms: 350_000_000}}, false,
		[]string{sh.nodeByNick("bob").uid}, "", 0, []byte("pass"))
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	if preview.FeeAtoms != prop.FeeAtoms {
		t.Errorf("preview fee %d, proposal fee %d", preview.FeeAtoms, prop.FeeAtoms)
	}
	if !reflect.DeepEqual(preview.Inputs, prop.Inputs) {
		t.Errorf("preview inputs %+v, proposal inputs %+v", preview.Inputs, prop.Inputs)
	}
	if !reflect.DeepEqual(preview.Outputs, prop.Outputs) {
		t.Errorf("preview outputs %+v, proposal outputs %+v", preview.Outputs, prop.Outputs)
	}
	var change bool
	for _, o := range preview.Outputs {
		change = change || o.IsChange
	}
	if !change {
		t.Error("the preview names no change output")
	}
	if want := 350_000_000 + preview.FeeAtoms; preview.TotalAtoms != want {
		t.Errorf("total %d, want the payment plus its fee %d", preview.TotalAtoms, want)
	}
}

// A preview signs, stores, imports and reserves nothing.
func TestPreviewLeavesTheWalletAsItWas(t *testing.T) {
	sh, tempID := newSpendHarness(t, 2, "alice", "bob")
	sh.fundIndex(t, "alice", tempID, 0, 300_000_000, 0)
	sh.as("alice")
	store := sh.store("alice")
	// Usage seen past the imported window: a payment would import the new
	// rungs before its change address, a preview must not.
	if err := store.UpdateWallet(tempID, func(r *WalletRecord) error {
		cursorFor(r, BranchInternal).LastUsed += 3
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(store.path)
	if err != nil {
		t.Fatal(err)
	}
	imports := len(sh.current.imports)
	signed := false
	orig := signSeam
	t.Cleanup(func() { signSeam = orig })
	signSeam = func(context.Context, string, []services.MsigPrevInput, uint32, []byte) (string, error) {
		signed = true
		return "", nil
	}

	for _, sendAll := range []bool{false, true} {
		if _, err := PreviewSpend(sh.ctx, tempID, []Recipient{{Address: payeeAddress(t), Atoms: 100_000_000}}, sendAll); err != nil {
			t.Fatalf("preview (send all %v): %v", sendAll, err)
		}
	}
	after, err := os.ReadFile(store.path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Error("the preview changed the registry")
	}
	rec := sh.record("alice", tempID)
	if len(rec.Proposals) != 0 || len(lockedInputs(rec, "")) != 0 {
		t.Errorf("the preview left %d proposals and %d locked inputs", len(rec.Proposals), len(lockedInputs(rec, "")))
	}
	if len(sh.current.imports) != imports {
		t.Errorf("the preview imported %d scripts", len(sh.current.imports)-imports)
	}
	if signed {
		t.Error("the preview signed")
	}
}

func TestPreviewSendAll(t *testing.T) {
	sh, tempID := newSpendHarness(t, 2, "alice", "bob")
	sh.fundIndex(t, "alice", tempID, 0, 300_000_000, 0)
	sh.fundIndex(t, "alice", tempID, 1, 200_000_000, 1)
	sh.as("alice")
	preview, err := PreviewSpend(sh.ctx, tempID, []Recipient{{Address: payeeAddress(t)}}, true)
	if err != nil {
		t.Fatalf("preview send all: %v", err)
	}
	if len(preview.Inputs) != 2 || len(preview.Outputs) != 1 || preview.Outputs[0].IsChange {
		t.Fatalf("send all preview spends %d inputs into %+v", len(preview.Inputs), preview.Outputs)
	}
	if preview.FeeAtoms <= 0 || preview.Outputs[0].Atoms+preview.FeeAtoms != 500_000_000 {
		t.Errorf("sweep %d plus fee %d does not use the whole balance", preview.Outputs[0].Atoms, preview.FeeAtoms)
	}
	if preview.TotalAtoms != 500_000_000 {
		t.Errorf("total %d, want the whole balance", preview.TotalAtoms)
	}
}

func TestPreviewWithNothingToSpend(t *testing.T) {
	sh, tempID := newSpendHarness(t, 2, "alice", "bob")
	sh.as("alice")
	pay := []Recipient{{Address: payeeAddress(t), Atoms: 100_000_000}}
	if _, err := PreviewSpend(sh.ctx, tempID, pay, false); err == nil || !strings.Contains(err.Error(), "no spendable funds") {
		t.Fatalf("preview of an empty wallet: %v", err)
	}
	// Funds already claimed by a live payment are not spendable either.
	sh.fundIndex(t, "alice", tempID, 0, 300_000_000, 0)
	if _, err := ProposeSpend(sh.ctx, tempID, pay, false, []string{sh.nodeByNick("bob").uid}, "", 0, []byte("pass")); err != nil {
		t.Fatalf("propose: %v", err)
	}
	if _, err := PreviewSpend(sh.ctx, tempID, pay, false); err == nil || !strings.Contains(err.Error(), "no spendable funds") {
		t.Fatalf("preview with every output claimed: %v", err)
	}
}

// The badge counts requests waiting in the active wallet only.
func TestIncomingApprovalsCountsTheActiveWallet(t *testing.T) {
	sh, tempID := newSpendHarness(t, 2, "alice", "bob")
	sh.fundIndex(t, "alice", tempID, 0, 300_000_000, 0)
	sh.as("alice")
	if _, err := ProposeSpend(sh.ctx, tempID, []Recipient{{Address: payeeAddress(t), Atoms: 100_000_000}}, false,
		[]string{sh.nodeByNick("bob").uid}, "", 0, []byte("pass")); err != nil {
		t.Fatalf("propose: %v", err)
	}
	sh.pump()
	sh.as("bob")
	if n, err := IncomingApprovals(sh.ctx); err != nil || n != 1 {
		t.Fatalf("bob has %d approvals waiting (%v), want 1", n, err)
	}
	sh.as("alice")
	if n, err := IncomingApprovals(sh.ctx); err != nil || n != 0 {
		t.Fatalf("the proposer has %d approvals waiting (%v), want 0", n, err)
	}
}
