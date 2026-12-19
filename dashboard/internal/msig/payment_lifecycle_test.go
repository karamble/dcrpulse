// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package msig

import (
	"context"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/decred/dcrd/chaincfg/v3"
	"github.com/decred/dcrd/dcrec/secp256k1/v4"
	"github.com/decred/dcrd/dcrutil/v4"
	"github.com/decred/dcrd/txscript/v4/stdaddr"

	"dcrpulse/internal/services"
)

// forgetLadderViews drops the process-wide ladder memo, so two members of one
// wallet running in this process each derive their own window.
func forgetLadderViews() {
	ladderMu.Lock()
	ladderViews = map[string]*ladderView{}
	ladderMu.Unlock()
}

// payeeAddress is a Ds address outside every shared wallet.
func payeeAddress(t *testing.T) string {
	t.Helper()
	priv, err := secp256k1.GeneratePrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	a, err := stdaddr.NewAddressPubKeyHashEcdsaSecp256k1V0(dcrutil.Hash160(priv.PubKey().SerializeCompressed()), chaincfg.SimNetParams())
	if err != nil {
		t.Fatal(err)
	}
	return a.String()
}

// sentDeclines lists the reasons of every sig_decline waiting in the queue.
func sentDeclines(t *testing.T, sh *spendHarness, txid string) []string {
	t.Helper()
	var out []string
	for _, f := range sh.queue {
		fr, err := Parse(f.body, time.Now())
		if err != nil {
			continue
		}
		msg, err := DecodeMessage(fr.Payload)
		if err == nil && msg.Type == TypeSigDecline && msg.TxID == txid {
			out = append(out, msg.Reason)
		}
	}
	return out
}

func TestCheckRequestDeadline(t *testing.T) {
	const tip = 1000
	cases := []struct {
		name     string
		deadline int64
		want     string
	}{
		{"no deadline", 0, "carries no deadline"},
		{"ends with the next block", tip + 1, "already expired"},
		{"already past", tip - 5, "already expired"},
		{"the full lifetime", tip + RequestExpiryBlocks, ""},
		{"within the tip slack", tip + RequestExpiryBlocks + expirySlackBlocks, ""},
		{"beyond the lifetime", tip + RequestExpiryBlocks + expirySlackBlocks + 1, "longer than"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := checkRequestDeadline(c.deadline, tip)
			switch {
			case c.want == "" && err != nil:
				t.Fatalf("refused: %v", err)
			case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
				t.Fatalf("got %v, want a refusal mentioning %q", err, c.want)
			}
		})
	}
}

// The audit's lock-up: bob signs, carol declines, alice's round fails. The
// withdrawal reaches bob, so his signed copy lets the funds go and alice's
// corrected payment is accepted.
func TestSpendWithdrawalReleasesASignedCosigner(t *testing.T) {
	sh, tempID := newSpendHarness(t, 3, "alice", "bob", "carol")
	rec := sh.record("alice", tempID)
	sh.fund(rec.Address, 500_000_000, 0)
	bob, carol := sh.nodeByNick("bob"), sh.nodeByNick("carol")

	sh.as("alice")
	p1, err := ProposeSpend(sh.ctx, tempID, []Recipient{{Address: rec.Address, Atoms: 100_000_000}},
		false, []string{bob.uid, carol.uid}, "first", 0, []byte("pass"))
	if err != nil {
		t.Fatal(err)
	}
	sh.pumpTo("bob")
	sh.as("bob")
	if err := SignIncomingProposal(sh.ctx, tempID, p1.TxID, []byte("pass")); err != nil {
		t.Fatalf("bob sign: %v", err)
	}
	sh.pump()
	sh.as("carol")
	if err := RejectIncomingProposal(sh.ctx, tempID, p1.TxID, "wrong amount"); err != nil {
		t.Fatalf("carol reject: %v", err)
	}
	sh.pump()
	if got := sh.proposal(t, "alice", tempID, p1.TxID); got.Status != ProposalFailed {
		t.Fatalf("p1 at alice: %s", got.Status)
	}
	if got := sh.proposal(t, "bob", tempID, p1.TxID); got.Status != ProposalAborted || got.Live() {
		t.Fatalf("bob's signed copy is %s, want aborted", got.Status)
	}

	sh.as("alice")
	p2, err := ProposeSpend(sh.ctx, tempID, []Recipient{{Address: rec.Address, Atoms: 90_000_000}},
		false, []string{bob.uid, carol.uid}, "corrected", 0, []byte("pass"))
	if err != nil {
		t.Fatalf("re-propose: %v", err)
	}
	sh.pump()
	if got := sh.proposal(t, "bob", tempID, p2.TxID); got.Status != ProposalIncoming {
		t.Fatalf("bob holds p2 as %s %q, want incoming", got.Status, got.Reason)
	}
}

// A request whose deadline has already passed is declined on arrival and
// holds nothing.
func TestSpendRefusesAnExpiredRequest(t *testing.T) {
	sh, tempID := newSpendHarness(t, 2, "alice", "bob", "carol")
	rec := sh.record("alice", tempID)
	sh.fund(rec.Address, 500_000_000, 0)
	bob := sh.nodeByNick("bob")

	sh.as("alice")
	honest, err := ProposeSpend(sh.ctx, tempID, []Recipient{{Address: rec.Address, Atoms: 100_000_000}},
		false, []string{bob.uid}, "", 0, []byte("pass"))
	if err != nil {
		t.Fatal(err)
	}
	sh.queue = nil
	if err := AbortProposal(sh.ctx, tempID, honest.TxID); err != nil {
		t.Fatal(err)
	}
	sh.queue = nil
	tx, err := DecodeTxHex(honest.RawTx)
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range tx.TxIn {
		in.SignatureScript = nil
	}
	tx.TxIn[0].Sequence++
	raw, _ := tx.Bytes()
	signedHex, err := sh.signAs(t, sh.nodeByNick("alice"), hex.EncodeToString(raw))
	if err != nil {
		t.Fatal(err)
	}
	expired := tx.TxHash().String()
	tip, err := tipHeightSeam(sh.ctx)
	if err != nil {
		t.Fatal(err)
	}
	sh.resendSignReqUntil(t, rec.Address, expired, signedHex, "alice", "bob", tip)
	if _, _, ok := sh.store("bob").Proposal(tempID, expired); ok {
		t.Fatalf("bob queued an expired request")
	}
	reasons := sentDeclines(t, sh, expired)
	if len(reasons) != 1 || !strings.Contains(reasons[0], "already expired") {
		t.Fatalf("declines sent: %q", reasons)
	}
	sh.as("bob")
	if _, err := ProposeSpend(sh.ctx, tempID, []Recipient{{Address: rec.Address, Atoms: 10_000_000}},
		false, []string{sh.nodeByNick("carol").uid}, "", 0, []byte("pass")); err != nil {
		t.Fatalf("bob's funds are held: %v", err)
	}
}

// Once the chain reaches a request's expiry, the proposer and the cosigner
// both retire it and the funds are free again; one block earlier neither does.
func TestSpendRequestsExpire(t *testing.T) {
	sh, tempID := newSpendHarness(t, 2, "alice", "bob")
	rec := sh.record("alice", tempID)
	sh.fund(rec.Address, 500_000_000, 0)
	tip := int64(4242)
	orig := tipHeightSeam
	t.Cleanup(func() { tipHeightSeam = orig })
	tipHeightSeam = func(context.Context) (int64, error) { return tip, nil }

	sh.as("alice")
	p, err := ProposeSpend(sh.ctx, tempID, []Recipient{{Address: rec.Address, Atoms: 100_000_000}},
		false, []string{sh.nodeByNick("bob").uid}, "", 0, []byte("pass"))
	if err != nil {
		t.Fatal(err)
	}
	sh.pump()
	if got := sh.proposal(t, "bob", tempID, p.TxID); got.Status != ProposalIncoming {
		t.Fatalf("bob holds %s", got.Status)
	}
	sweep := func() {
		for _, nick := range []string{"alice", "bob"} {
			sh.as(nick)
			sweepProposals(sh.ctx, sh.store(nick))
		}
	}

	tip += RequestExpiryBlocks - 2
	sweep()
	for _, nick := range []string{"alice", "bob"} {
		if got := sh.proposal(t, nick, tempID, p.TxID); got.Status == ProposalExpired {
			t.Fatalf("%s retired the request a block early", nick)
		}
	}

	tip++
	sweep()
	for _, nick := range []string{"alice", "bob"} {
		if got := sh.proposal(t, nick, tempID, p.TxID); got.Status != ProposalExpired || got.Live() {
			t.Fatalf("%s holds the request as %s after its expiry", nick, got.Status)
		}
	}
	sh.queue = nil
	sh.as("bob")
	if _, err := ProposeSpend(sh.ctx, tempID, []Recipient{{Address: rec.Address, Atoms: 10_000_000}},
		false, []string{sh.nodeByNick("alice").uid}, "", 0, []byte("pass")); err != nil {
		t.Fatalf("the funds are still held after the expiry: %v", err)
	}
}

// Only the member who sent a request may withdraw it.
func TestSpendWithdrawalOnlyFromTheProposer(t *testing.T) {
	sh, tempID := newSpendHarness(t, 2, "alice", "bob", "carol")
	rec := sh.record("alice", tempID)
	sh.fund(rec.Address, 500_000_000, 0)
	sh.as("alice")
	p, err := ProposeSpend(sh.ctx, tempID, []Recipient{{Address: rec.Address, Atoms: 100_000_000}},
		false, []string{sh.nodeByNick("bob").uid}, "", 0, []byte("pass"))
	if err != nil {
		t.Fatal(err)
	}
	sh.pump()

	payload, err := EncodeMessage(&Message{Type: TypeAbort, WalletID: rec.Address, TxID: p.TxID})
	if err != nil {
		t.Fatal(err)
	}
	mid, _ := NewID()
	body, _ := Encode(payload, mid, time.Now().Add(time.Hour))
	carol := sh.nodeByNick("carol")
	sh.current = sh.nodeByNick("bob")
	handleInbound(carol.uid, carol.nick, body, time.Now())
	if got := sh.proposal(t, "bob", tempID, p.TxID); got.Status != ProposalIncoming {
		t.Fatalf("carol withdrew alice's request at bob: %s", got.Status)
	}

	sh.as("alice")
	if err := AbortProposal(sh.ctx, tempID, p.TxID); err != nil {
		t.Fatal(err)
	}
	sh.pump()
	if got := sh.proposal(t, "bob", tempID, p.TxID); got.Status != ProposalAborted {
		t.Fatalf("alice's withdrawal left bob's copy %s", got.Status)
	}
}

// A request for a payment this node already settled is answered at once.
func TestSpendSettledRequestIsDeclined(t *testing.T) {
	sh, tempID := newSpendHarness(t, 2, "alice", "bob")
	rec := sh.record("alice", tempID)
	sh.fund(rec.Address, 500_000_000, 0)
	sh.as("alice")
	p, err := ProposeSpend(sh.ctx, tempID, []Recipient{{Address: rec.Address, Atoms: 100_000_000}},
		false, []string{sh.nodeByNick("bob").uid}, "", 0, []byte("pass"))
	if err != nil {
		t.Fatal(err)
	}
	sh.pump()
	sh.as("bob")
	if err := RejectIncomingProposal(sh.ctx, tempID, p.TxID, "no"); err != nil {
		t.Fatal(err)
	}
	sh.pump()
	sh.queue = nil
	sh.resendSignReq(t, rec.Address, p.TxID, sh.proposal(t, "alice", tempID, p.TxID).RawTx, "alice", "bob")
	reasons := sentDeclines(t, sh, p.TxID)
	if len(reasons) != 1 || !strings.Contains(reasons[0], "already settled") {
		t.Fatalf("declines sent: %q", reasons)
	}
}

// Retrying a payment never repeats its txid: every request has its own nonce.
func TestSpendRetryGetsANewTxID(t *testing.T) {
	sh, tempID := newSpendHarness(t, 2, "alice", "bob")
	rec := sh.record("alice", tempID)
	sh.fund(rec.Address, 500_000_000, 0)
	pay := []Recipient{{Address: payeeAddress(t), Atoms: 1}}
	sh.as("alice")
	p1, err := ProposeSpend(sh.ctx, tempID, pay, true, []string{sh.nodeByNick("bob").uid}, "", 0, []byte("pass"))
	if err != nil {
		t.Fatal(err)
	}
	if err := AbortProposal(sh.ctx, tempID, p1.TxID); err != nil {
		t.Fatal(err)
	}
	// Send-all writes the amount into the recipient; ask for the same again.
	pay = []Recipient{{Address: pay[0].Address, Atoms: 1}}
	p2, err := ProposeSpend(sh.ctx, tempID, pay, true, []string{sh.nodeByNick("bob").uid}, "", 0, []byte("pass"))
	if err != nil {
		t.Fatal(err)
	}
	if p1.TxID == p2.TxID {
		t.Fatalf("the retry repeated txid %s", p1.TxID)
	}
	tx1, _ := DecodeTxHex(p1.RawTx)
	tx2, _ := DecodeTxHex(p2.RawTx)
	if tx1.Expiry != 0 || tx2.Expiry != 0 {
		t.Fatalf("expiries %d and %d; a payment carries none", tx1.Expiry, tx2.Expiry)
	}
	if tx1.TxIn[0].Sequence == tx2.TxIn[0].Sequence {
		t.Fatalf("both requests carry nonce %d", tx1.TxIn[0].Sequence)
	}
}

// After a gap's worth of abandoned payments the next change still pays an
// address every member watches, and the cosigner labels it change.
func TestChangeStaysInsideTheWatchedWindow(t *testing.T) {
	sh, tempID := newSpendHarness(t, 2, "alice", "bob")
	rec := sh.record("alice", tempID)
	sh.fund(rec.Address, 500_000_000, 0)
	bobUID := sh.nodeByNick("bob").uid
	pay := []Recipient{{Address: payeeAddress(t), Atoms: 100_000_000}}

	for i := uint32(0); i < GapInt+2; i++ {
		sh.as("alice")
		p, err := ProposeSpend(sh.ctx, tempID, pay, false, []string{bobUID}, "", 0, []byte("pass"))
		if err != nil {
			t.Fatalf("proposal %d: %v", i, err)
		}
		sh.pump()
		sh.as("bob")
		if err := RejectIncomingProposal(sh.ctx, tempID, p.TxID, "not now"); err != nil {
			t.Fatalf("reject %d: %v", i, err)
		}
		sh.pump()
	}
	if c := cursorValue(sh.record("alice", tempID).Int); c.Next > c.LastUsed+GapInt {
		t.Fatalf("alice's change cursor %d ran past the window %d", c.Next, c.LastUsed+GapInt)
	}

	sh.as("alice")
	p, err := ProposeSpend(sh.ctx, tempID, pay, false, []string{bobUID}, "", 0, []byte("pass"))
	if err != nil {
		t.Fatalf("final proposal: %v", err)
	}
	var change string
	for _, o := range p.Outputs {
		if o.IsChange {
			change = o.Address
		}
	}
	if change == "" {
		t.Fatal("the final payment has no change")
	}
	forgetLadderViews()
	sh.pump()
	for _, o := range sh.proposal(t, "bob", tempID, p.TxID).Outputs {
		if o.Address == change && !o.IsChange {
			t.Fatalf("bob does not recognize alice's change %s", change)
		}
	}
}

// A payment that fails at signing reserves no change index.
func TestFailedSigningReservesNoChangeIndex(t *testing.T) {
	sh, tempID := newSpendHarness(t, 2, "alice", "bob")
	rec := sh.record("alice", tempID)
	sh.fund(rec.Address, 500_000_000, 0)
	pay := []Recipient{{Address: rec.Address, Atoms: 100_000_000}}
	before := cursorValue(sh.record("alice", tempID).Int).Next
	orig := signSeam
	t.Cleanup(func() { signSeam = orig })
	signSeam = func(context.Context, string, []services.MsigPrevInput, uint32, []byte) (string, error) {
		return "", fmt.Errorf("invalid passphrase")
	}
	sh.as("alice")
	for i := uint32(0); i < GapInt; i++ {
		if _, err := ProposeSpend(sh.ctx, tempID, pay, false, []string{sh.nodeByNick("bob").uid}, "", 0, []byte("wrong")); err == nil {
			t.Fatal("a proposal with a failing signer succeeded")
		}
	}
	if after := cursorValue(sh.record("alice", tempID).Int).Next; after != before {
		t.Fatalf("failed signings moved the change cursor from %d to %d", before, after)
	}
	// A payment that is stored reserves exactly its change index.
	signSeam = orig
	if _, err := ProposeSpend(sh.ctx, tempID, pay, false, []string{sh.nodeByNick("bob").uid}, "", 0, []byte("pass")); err != nil {
		t.Fatal(err)
	}
	if after := cursorValue(sh.record("alice", tempID).Int).Next; after != before+1 {
		t.Fatalf("a stored payment moved the change cursor from %d to %d, want one step", before, after)
	}
}

// No cosigner's window may outlive the request itself.
func TestSpendWindowCannotOutliveTheRequest(t *testing.T) {
	sh, tempID := newSpendHarness(t, 2, "alice", "bob")
	rec := sh.record("alice", tempID)
	sh.fund(rec.Address, 500_000_000, 0)
	sh.as("alice")
	_, err := ProposeSpend(sh.ctx, tempID, []Recipient{{Address: rec.Address, Atoms: 100_000_000}},
		false, []string{sh.nodeByNick("bob").uid}, "", 25*time.Hour, []byte("pass"))
	if err == nil || !strings.Contains(err.Error(), "6 hours") {
		t.Fatalf("a 25-hour window: got %v", err)
	}
}
