// Copyright (c) 2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package msig

import (
	"strings"
	"testing"

	"decred.org/dcrwallet/v5/wallet/txrules"
	"github.com/decred/dcrd/wire"
)

func TestBuildSpendAndCheckPlainPaymentRejectOversizedTransactions(t *testing.T) {
	w := newTestWallet(t, 2, 3)

	// 3,100 outputs push the serialized transaction past MaxRawTxHex/2
	// (100,000 bytes = 200,000 hex characters).
	recipients := make([]Recipient, 3100)
	for i := range recipients {
		recipients[i] = Recipient{
			Address: w.addr,
			Atoms:   100_000,
		}
	}

	const inputAtoms = int64(5_000_000_000)
	utxos := []UTXO{{
		TxID:  strings.Repeat("ab", 32),
		Vout:  0,
		Tree:  0,
		Atoms: inputAtoms,
	}}

	tx, _, _, err := BuildSpend(BuildSpendParams{
		UTXOs:         utxos,
		Recipients:    recipients,
		ChangeAddress: w.addr,
		RedeemScript:  w.redeem,
		ChainParams:   w.params,
		RelayFeePerKb: txrules.DefaultRelayFeePerKb,
	})
	if err == nil {
		t.Fatalf("BuildSpend accepted oversized transaction of %d estimated bytes (> %d)",
			EstimateSize(tx, w.m, len(w.redeem)), MaxRawTxHex/2)
	}

	// Also verify checkPlainPayment directly rejects a valid-fee transaction
	// whose fully-signed estimated size exceeds MaxRawTxHex/2.
	oversized := w.fundingTx()
	oversized.TxOut = nil
	for range 3100 {
		oversized.AddTxOut(&wire.TxOut{Value: 100_000, Version: w.pkVers, PkScript: w.pkScript})
	}
	estSize := EstimateSize(oversized, w.m, len(w.redeem))
	if estSize <= MaxRawTxHex/2 {
		t.Fatalf("fixture size %d <= %d", estSize, MaxRawTxHex/2)
	}
	validFee := int64(txrules.FeeForSerializeSize(txrules.DefaultRelayFeePerKb, estSize))
	totalOut := int64(3100) * 100_000
	if err := checkPlainPayment(oversized, totalOut+validFee, w.m, len(w.redeem)); err == nil {
		t.Fatalf("checkPlainPayment accepted oversized transaction of %d bytes (> %d)", estSize, MaxRawTxHex/2)
	}
}
