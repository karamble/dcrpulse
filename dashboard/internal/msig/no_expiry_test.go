// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package msig

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/decred/dcrd/wire"
)

// stubTip makes the chain tip a test-controlled height.
func stubTip(t *testing.T, tip *int64) {
	t.Helper()
	orig := tipHeightSeam
	t.Cleanup(func() { tipHeightSeam = orig })
	tipHeightSeam = func(context.Context) (int64, error) { return *tip, nil }
}

// marker reports whether nick keeps txid as a request that ended.
func (sh *spendHarness) marker(nick, tempID, txid string) bool {
	_, p, ok := sh.store(nick).Proposal(tempID, txid)
	return ok && endedMarker(p)
}

// A payment carries no expiry, so its coins, the change included, are
// spendable at once: a second payment may spend the first one's change.
func TestPaymentsCarryNoExpiryAndSpendTheirChange(t *testing.T) {
	sh, tempID := newSpendHarness(t, 2, "alice", "bob")
	rec := sh.record("alice", tempID)
	sh.fund(rec.Address, 500_000_000, 0)
	payee := payeeAddress(t)
	sh.as("alice")
	p1, err := ProposeSpend(sh.ctx, tempID, []Recipient{{Address: payee, Atoms: 100_000_000}}, false,
		[]string{sh.nodeByNick("bob").uid}, "", 0, []byte("pass"))
	if err != nil {
		t.Fatal(err)
	}
	sh.pump()
	sh.as("bob")
	if err := SignIncomingProposal(sh.ctx, tempID, p1.TxID, []byte("pass")); err != nil {
		t.Fatal(err)
	}
	sh.pump()
	if got := sh.proposal(t, "alice", tempID, p1.TxID); got.Status != ProposalBroadcast {
		t.Fatalf("first payment %s (%s)", got.Status, got.BroadcastError)
	}
	for i, o := range p1.Outputs {
		if o.IsChange {
			sh.utxos[o.Address] = append(sh.utxos[o.Address], UTXO{TxID: p1.TxID, Vout: uint32(i), Atoms: o.Atoms, Address: o.Address})
		}
	}
	sh.as("alice")
	p2, err := ProposeSpend(sh.ctx, tempID, []Recipient{{Address: payee, Atoms: 100_000_000}}, false,
		[]string{sh.nodeByNick("bob").uid}, "", 0, []byte("pass"))
	if err != nil {
		t.Fatalf("second payment from the first one's change: %v", err)
	}
	if len(p2.Inputs) != 1 || p2.Inputs[0].TxID != p1.TxID {
		t.Fatalf("the second payment does not spend the change: %+v", p2.Inputs)
	}
	for _, p := range []*Proposal{p1, p2} {
		tx, err := DecodeTxHex(p.RawTx)
		if err != nil {
			t.Fatal(err)
		}
		if tx.Expiry != wire.NoExpiryValue {
			t.Fatalf("payment %s carries expiry %d", p.TxID[:12], tx.Expiry)
		}
		if p.ExpiryHeight != 4242+RequestExpiryBlocks {
			t.Fatalf("request deadline %d", p.ExpiryHeight)
		}
	}
	if got := sh.proposal(t, "bob", tempID, p1.TxID); got.ExpiryHeight != p1.ExpiryHeight {
		t.Fatalf("bob holds deadline %d, alice %d", got.ExpiryHeight, p1.ExpiryHeight)
	}
}

func TestPlainPaymentRefusesAnExpiry(t *testing.T) {
	w := newTestWallet(t, 2, 3)
	utxos := []UTXO{{TxID: strings.Repeat("33", 32), Atoms: 100_000_000}}
	tx, _, _, err := BuildSpend(BuildSpendParams{
		UTXOs: utxos, Recipients: []Recipient{{Address: w.addr, Atoms: 50_000_000}},
		ChangeAddress: w.addr, RedeemScript: w.redeem, ChainParams: w.params,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := checkPlainPayment(tx, 100_000_000, 2, len(w.redeem)); err != nil {
		t.Fatalf("a payment without expiry refused: %v", err)
	}
	tx.Expiry = 5000
	if err := checkPlainPayment(tx, 100_000_000, 2, len(w.redeem)); err == nil || !strings.Contains(err.Error(), "must not carry an expiry") {
		t.Fatalf("a payment with an expiry: %v", err)
	}
}

// The proposer keeps the deadline: a signature arriving after it neither
// sends the payment nor leaves it open, and every member learns it ended.
func TestProposerNeverSendsPastTheDeadline(t *testing.T) {
	sh, tempID := newSpendHarness(t, 2, "alice", "bob", "carol")
	rec := sh.record("alice", tempID)
	sh.fund(rec.Address, 500_000_000, 0)
	tip := int64(4242)
	stubTip(t, &tip)
	sh.as("alice")
	p, err := ProposeSpend(sh.ctx, tempID, []Recipient{{Address: payeeAddress(t), Atoms: 100_000_000}}, false,
		[]string{sh.nodeByNick("bob").uid}, "", 0, []byte("pass"))
	if err != nil {
		t.Fatal(err)
	}
	sh.pumpTo("bob")
	sh.as("bob")
	if err := SignIncomingProposal(sh.ctx, tempID, p.TxID, []byte("pass")); err != nil {
		t.Fatal(err)
	}
	tip = p.ExpiryHeight - 1
	sh.as("alice")
	sh.pumpTo("alice")
	if len(sh.broadcasts) != 0 {
		t.Fatalf("sent past the deadline: %v", sh.broadcasts)
	}
	if got := sh.proposal(t, "alice", tempID, p.TxID); got.Status != ProposalExpired {
		t.Fatalf("alice holds %s", got.Status)
	}
	sh.pumpTo("carol")
	if !sh.marker("carol", tempID, p.TxID) {
		t.Fatal("carol, never asked, was not told the request ended")
	}
}

// 3-of-4: alice and bob sign, alice withdraws. dave, never asked, learns it
// ended, so alice cannot complete the old transaction with his signature.
func TestEndedRequestCannotBeCompletedThroughAnotherMember(t *testing.T) {
	sh, tempID := newSpendHarness(t, 3, "alice", "bob", "carol", "dave")
	rec := sh.record("alice", tempID)
	sh.fund(rec.Address, 500_000_000, 0)
	sh.as("alice")
	p, err := ProposeSpend(sh.ctx, tempID, []Recipient{{Address: payeeAddress(t), Atoms: 100_000_000}}, false,
		[]string{sh.nodeByNick("bob").uid, sh.nodeByNick("carol").uid}, "", 0, []byte("pass"))
	if err != nil {
		t.Fatal(err)
	}
	sh.pumpTo("bob")
	sh.as("bob")
	if err := SignIncomingProposal(sh.ctx, tempID, p.TxID, []byte("pass")); err != nil {
		t.Fatal(err)
	}
	sh.pump()
	signed := sh.proposal(t, "alice", tempID, p.TxID).RawTx
	sh.as("alice")
	if err := AbortProposal(sh.ctx, tempID, p.TxID); err != nil {
		t.Fatal(err)
	}
	sh.pump()
	if !sh.marker("dave", tempID, p.TxID) {
		t.Fatal("dave was not told the request ended")
	}
	sh.queue = nil
	sh.resendSignReq(t, rec.Address, p.TxID, signed, "alice", "dave")
	if got := sh.proposal(t, "dave", tempID, p.TxID); got.Status == ProposalIncoming {
		t.Fatal("dave holds the ended request as a new one")
	}
	if reasons := sentDeclines(t, sh, p.TxID); len(reasons) != 1 || !strings.Contains(reasons[0], "already settled") {
		t.Fatalf("dave's answer: %q", reasons)
	}
}

// With a proposer that stays silent, the member whose signature is on the
// request announces its end at the deadline.
func TestSignerAnnouncesTheDeadlineWhenTheProposerIsSilent(t *testing.T) {
	sh, tempID := newSpendHarness(t, 3, "alice", "bob", "carol", "dave")
	rec := sh.record("alice", tempID)
	sh.fund(rec.Address, 500_000_000, 0)
	tip := int64(4242)
	stubTip(t, &tip)
	sh.as("alice")
	p, err := ProposeSpend(sh.ctx, tempID, []Recipient{{Address: payeeAddress(t), Atoms: 100_000_000}}, false,
		[]string{sh.nodeByNick("bob").uid, sh.nodeByNick("carol").uid}, "", 0, []byte("pass"))
	if err != nil {
		t.Fatal(err)
	}
	sh.pumpTo("bob")
	sh.as("bob")
	if err := SignIncomingProposal(sh.ctx, tempID, p.TxID, []byte("pass")); err != nil {
		t.Fatal(err)
	}
	sh.queue = nil
	tip = p.ExpiryHeight - 1
	sweepProposals(sh.ctx, sh.store("bob"))
	if got := sh.proposal(t, "bob", tempID, p.TxID); got.Status != ProposalExpired {
		t.Fatalf("bob holds %s past the deadline", got.Status)
	}
	sh.pumpTo("dave")
	if !sh.marker("dave", tempID, p.TxID) {
		t.Fatal("bob's notice did not reach dave")
	}
}

// A send the network refuses says why, on the payment and to the caller, and
// the reason goes once it is sent.
func TestRefusedSendIsReported(t *testing.T) {
	sh, tempID := newSpendHarness(t, 2, "alice", "bob")
	rec := sh.record("alice", tempID)
	sh.fund(rec.Address, 500_000_000, 0)
	refuse := true
	base := broadcastSeam
	broadcastSeam = func(ctx context.Context, raw []byte) (string, error) {
		if refuse {
			return "", errors.New("tried to spend coins before required maturity")
		}
		return base(ctx, raw)
	}
	sh.as("alice")
	p, err := ProposeSpend(sh.ctx, tempID, []Recipient{{Address: payeeAddress(t), Atoms: 100_000_000}}, false,
		[]string{sh.nodeByNick("bob").uid}, "", 0, []byte("pass"))
	if err != nil {
		t.Fatal(err)
	}
	sh.pump()
	sh.as("bob")
	if err := SignIncomingProposal(sh.ctx, tempID, p.TxID, []byte("pass")); err != nil {
		t.Fatal(err)
	}
	sh.pump()
	sh.as("alice")
	got := sh.proposal(t, "alice", tempID, p.TxID)
	if got.Status != ProposalReady || !strings.Contains(got.BroadcastError, "before required maturity") {
		t.Fatalf("after the refusal: %s %q", got.Status, got.BroadcastError)
	}
	err = RebroadcastProposal(sh.ctx, tempID, p.TxID)
	if err == nil || !strings.Contains(err.Error(), "the network refused this payment") || !strings.Contains(err.Error(), "maturity") {
		t.Fatalf("send now answered %v", err)
	}
	refuse = false
	if err := RebroadcastProposal(sh.ctx, tempID, p.TxID); err != nil {
		t.Fatalf("send now once accepted: %v", err)
	}
	if got := sh.proposal(t, "alice", tempID, p.TxID); got.Status != ProposalBroadcast || got.BroadcastError != "" {
		t.Fatalf("after sending: %s %q", got.Status, got.BroadcastError)
	}
}

// Records from before requests carried their deadline end by their
// transaction's expiry.
func TestOldRecordsEndByTheirTransactionExpiry(t *testing.T) {
	tx := wire.NewMsgTx()
	tx.Expiry = 4500
	raw, err := tx.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	old := &Proposal{RawTx: hex.EncodeToString(raw)}
	if h, ok := ProposalExpiryHeight(old); !ok || h != 4500 {
		t.Fatalf("old record deadline %d %v", h, ok)
	}
	if !requestExpired(old, 4500) || requestExpired(old, 4499) {
		t.Fatal("old record expires at the wrong height")
	}
	if h, _ := ProposalExpiryHeight(&Proposal{RawTx: old.RawTx, ExpiryHeight: 4300}); h != 4300 {
		t.Fatalf("the stored deadline is not preferred: %d", h)
	}
}

// Markers for requests a wallet never held stay bounded.
func TestEndedMarkersAreBounded(t *testing.T) {
	sh, tempID := newSpendHarness(t, 2, "alice", "bob")
	store := sh.store("bob")
	rec := sh.record("bob", tempID)
	for i := 0; i <= maxEndedMarkers; i++ {
		recordEnded(store, rec, fmt.Sprintf("%064x", i+1), false, sh.nodeByNick("alice").uid, "alice")
	}
	n := 0
	for _, p := range sh.record("bob", tempID).Proposals {
		if endedMarker(p) {
			n++
		}
	}
	if n != maxEndedMarkers {
		t.Fatalf("%d markers kept, want %d", n, maxEndedMarkers)
	}
	if !sh.marker("bob", tempID, fmt.Sprintf("%064x", maxEndedMarkers+1)) {
		t.Fatal("the newest marker was dropped")
	}
}

// A payment already on its way out is left to the chain when its request's
// deadline passes: it is neither retired as expired nor announced as ended.
func TestSentPaymentOutlivesItsDeadline(t *testing.T) {
	sh, tempID := newSpendHarness(t, 2, "alice", "bob", "carol")
	rec := sh.record("alice", tempID)
	sh.fund(rec.Address, 500_000_000, 0)
	tip := int64(4242)
	stubTip(t, &tip)
	sh.as("alice")
	p, err := ProposeSpend(sh.ctx, tempID, []Recipient{{Address: payeeAddress(t), Atoms: 100_000_000}}, false,
		[]string{sh.nodeByNick("bob").uid}, "", 0, []byte("pass"))
	if err != nil {
		t.Fatal(err)
	}
	sh.pump()
	sh.as("bob")
	if err := SignIncomingProposal(sh.ctx, tempID, p.TxID, []byte("pass")); err != nil {
		t.Fatal(err)
	}
	sh.pump()
	if got := sh.proposal(t, "alice", tempID, p.TxID); got.Status != ProposalBroadcast {
		t.Fatalf("not sent: %s", got.Status)
	}
	sh.queue = nil
	tip = p.ExpiryHeight + 10
	sh.as("alice")
	sweepProposals(sh.ctx, sh.store("alice"))
	if got := sh.proposal(t, "alice", tempID, p.TxID); got.Status != ProposalBroadcast {
		t.Fatalf("a sent payment was retired at its deadline: %s", got.Status)
	}
	sh.pumpTo("carol")
	if sh.marker("carol", tempID, p.TxID) {
		t.Fatal("a sent payment was announced as ended")
	}
}

func deliverAbortFrame(t *testing.T, sh *spendHarness, walletID, txid, from, to string) {
	t.Helper()
	payload, err := EncodeMessage(&Message{
		Type: TypeAbort, WalletID: walletID, TxID: txid, Reason: "poison",
	})
	if err != nil {
		t.Fatalf("encode abort: %v", err)
	}
	mid, err := NewID()
	if err != nil {
		t.Fatal(err)
	}
	body, err := Encode(payload, mid, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	sender := sh.nodeByNick(from)
	sh.current = sh.nodeByNick(to)
	handleInbound(sender.uid, sender.nick, body, time.Now())
}

func TestUnsignedAbortCannotVetoRelayOrEvictOtherMemberMarkers(t *testing.T) {
	t.Run("unsigned_cosigner_cannot_poison_backup_hop", func(t *testing.T) {
		sh, tempID := newSpendHarness(t, 2, "alice", "bob", "carol")
		rec := sh.record("alice", tempID)
		sh.fund(rec.Address, 500_000_000, 0)
		sh.as("alice")
		p, err := ProposeSpend(sh.ctx, tempID, []Recipient{{Address: payeeAddress(t), Atoms: 100_000_000}}, false,
			[]string{sh.nodeByNick("bob").uid, sh.nodeByNick("carol").uid}, "", 0, []byte("pass"))
		if err != nil {
			t.Fatal(err)
		}
		sh.pumpTo("bob")

		// Rogue Bob (who has NOT signed p.TxID) sends TypeAbort to backup cosigner Carol
		// before declining to Alice.
		deliverAbortFrame(t, sh, rec.Address, p.TxID, "bob", "carol")

		sh.as("bob")
		if err := RejectIncomingProposal(sh.ctx, tempID, p.TxID, "no"); err != nil {
			t.Fatal(err)
		}
		sh.pump()

		gotCarol := sh.proposal(t, "carol", tempID, p.TxID)
		if gotCarol.Status != ProposalIncoming {
			t.Fatalf("carol status = %s (noticeOnly=%v), want %s after unsigned bob abort",
				gotCarol.Status, gotCarol.NoticeOnly, ProposalIncoming)
		}
		gotAlice := sh.proposal(t, "alice", tempID, p.TxID)
		if gotAlice.Status != ProposalCollecting {
			t.Fatalf("alice status = %s (%s), want %s", gotAlice.Status, gotAlice.Reason, ProposalCollecting)
		}
	})

	t.Run("flood_from_one_member_cannot_evict_signer_ended_marker", func(t *testing.T) {
		sh, tempID := newSpendHarness(t, 3, "alice", "bob", "carol", "dave")
		rec := sh.record("alice", tempID)
		sh.fund(rec.Address, 500_000_000, 0)
		tip := int64(4242)
		stubTip(t, &tip)
		sh.as("alice")
		p, err := ProposeSpend(sh.ctx, tempID, []Recipient{{Address: payeeAddress(t), Atoms: 100_000_000}}, false,
			[]string{sh.nodeByNick("bob").uid, sh.nodeByNick("carol").uid}, "", 0, []byte("pass"))
		if err != nil {
			t.Fatal(err)
		}
		sh.pumpTo("bob")
		sh.as("bob")
		if err := SignIncomingProposal(sh.ctx, tempID, p.TxID, []byte("pass")); err != nil {
			t.Fatal(err)
		}
		sh.pump()
		signedByAliceAndBob := sh.proposal(t, "alice", tempID, p.TxID).RawTx

		// Carol (unsigned) tries to pre-poison Dave's marker first, then Bob's authentic expiry notice arrives.
		deliverAbortFrame(t, sh, rec.Address, p.TxID, "carol", "dave")
		sh.queue = nil
		tip = p.ExpiryHeight - 1
		sh.as("bob")
		sweepProposals(sh.ctx, sh.store("bob"))
		sh.pumpTo("dave")
		// Age Dave's marker by 10 seconds so Alice's subsequent flood arrives at a later timestamp.
		_ = sh.store("dave").UpdateProposal(tempID, p.TxID, false, func(_ *WalletRecord, mp *Proposal) error {
			mp.CreatedAt -= 10
			return nil
		})

		// Now Alice floods maxEndedMarkers+5 dummy TypeAbort frames to Dave to try evicting Bob's marker.
		for i := 0; i < maxEndedMarkers+5; i++ {
			deliverAbortFrame(t, sh, rec.Address, fmt.Sprintf("%064x", i+1000), "alice", "dave")
		}
		sh.queue = nil
		sh.resendSignReq(t, rec.Address, p.TxID, signedByAliceAndBob, "alice", "dave")
		if got := sh.proposal(t, "dave", tempID, p.TxID); got.Status == ProposalIncoming {
			t.Fatal("dave accepted expired Bob-signed transaction after Alice flooded TypeAbort markers")
		}
		if reasons := sentDeclines(t, sh, p.TxID); len(reasons) != 1 || !strings.Contains(reasons[0], "already settled") {
			t.Fatalf("dave declines = %q, want already settled", reasons)
		}
	})
}

