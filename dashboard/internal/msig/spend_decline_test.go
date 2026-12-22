// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package msig

import (
	"testing"
)

func TestDuplicateDeclineCannotPrematurelyAbortActiveHop(t *testing.T) {
	sh, tempID := newSpendHarness(t, 2, "alice", "bob", "carol")
	rec := sh.record("alice", tempID)
	sh.fund(rec.Address, 500_000_000, 0)

	carolUID := sh.nodeByNick("carol").uid
	bobUID := sh.nodeByNick("bob").uid

	sh.as("alice")
	prop, err := ProposeSpend(sh.ctx, tempID,
		[]Recipient{{Address: payeeAddress(t), Atoms: 100_000_000}},
		false, []string{carolUID, bobUID}, "", 0, []byte("pass"))
	if err != nil {
		t.Fatalf("ProposeSpend: %v", err)
	}
	sh.pump()

	// Carol declines once: hop moves to Bob (HopSent).
	sh.as("carol")
	if err := RejectIncomingProposal(sh.ctx, tempID, prop.TxID, "decline-1"); err != nil {
		t.Fatalf("carol decline: %v", err)
	}
	sh.pump()

	// Carol sends a duplicate TypeSigDecline directly (as with a fresh MID).
	sh.as("alice")
	aliceRec := sh.record("alice", tempID)
	inboundSigDecline(sh.store("alice"), aliceRec, &Message{
		Type: TypeSigDecline, WalletID: aliceRec.Address, TxID: prop.TxID, Reason: "decline-2",
	}, carolUID, "carol")
	sh.pump()

	gotAlice := sh.proposal(t, "alice", tempID, prop.TxID)
	if gotAlice.Status != ProposalCollecting {
		t.Fatalf("duplicate decline moved alice proposal to %s (%q), want %s",
			gotAlice.Status, gotAlice.Reason, ProposalCollecting)
	}
	gotBob := sh.proposal(t, "bob", tempID, prop.TxID)
	if gotBob.Status != ProposalIncoming {
		t.Fatalf("duplicate decline aborted bob incoming proposal to %s, want %s",
			gotBob.Status, ProposalIncoming)
	}

	// Bob must still be able to sign and complete the broadcast.
	sh.as("bob")
	if err := SignIncomingProposal(sh.ctx, tempID, prop.TxID, []byte("pass")); err != nil {
		t.Fatalf("bob sign: %v", err)
	}
	sh.pump()
	if len(sh.broadcasts) != 1 {
		t.Fatalf("broadcasts = %d, want 1", len(sh.broadcasts))
	}
}

func TestLateSigDoesNotPrematurelyFailWhileAnotherHopIsSent(t *testing.T) {
	sh, tempID := newSpendHarness(t, 3, "alice", "bob", "carol", "dave")
	rec := sh.record("alice", tempID)
	sh.fund(rec.Address, 500_000_000, 0)

	bobUID := sh.nodeByNick("bob").uid
	carolUID := sh.nodeByNick("carol").uid

	sh.as("alice")
	prop, err := ProposeSpend(sh.ctx, tempID,
		[]Recipient{{Address: payeeAddress(t), Atoms: 100_000_000}},
		false, []string{bobUID, carolUID}, "", 0, []byte("pass"))
	if err != nil {
		t.Fatalf("ProposeSpend: %v", err)
	}
	sh.pump()

	// Expire Bob's hop so Alice advances to Carol (HopSent).
	if err := sh.store("alice").UpdateProposal(tempID, prop.TxID, false, func(_ *WalletRecord, p *Proposal) error {
		p.Queue[0].Deadline = 1
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	sh.as("alice")
	timeoutHops(sh.store("alice"))
	sh.pump()

	// Bob now signs late (SigCount rises from 1 to 2, still < M=3, while Carol is HopSent).
	sh.as("bob")
	if err := SignIncomingProposal(sh.ctx, tempID, prop.TxID, []byte("pass")); err != nil {
		t.Fatalf("bob late sign: %v", err)
	}
	sh.pump()

	gotAlice := sh.proposal(t, "alice", tempID, prop.TxID)
	if gotAlice.Status != ProposalCollecting {
		t.Fatalf("late sig while carol is HopSent moved alice proposal to %s (%q), want %s",
			gotAlice.Status, gotAlice.Reason, ProposalCollecting)
	}
	gotCarol := sh.proposal(t, "carol", tempID, prop.TxID)
	if gotCarol.Status != ProposalIncoming {
		t.Fatalf("late sig aborted carol incoming proposal to %s, want %s",
			gotCarol.Status, ProposalIncoming)
	}
}
