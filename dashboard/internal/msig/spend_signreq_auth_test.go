// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package msig

import (
	"encoding/hex"
	"testing"
	"time"
)

func TestInboundSignReqRequiresSenderSignatureAndValidSigCount(t *testing.T) {
	sh, tempID := newSpendHarness(t, 2, "alice", "bob", "carol")
	rec := sh.record("alice", tempID)
	sh.fund(rec.Address, 500_000_000, 0)

	bobUID := sh.nodeByNick("bob").uid
	carolUID := sh.nodeByNick("carol").uid

	// Alice proposes a valid 1-of-2 signed transaction (signed only by Alice).
	sh.as("alice")
	prop, err := ProposeSpend(sh.ctx, tempID,
		[]Recipient{{Address: payeeAddress(t), Atoms: 100_000_000}},
		false, []string{bobUID}, "", 0, []byte("pass"))
	if err != nil {
		t.Fatalf("ProposeSpend: %v", err)
	}
	sh.pump()

	// Build an unsigned copy (empty SignatureScript on every input).
	unsignedTx, err := DecodeTxHex(prop.RawTx)
	if err != nil {
		t.Fatal(err)
	}
	for i := range unsignedTx.TxIn {
		unsignedTx.TxIn[i].SignatureScript = nil
	}
	unsignedBytes, err := unsignedTx.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	unsignedHex := hex.EncodeToString(unsignedBytes)

	// Case 1: Bob sends an unsigned (0-signature) TypeSignReq to Carol.
	t.Run("unsigned 0-sig rejected", func(t *testing.T) {
		sh.as("carol")
		carolRec := sh.record("carol", tempID)
		inboundSignReq(sh.ctx, sh.store("carol"), carolRec, &Message{
			Type: TypeSignReq, WalletID: carolRec.Address, TxID: prop.TxID, RawTx: unsignedHex, Expiry: prop.ExpiryHeight,
		}, bobUID, "bob", time.Now(), time.Now().Add(time.Hour).Unix())
		if _, p, ok := sh.store("carol").Proposal(tempID, prop.TxID); ok {
			t.Fatalf("carol accepted unsigned TypeSignReq as %s (SigCount=%d)", p.Status, p.SigCount)
		}
	})

	// Case 2: Bob forwards Alice's 1-sig RawTx to Carol (not signed by sender Bob).
	t.Run("non-sender-signed rejected", func(t *testing.T) {
		sh.as("carol")
		carolRec := sh.record("carol", tempID)
		inboundSignReq(sh.ctx, sh.store("carol"), carolRec, &Message{
			Type: TypeSignReq, WalletID: carolRec.Address, TxID: prop.TxID, RawTx: prop.RawTx, Expiry: prop.ExpiryHeight,
		}, bobUID, "bob", time.Now(), time.Now().Add(time.Hour).Unix())
		if _, p, ok := sh.store("carol").Proposal(tempID, prop.TxID); ok {
			t.Fatalf("carol accepted non-sender-signed TypeSignReq from bob (FromUID=%s, SigCount=%d)", p.FromUID, p.SigCount)
		}
	})

	// Case 3: Bob signs Alice's tx (now 2-of-2 == M), then Alice sends an
	// already-complete 2-sig TypeSignReq to Carol.
	t.Run("already-complete sigs rejected", func(t *testing.T) {
		sh.as("bob")
		fullRaw, err := sh.signAs(t, sh.nodeByNick("bob"), prop.RawTx)
		if err != nil {
			t.Fatal(err)
		}
		sh.as("carol")
		carolRec := sh.record("carol", tempID)
		aliceUID := sh.nodeByNick("alice").uid
		inboundSignReq(sh.ctx, sh.store("carol"), carolRec, &Message{
			Type: TypeSignReq, WalletID: carolRec.Address, TxID: prop.TxID, RawTx: fullRaw, Expiry: prop.ExpiryHeight,
		}, aliceUID, "alice", time.Now(), time.Now().Add(time.Hour).Unix())
		if _, p, ok := sh.store("carol").Proposal(tempID, prop.TxID); ok {
			t.Fatalf("carol accepted already-complete %d-of-%d TypeSignReq", p.SigCount, carolRec.M)
		}
	})

	// Case 4: Valid 1-of-2 TypeSignReq sent by Alice (signed by Alice) succeeds.
	t.Run("sender-signed 1-of-2 accepted", func(t *testing.T) {
		sh.as("carol")
		carolRec := sh.record("carol", tempID)
		aliceUID := sh.nodeByNick("alice").uid
		inboundSignReq(sh.ctx, sh.store("carol"), carolRec, &Message{
			Type: TypeSignReq, WalletID: carolRec.Address, TxID: prop.TxID, RawTx: prop.RawTx, Expiry: prop.ExpiryHeight,
		}, aliceUID, "alice", time.Now(), time.Now().Add(time.Hour).Unix())
		_, p, ok := sh.store("carol").Proposal(tempID, prop.TxID)
		if !ok || p.Status != ProposalIncoming || p.SigCount != 1 {
			t.Fatalf("carol rejected valid sender-signed TypeSignReq: ok=%v p=%+v", ok, p)
		}
	})

	_ = carolUID
}
