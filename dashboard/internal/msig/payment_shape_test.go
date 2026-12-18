// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package msig

import (
	"encoding/hex"
	"strings"
	"testing"
	"time"

	"decred.org/dcrwallet/v5/wallet/txrules"
	"github.com/decred/dcrd/blockchain/stake/v5"
	"github.com/decred/dcrd/chaincfg/chainhash"
	"github.com/decred/dcrd/chaincfg/v3"
	"github.com/decred/dcrd/dcrec/secp256k1/v4"
	"github.com/decred/dcrd/dcrutil/v4"
	"github.com/decred/dcrd/txscript/v4"
	"github.com/decred/dcrd/txscript/v4/stdaddr"
	"github.com/decred/dcrd/wire"
)

// pkhScript returns the payment script of a fresh Ds address.
func pkhScript(t *testing.T, params *chaincfg.Params) []byte {
	t.Helper()
	priv, err := secp256k1.GeneratePrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	a, err := stdaddr.NewAddressPubKeyHashEcdsaSecp256k1V0(dcrutil.Hash160(priv.PubKey().SerializeCompressed()), params)
	if err != nil {
		t.Fatal(err)
	}
	_, s := a.PaymentScript()
	return s
}

// ticketTx builds a consensus-shaped ticket spending one input: its voting
// output pays votePay, its reward commitment names rewardTo, its change pays
// change. It is the shape a member would hand cosigners to steal the price.
func ticketTx(t *testing.T, in wire.OutPoint, inAtoms, price int64, votePay, change *stdaddr.AddressScriptHashV0, rewardTo stdaddr.StakeAddress) *wire.MsgTx {
	t.Helper()
	const fee = 10_000
	tx := wire.NewMsgTx()
	tx.AddTxIn(wire.NewTxIn(&in, inAtoms, nil))
	v, s := votePay.VotingRightsScript()
	tx.AddTxOut(&wire.TxOut{Value: price, Version: v, PkScript: s})
	v, s = rewardTo.RewardCommitmentScript(price+fee, 0, 0)
	tx.AddTxOut(&wire.TxOut{Value: 0, Version: v, PkScript: s})
	v, s = change.StakeChangeScript()
	tx.AddTxOut(&wire.TxOut{Value: inAtoms - price - fee, Version: v, PkScript: s})
	if err := stake.CheckSStx(tx); err != nil {
		t.Fatalf("not a consensus-shaped ticket: %v", err)
	}
	return tx
}

func TestCheckPaymentShape(t *testing.T) {
	w := newTestWallet(t, 2, 3)
	params := w.params
	recipient := pkhScript(t, params)
	h, _ := chainhash.NewHashFromStr(strings.Repeat("11", 32))
	in := wire.OutPoint{Hash: *h, Index: 0, Tree: wire.TxTreeRegular}

	base := func() *wire.MsgTx {
		tx := wire.NewMsgTx()
		tx.AddTxIn(wire.NewTxIn(&in, 200_000_000, nil))
		tx.AddTxOut(&wire.TxOut{Value: 100_000_000, Version: 0, PkScript: recipient})
		tx.AddTxOut(&wire.TxOut{Value: 50_000_000, Version: w.pkVers, PkScript: w.pkScript})
		return tx
	}
	sharedAddr, err := stdaddr.NewAddressScriptHashV0(w.redeem, params)
	if err != nil {
		t.Fatal(err)
	}
	priv, err := secp256k1.GeneratePrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	pubHash := dcrutil.Hash160(priv.PubKey().SerializeCompressed())
	attacker, err := stdaddr.NewAddressPubKeyHashEcdsaSecp256k1V0(pubHash, params)
	if err != nil {
		t.Fatal(err)
	}
	ticket := ticketTx(t, in, 300_000_000, 200_000_000, sharedAddr, sharedAddr, attacker)
	revocation, err := stake.CreateRevocationFromTicket(&chainhash.Hash{}, stake.ConvertToMinimalOutputs(ticket),
		0, wire.TxVersion, params, nil, false)
	if err != nil {
		t.Fatalf("revocation: %v", err)
	}
	pk, err := stdaddr.NewAddressPubKeyEcdsaSecp256k1V0(priv.PubKey(), params)
	if err != nil {
		t.Fatal(err)
	}
	_, pkScript := pk.PaymentScript()
	ed, err := stdaddr.NewAddressPubKeyHashEd25519V0(pubHash, params)
	if err != nil {
		t.Fatal(err)
	}
	_, edScript := ed.PaymentScript()
	_, stakeChange := sharedAddr.StakeChangeScript()
	nullData, err := txscript.NewScriptBuilder().AddOp(txscript.OP_RETURN).AddData([]byte("x")).Script()
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		tx   func() *wire.MsgTx
		want string
	}{
		{"plain payment", base, ""},
		{"ticket purchase", func() *wire.MsgTx { return ticket }, "stake or treasury"},
		{"revocation", func() *wire.MsgTx { return revocation }, "stake or treasury"},
		{"treasury version", func() *wire.MsgTx { tx := base(); tx.Version = wire.TxVersionTreasury; return tx }, "transaction version"},
		{"lock time", func() *wire.MsgTx { tx := base(); tx.LockTime = 1_200_000; return tx }, "time-locked"},
		{"no inputs", func() *wire.MsgTx { tx := base(); tx.TxIn = nil; return tx }, "between 1 and"},
		{"too many inputs", func() *wire.MsgTx {
			tx := base()
			for i := range MaxInputs {
				op := in
				op.Index = uint32(i + 1)
				tx.AddTxIn(wire.NewTxIn(&op, 1_000_000, nil))
			}
			return tx
		}, "between 1 and"},
		{"same input twice", func() *wire.MsgTx { tx := base(); tx.AddTxIn(wire.NewTxIn(&in, 200_000_000, nil)); return tx }, "same funds twice"},
		{"no outputs", func() *wire.MsgTx { tx := base(); tx.TxOut = nil; return tx }, "no outputs"},
		{"script version 1", func() *wire.MsgTx { tx := base(); tx.TxOut[0].Version = 1; return tx }, "unknown script version"},
		{"negative amount", func() *wire.MsgTx { tx := base(); tx.TxOut[0].Value = -1; return tx }, "invalid amount"},
		{"above supply", func() *wire.MsgTx { tx := base(); tx.TxOut[0].Value = int64(dcrutil.MaxAmount) + 1; return tx }, "invalid amount"},
		{"outputs above supply", func() *wire.MsgTx {
			tx := base()
			tx.TxOut[0].Value = int64(dcrutil.MaxAmount)
			return tx
		}, "exceed the total supply"},
		{"null data", func() *wire.MsgTx { tx := base(); tx.TxOut[1].PkScript = nullData; return tx }, "Ds or Dc"},
		{"pay to pubkey", func() *wire.MsgTx { tx := base(); tx.TxOut[0].PkScript = pkScript; return tx }, "Ds or Dc"},
		{"ed25519 pubkey hash", func() *wire.MsgTx { tx := base(); tx.TxOut[0].PkScript = edScript; return tx }, "Ds or Dc"},
		{"stake change script", func() *wire.MsgTx { tx := base(); tx.TxOut[1].PkScript = stakeChange; return tx }, "Ds or Dc"},
		{"dust", func() *wire.MsgTx { tx := base(); tx.TxOut[0].Value = 100; return tx }, "dust"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := checkPaymentShape(c.tx())
			switch {
			case c.want == "" && err != nil:
				t.Fatalf("refused a plain payment: %v", err)
			case c.want != "" && err == nil:
				t.Fatalf("accepted it, want a refusal mentioning %q", c.want)
			case c.want != "" && !strings.Contains(err.Error(), c.want):
				t.Fatalf("refused with %q, want %q", err, c.want)
			}
		})
	}
}

func TestCheckPlainPaymentFee(t *testing.T) {
	w := newTestWallet(t, 2, 3)
	recipient := pkhScript(t, w.params)
	h, _ := chainhash.NewHashFromStr(strings.Repeat("22", 32))
	tx := wire.NewMsgTx()
	tx.AddTxIn(wire.NewTxIn(&wire.OutPoint{Hash: *h}, 0, nil))
	tx.AddTxOut(&wire.TxOut{Value: 100_000_000, PkScript: recipient})
	size := EstimateSize(tx, w.m, len(w.redeem))
	floor := int64(txrules.FeeForSerializeSize(txrules.DefaultRelayFeePerKb, size))
	ceiling := int64(txrules.FeeForSerializeSize(maxFeeRateMultiple*txrules.DefaultRelayFeePerKb, size))

	cases := []struct {
		name string
		fee  int64
		want string
	}{
		{"at the floor", floor, ""},
		{"at the ceiling", ceiling, ""},
		{"below the floor", floor - 1, "minimum fee"},
		{"no fee", 0, "minimum fee"},
		{"above the ceiling", ceiling + 1, "unusually high fee"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := checkPlainPayment(tx, 100_000_000+c.fee, w.m, len(w.redeem))
			switch {
			case c.want == "" && err != nil:
				t.Fatalf("refused: %v", err)
			case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
				t.Fatalf("got %v, want a refusal mentioning %q", err, c.want)
			}
		})
	}
}

// Every honest proposal must pass the cosigner's check, or a correct payment
// would be declined: both the change path and the send-all path, at every
// input count and wallet size.
func TestBuiltPaymentsPassThePlainPaymentCheck(t *testing.T) {
	const tip = 4242
	const expiry = tip + RequestExpiryBlocks
	for n := 1; n <= MaxPubKeys; n++ {
		for _, m := range []int{1, n} {
			w := newTestWallet(t, m, n)
			recipient, err := stdaddr.NewAddressPubKeyHashEcdsaSecp256k1V0(
				dcrutil.Hash160(w.sorted[0]), w.params)
			if err != nil {
				t.Fatal(err)
			}
			_, recScript := recipient.PaymentScript()
			for k := 1; k <= MaxInputs; k++ {
				utxos := make([]UTXO, k)
				var sum int64
				for i := range utxos {
					utxos[i] = UTXO{TxID: strings.Repeat("33", 32), Vout: uint32(i), Atoms: 100_000_000}
					sum += utxos[i].Atoms
				}
				tx, _, _, err := BuildSpend(BuildSpendParams{
					UTXOs: utxos, Recipients: []Recipient{{Address: recipient.String(), Atoms: 50_000_000}},
					ChangeAddress: w.addr, RedeemScript: w.redeem, ChainParams: w.params, Expiry: expiry,
				})
				if err != nil {
					t.Fatalf("%d-of-%d, %d inputs: build: %v", m, n, k, err)
				}
				if err := checkPlainPayment(tx, sum, m, len(w.redeem)); err != nil {
					t.Fatalf("%d-of-%d, %d inputs: change payment refused: %v", m, n, k, err)
				}

				size := EstimateSpendSize(k, []int{len(recScript)}, 0, m, n)
				fee := int64(txrules.FeeForSerializeSize(txrules.DefaultRelayFeePerKb, size))
				tx, _, _, err = BuildSpend(BuildSpendParams{
					UTXOs: utxos, Recipients: []Recipient{{Address: recipient.String(), Atoms: sum - fee}},
					ChangeAddress: w.addr, RedeemScript: w.redeem, ChainParams: w.params, Expiry: expiry,
				})
				if err != nil {
					t.Fatalf("%d-of-%d, %d inputs: build send-all: %v", m, n, k, err)
				}
				if err := checkPlainPayment(tx, sum, m, len(w.redeem)); err != nil {
					t.Fatalf("%d-of-%d, %d inputs: send-all refused: %v", m, n, k, err)
				}
				if err := checkPaymentExpiry(tx, tip); err != nil {
					t.Fatalf("%d-of-%d, %d inputs: expiry refused: %v", m, n, k, err)
				}
			}
		}
	}
}

func TestBuildSpendRefusesOddRecipients(t *testing.T) {
	w := newTestWallet(t, 2, 3)
	priv, err := secp256k1.GeneratePrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	pk, err := stdaddr.NewAddressPubKeyEcdsaSecp256k1V0(priv.PubKey(), w.params)
	if err != nil {
		t.Fatal(err)
	}
	pkh := pk.AddressPubKeyHash()
	utxos := []UTXO{{TxID: strings.Repeat("44", 32), Atoms: 100_000_000}}
	build := func(addr string, atoms int64) error {
		_, _, _, err := BuildSpend(BuildSpendParams{
			UTXOs: utxos, Recipients: []Recipient{{Address: addr, Atoms: atoms}},
			ChangeAddress: w.addr, RedeemScript: w.redeem, ChainParams: w.params,
		})
		return err
	}
	if err := build(pk.String(), 50_000_000); err == nil || !strings.Contains(err.Error(), "not a standard") {
		t.Fatalf("pay-to-pubkey recipient: got %v", err)
	}
	if err := build(pkh.String(), 100); err == nil || !strings.Contains(err.Error(), "dust") {
		t.Fatalf("dust recipient: got %v", err)
	}
	if err := build(pkh.String(), 50_000_000); err != nil {
		t.Fatalf("plain recipient refused: %v", err)
	}
}

// The audit's ticket attack: a member asks cosigners to sign a ticket paid
// from the shared funds whose reward commitment names the member. It must be
// declined on arrival, and refused at signing even if a record exists.
func TestSpendRefusesTicketPurchase(t *testing.T) {
	sh, tempID := newSpendHarness(t, 2, "alice", "bob", "carol")
	rec := sh.record("alice", tempID)
	params, err := paramsForNetwork(rec.Network)
	if err != nil {
		t.Fatal(err)
	}
	sh.fund(rec.Address, 300_000_000, 0)
	internal0, err := entryAt(rec, BranchInternal, 0)
	if err != nil {
		t.Fatal(err)
	}
	vote, err := stdaddr.NewAddressScriptHashV0(internal0.Script, params)
	if err != nil {
		t.Fatal(err)
	}
	priv, err := secp256k1.GeneratePrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	attacker, err := stdaddr.NewAddressPubKeyHashEcdsaSecp256k1V0(dcrutil.Hash160(priv.PubKey().SerializeCompressed()), params)
	if err != nil {
		t.Fatal(err)
	}
	h, _ := chainhash.NewHashFromStr(strings.Repeat("11", 32))
	tx := ticketTx(t, wire.OutPoint{Hash: *h, Index: 0}, 300_000_000, 200_000_000, vote, vote, attacker)
	raw, err := tx.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	txid := tx.TxHash().String()
	signedHex, err := sh.signAs(t, sh.nodeByNick("alice"), hex.EncodeToString(raw))
	if err != nil {
		t.Fatal(err)
	}

	sh.queue = nil
	sh.resendSignReq(t, rec.Address, txid, signedHex, "alice", "bob")
	if _, _, ok := sh.store("bob").Proposal(tempID, txid); ok {
		t.Fatalf("bob queued a ticket purchase for review")
	}
	declined := false
	for _, f := range sh.queue {
		fr, err := Parse(f.body, time.Now())
		if err != nil {
			continue
		}
		msg, err := DecodeMessage(fr.Payload)
		if err == nil && msg.Type == TypeSigDecline && msg.TxID == txid && strings.Contains(msg.Reason, "stake or treasury") {
			declined = true
		}
	}
	if !declined {
		t.Fatalf("bob sent no decline naming the stake transaction")
	}

	alice := sh.nodeByNick("alice")
	err = sh.store("bob").UpdateProposal(tempID, txid, true, func(_ *WalletRecord, p *Proposal) error {
		*p = Proposal{
			TxID: txid, Role: RoleCosigner, Status: ProposalIncoming, RawTx: signedHex,
			FromUID: alice.uid, FromNick: alice.nick,
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sh.as("bob")
	err = SignIncomingProposal(sh.ctx, tempID, txid, []byte("pass"))
	if err == nil || !strings.Contains(err.Error(), "stake or treasury") {
		t.Fatalf("signing a stored ticket record: got %v", err)
	}
	if p := sh.proposal(t, "bob", tempID, txid); p.Status != ProposalIncoming || p.SigCount != 0 {
		t.Fatalf("bob's record changed: status %s, %d signature(s)", p.Status, p.SigCount)
	}
}

// An input must match a wallet UTXO by tree as well as txid and index.
func TestSpendRefusesInputFromTheWrongTree(t *testing.T) {
	sh, tempID := newSpendHarness(t, 2, "alice", "bob", "carol")
	rec := sh.record("alice", tempID)
	sh.fund(rec.Address, 500_000_000, 0)
	sh.as("alice")
	prop, err := ProposeSpend(sh.ctx, tempID,
		[]Recipient{{Address: rec.Address, Atoms: 100_000_000}},
		false, []string{sh.nodeByNick("bob").uid}, "", 0, []byte("pass"))
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	tx, err := DecodeTxHex(prop.RawTx)
	if err != nil {
		t.Fatal(err)
	}
	tx.TxIn[0].PreviousOutPoint.Tree = wire.TxTreeStake
	tx.TxIn[0].SignatureScript = nil
	raw, err := tx.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	signedHex, err := sh.signAs(t, sh.nodeByNick("alice"), hex.EncodeToString(raw))
	if err != nil {
		t.Fatal(err)
	}
	txid := tx.TxHash().String()
	sh.resendSignReq(t, rec.Address, txid, signedHex, "alice", "bob")
	if _, _, ok := sh.store("bob").Proposal(tempID, txid); ok {
		t.Fatalf("bob queued a request spending a stake-tree outpoint the wallet does not hold")
	}
}
