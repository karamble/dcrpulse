// Copyright (c) 2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package msig

import (
	"context"
	"testing"

	"dcrpulse/internal/services"
)

func TestManualMisattributionDoesNotBurnMIDOrFailActivatingWallet(t *testing.T) {
	hd := newHDHarness(t, "alice", "bob", "carol")
	rec := createManual(t, hd, "alice", 2, "bobby", "carly")
	tempID := rec.TempID

	invite := exportAll(t, hd, "alice", tempID, TypeInvite)[0]
	for _, nick := range []string{"bob", "carol"} {
		importAs(t, hd, nick, invite.Body, "", "", "alice-label")
		hd.as(nick)
		if err := AcceptInviteHD(hd.ctx, tempID, []byte("wallet-pass")); err != nil {
			t.Fatalf("%s accept: %v", nick, err)
		}
	}

	initRec := hd.record("alice", tempID)
	var bobbyUID, carlyUID string
	for _, p := range initRec.Peers {
		switch p.Nick {
		case "bobby":
			bobbyUID = p.UID
		case "carly":
			carlyUID = p.UID
		}
	}

	bobAccept := exportAll(t, hd, "bob", tempID, TypeAccept)[0]
	if res := importAs(t, hd, "alice", bobAccept.Body, tempID, bobbyUID, ""); res.Outcome != "processed" {
		t.Fatalf("bob accept import: %s, want processed", res.Outcome)
	}

	// 1. Pasting Carol's accept while Bobby is selected must report "ignored"
	// and must not burn Carol's MID so re-importing under Carly succeeds.
	carolAccept := exportAll(t, hd, "carol", tempID, TypeAccept)[0]
	if res := importAs(t, hd, "alice", carolAccept.Body, tempID, bobbyUID, ""); res.Outcome != "ignored" {
		t.Fatalf("misattributed carol accept outcome = %q, want \"ignored\"", res.Outcome)
	}
	if res := importAs(t, hd, "alice", carolAccept.Body, tempID, carlyUID, ""); res.Outcome != "processed" {
		t.Fatalf("carol accept re-import under carly outcome = %q, want \"processed\"", res.Outcome)
	}

	// Advance round to StatusActivating and confirm roster on Carol.
	hd.as("alice")
	if err := ActivateRound(hd.ctx, tempID, []byte("wallet-pass")); err != nil {
		t.Fatalf("alice activate: %v", err)
	}
	roster := exportAll(t, hd, "alice", tempID, TypeRoster)[0]
	for _, nick := range []string{"bob", "carol"} {
		co := hd.record(nick, tempID)
		if res := importAs(t, hd, nick, roster.Body, tempID, co.InitiatorUID, ""); res.Outcome != "processed" {
			t.Fatalf("%s roster import: %s", nick, res.Outcome)
		}
		hd.as(nick)
		if err := ConfirmRoster(hd.ctx, tempID, []byte("wallet-pass")); err != nil {
			t.Fatalf("%s confirm: %v", nick, err)
		}
	}

	// 2. Pasting Carol's valid TypeReady while Bobby is selected must NOT destroy
	// Alice's StatusActivating wallet and must leave Carol's TypeReady importable under Carly.
	carolReady := exportAll(t, hd, "carol", tempID, TypeReady)[0]
	hd.as("alice")
	_, _ = ImportFrame(hd.ctx, carolReady.Body, tempID, bobbyUID, "")
	if got := hd.record("alice", tempID); got.Status != StatusActivating {
		t.Fatalf("misattributed TypeReady moved wallet to %s (%s), want %s", got.Status, got.FailReason, StatusActivating)
	}
	if res := importAs(t, hd, "alice", carolReady.Body, tempID, carlyUID, ""); res.Outcome != "processed" {
		t.Fatalf("carol ready re-import under carly outcome = %q, want \"processed\"", res.Outcome)
	}
	bobReady := exportAll(t, hd, "bob", tempID, TypeReady)[0]
	if res := importAs(t, hd, "alice", bobReady.Body, tempID, bobbyUID, ""); res.Outcome != "processed" {
		t.Fatalf("bob ready import outcome = %q, want \"processed\"", res.Outcome)
	}
	if got := hd.record("alice", tempID); got.Status != StatusActive {
		t.Fatalf("wallet status after both ready imports = %s, want %s", got.Status, StatusActive)
	}
}

// TestManualPassedOnEndedNoticeIsIgnored pins that the ended notice a signer
// passes on is ignored by a node holding the request, and stays importable.
func TestManualPassedOnEndedNoticeIsIgnored(t *testing.T) {
	hd := newHDHarness(t, "alice", "bob")
	sh := &spendHarness{hdHarness: hd, utxos: make(map[string][]UTXO), txConfs: make(map[string]int64)}
	origList, origSign := listUTXOsMultiSeam, signSeam
	t.Cleanup(func() { listUTXOsMultiSeam, signSeam = origList, origSign })
	listUTXOsMultiSeam = func(ctx context.Context, addresses []string) ([]UTXO, error) {
		var out []UTXO
		for _, a := range addresses {
			out = append(out, sh.utxos[a]...)
		}
		return out, nil
	}
	signSeam = func(ctx context.Context, rawTxHex string, prevs []services.MsigPrevInput, account uint32, pass []byte) (string, error) {
		return sh.signAs(t, sh.current, rawTxHex)
	}

	tempID := manualHandshake(t, hd, "alice", "bob")
	rec := hd.record("alice", tempID)
	bobUID := rec.Peers[0].UID
	sh.fund(rec.Address, 500_000_000, 0)

	hd.as("alice")
	prop, err := ProposeSpend(hd.ctx, tempID,
		[]Recipient{{Address: rec.Address, Atoms: 100_000_000}},
		false, []string{bobUID}, "ended", 0, []byte("pass"))
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	coRec := hd.record("bob", tempID)
	signReq := exportOne(t, hd, "alice", tempID, TypeSignReq)
	if res := importAs(t, hd, "bob", signReq.Body, tempID, coRec.InitiatorUID, ""); res.Outcome != "processed" {
		t.Fatalf("sign_req import outcome: %s", res.Outcome)
	}
	hd.as("bob")
	if err := SignIncomingProposal(hd.ctx, tempID, prop.TxID, []byte("pass")); err != nil {
		t.Fatalf("bob sign: %v", err)
	}
	hd.as("alice")
	if err := AbortProposal(hd.ctx, tempID, prop.TxID); err != nil {
		t.Fatalf("alice withdraw: %v", err)
	}
	withdrawal := exportOne(t, hd, "alice", tempID, TypeAbort)
	if res := importAs(t, hd, "bob", withdrawal.Body, tempID, coRec.InitiatorUID, ""); res.Outcome != "processed" {
		t.Fatalf("withdrawal import outcome: %s", res.Outcome)
	}

	// Bob signed, so he passes the news on to every member, alice included.
	passedOn := exportOne(t, hd, "bob", tempID, TypeAbort)
	for i := 0; i < 2; i++ {
		if res := importAs(t, hd, "alice", passedOn.Body, tempID, bobUID, ""); res.Outcome != "ignored" {
			t.Fatalf("passed-on notice import %d outcome = %q, want \"ignored\"", i, res.Outcome)
		}
	}
	if got := sh.proposal(t, "alice", tempID, prop.TxID); got.Status != ProposalAborted || got.Reason != "cancelled locally" {
		t.Fatalf("alice's request changed to %s (%s)", got.Status, got.Reason)
	}
}
