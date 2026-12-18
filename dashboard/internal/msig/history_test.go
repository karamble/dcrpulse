// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package msig

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/decred/dcrd/chaincfg/chainhash"
	"github.com/decred/dcrd/txscript/v4"
	"github.com/decred/dcrd/txscript/v4/stdaddr"
	"github.com/decred/dcrd/wire"

	"dcrpulse/internal/services"
)

// historyHarness runs a 2-of-3 payment alice proposes and bob approves,
// carol never asked, and serves the wallet's records through the seam.
type historyHarness struct {
	*spendHarness
	tempID   string
	payment  []byte
	txid     string
	fee      int64
	outside  string
	deposit  []byte
	unrelate []byte
	records  []services.MsigWalletTx
}

func newHistoryHarness(t *testing.T) *historyHarness {
	t.Helper()
	sh, tempID := newSpendHarness(t, 2, "alice", "bob", "carol")
	h := &historyHarness{spendHarness: sh, tempID: tempID}
	rec := sh.record("alice", tempID)
	params, err := paramsForNetwork(rec.Network)
	if err != nil {
		t.Fatal(err)
	}
	outside, err := stdaddr.NewAddressScriptHashV0([]byte{txscript.OP_TRUE}, params)
	if err != nil {
		t.Fatal(err)
	}
	h.outside = outside.String()
	sh.fund(rec.Address, 500_000_000, 0)

	base := broadcastSeam
	broadcastSeam = func(ctx context.Context, raw []byte) (string, error) {
		h.payment = append([]byte(nil), raw...)
		return base(ctx, raw)
	}
	sh.as("alice")
	prop, err := ProposeSpend(sh.ctx, tempID, []Recipient{{Address: h.outside, Atoms: 100_000_000}}, false,
		[]string{sh.nodeByNick("bob").uid, sh.nodeByNick("carol").uid}, "rent", 0, []byte("pass"))
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	h.txid, h.fee = prop.TxID, prop.FeeAtoms
	sh.pump()
	sh.as("bob")
	if err := SignIncomingProposal(sh.ctx, tempID, h.txid, []byte("pass")); err != nil {
		t.Fatalf("bob sign: %v", err)
	}
	sh.pump()
	sh.as("carol")
	sweepProposals(sh.ctx, sh.store("carol"))
	if p := sh.proposal(t, "carol", tempID, h.txid); !p.NoticeOnly {
		t.Fatalf("carol should only know the payment from its notice: %+v", p)
	}
	if len(h.payment) == 0 {
		t.Fatal("the payment was never sent")
	}

	h.deposit = txPaying(t, rec.Address, 500_000_000, params)
	h.unrelate = txPaying(t, h.outside, 7_000_000, params)
	orig := walletTxsSeam
	t.Cleanup(func() { walletTxsSeam = orig })
	walletTxsSeam = func(context.Context, int32) ([]services.MsigWalletTx, error) { return h.records, nil }
	now := time.Now().Unix()
	h.records = []services.MsigWalletTx{
		{TxID: txidOf(t, h.deposit), Raw: h.deposit, Height: 4200, Timestamp: now - 3600},
		{TxID: txidOf(t, h.unrelate), Raw: h.unrelate, Height: 4210, Timestamp: now - 1800},
		{TxID: h.txid, Raw: h.payment, Height: 4240, Timestamp: now - 600,
			Debits: []services.MsigWalletDebit{{Index: 0, PrevAmount: 500_000_000}}},
	}
	return h
}

// txPaying is a transaction from an outside input paying atoms to address.
func txPaying(t *testing.T, address string, atoms int64, params stdaddr.AddressParamsV0) []byte {
	t.Helper()
	addr, err := stdaddr.DecodeAddress(address, params)
	if err != nil {
		t.Fatal(err)
	}
	version, script := addr.PaymentScript()
	tx := wire.NewMsgTx()
	tx.AddTxIn(wire.NewTxIn(wire.NewOutPoint(&chainhash.Hash{7}, 0, 0), 900_000_000, nil))
	tx.AddTxOut(&wire.TxOut{Value: atoms, Version: version, PkScript: script})
	var buf bytes.Buffer
	if err := tx.Serialize(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func txidOf(t *testing.T, raw []byte) string {
	t.Helper()
	var tx wire.MsgTx
	if err := tx.Deserialize(bytes.NewReader(raw)); err != nil {
		t.Fatal(err)
	}
	return tx.TxHash().String()
}

func (h *historyHarness) historyAs(t *testing.T, nick string) []HistoryEntry {
	t.Helper()
	h.as(nick)
	entries, tip, err := History(h.ctx, h.tempID)
	if err != nil {
		t.Fatalf("%s history: %v", nick, err)
	}
	if tip != 4242 {
		t.Fatalf("tip %d", tip)
	}
	return entries
}

func signerNames(e HistoryEntry) string {
	var names []string
	for _, s := range e.Signers {
		if s.You {
			names = append(names, "you")
		} else {
			names = append(names, s.Nick)
		}
	}
	return strings.Join(names, ",")
}

func TestHistoryListsDepositsAndPaymentsFromTheWallet(t *testing.T) {
	h := newHistoryHarness(t)
	entries := h.historyAs(t, "alice")
	if len(entries) != 2 {
		t.Fatalf("%d entries, want the deposit and the payment only: %+v", len(entries), entries)
	}
	sent, received := entries[0], entries[1]
	if sent.Kind != HistorySent || sent.TxID != h.txid || received.Kind != HistoryReceived {
		t.Fatalf("order or kinds: %+v", entries)
	}
	if received.AmountAtoms != 500_000_000 || len(received.Outputs) != 1 || received.Confirmations != 43 {
		t.Fatalf("deposit: %+v", received)
	}
	if sent.AmountAtoms != 100_000_000 || sent.FeeAtoms != h.fee || sent.Confirmations != 3 {
		t.Fatalf("payment amount %d fee %d (want %d) confirmations %d", sent.AmountAtoms, sent.FeeAtoms, h.fee, sent.Confirmations)
	}
	var change, paid int64
	for _, o := range sent.Outputs {
		if o.IsChange {
			change += o.Atoms
		} else if o.Address == h.outside {
			paid += o.Atoms
		}
	}
	if paid != 100_000_000 || change != 500_000_000-100_000_000-h.fee {
		t.Fatalf("outputs: paid %d change %d", paid, change)
	}
	if sent.Part != PartProposed || sent.Proposer == nil || !sent.Proposer.You || sent.Note != "rent" {
		t.Fatalf("alice's part: %+v", sent)
	}
	if got := signerNames(sent); got != "you,bob" && got != "bob,you" {
		t.Fatalf("signers %q", got)
	}
}

func TestHistoryTellsEachMemberTheirPart(t *testing.T) {
	h := newHistoryHarness(t)
	bob := h.historyAs(t, "bob")[0]
	if bob.Part != PartApproved || bob.Proposer == nil || bob.Proposer.Nick != "alice" {
		t.Fatalf("bob's part: %+v", bob)
	}
	carol := h.historyAs(t, "carol")[0]
	if carol.Part != PartNotAsked || carol.Proposer == nil || carol.Proposer.Nick != "alice" {
		t.Fatalf("carol's part: %+v", carol)
	}
	if carol.AmountAtoms != 100_000_000 || carol.FeeAtoms != h.fee {
		t.Fatalf("carol sees amount %d fee %d", carol.AmountAtoms, carol.FeeAtoms)
	}
	if got := signerNames(carol); got != "alice,bob" && got != "bob,alice" {
		t.Fatalf("carol's signers %q", got)
	}
}

func TestHistoryNamesSignersWithoutAPaymentRecord(t *testing.T) {
	h := newHistoryHarness(t)
	if err := h.store("carol").UpdateWallet(h.tempID, func(r *WalletRecord) error {
		delete(r.Proposals, h.txid)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	carol := h.historyAs(t, "carol")[0]
	if carol.Part != PartNotSigned || carol.Proposer != nil {
		t.Fatalf("no record: %+v", carol)
	}
	if got := signerNames(carol); got != "alice,bob" && got != "bob,alice" {
		t.Fatalf("signers without a record %q", got)
	}
}

func TestHistoryPutsUnminedFirstWithoutConfirmations(t *testing.T) {
	h := newHistoryHarness(t)
	h.records[2].Height = -1
	h.records = append(h.records[2:], h.records[:2]...)
	entries := h.historyAs(t, "alice")
	if entries[0].TxID != h.txid || entries[0].Confirmations != 0 || entries[0].Height != -1 {
		t.Fatalf("unmined payment: %+v", entries[0])
	}
}

func TestHistoryLeavesTheFeeOutWhenAnInputValueIsUnknown(t *testing.T) {
	h := newHistoryHarness(t)
	h.records[2].Debits = nil
	if sent := h.historyAs(t, "alice")[0]; sent.FeeAtoms != 0 || sent.AmountAtoms != 100_000_000 {
		t.Fatalf("fee without input values: %+v", sent)
	}
}

func TestHistoryNeedsTheOwningWalletActive(t *testing.T) {
	h := newHistoryHarness(t)
	orig := activeWalletSeam
	t.Cleanup(func() { activeWalletSeam = orig })
	activeWalletSeam = func() string { return "another-wallet" }
	if _, _, err := History(h.ctx, h.tempID); err == nil || !strings.Contains(err.Error(), "switch to it first") {
		t.Fatalf("history of an inactive wallet: %v", err)
	}
}
