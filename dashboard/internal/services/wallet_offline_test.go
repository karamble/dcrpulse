// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"bytes"
	"errors"
	"testing"

	"github.com/karamble/dcrairgap/ur"
)

func TestParseSignedTransactionFromScannedParts(t *testing.T) {
	// The capture holds the device's whole loop, repair frames included.
	txBytes, tx, err := ParseSignedTransaction(airgapFixture(t, "send-signed-frames.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := tx.Bytes(); !bytes.Equal(got, txBytes) || len(tx.TxIn) != 1 || len(tx.TxOut) != 2 {
		t.Fatalf("unexpected transaction %s", tx.TxHash())
	}
	if err := CheckSignedAgainstRequest(airgapFixture(t, "send.dcrtx"), tx); err != nil {
		t.Fatal(err)
	}

	if _, _, err := ParseSignedTransaction(airgapFixture(t, "account.ur")); err == nil {
		t.Fatal("an account code was read as a signed transaction")
	}
	// The same transaction under another type is not what the device sends.
	if _, _, err := ParseSignedTransaction([]byte(ur.Encode("dcr-sign-request", txBytes))); err == nil {
		t.Fatal("a code of another type was read as a signed transaction")
	}
	if got, _, err := ParseSignedTransaction([]byte(ur.Encode("dcr-signed-tx", txBytes))); err != nil || !bytes.Equal(got, txBytes) {
		t.Fatalf("a single code was not read: %v", err)
	}
	frames := bytes.Fields(airgapFixture(t, "send-signed-frames.txt"))
	if _, _, err := ParseSignedTransaction(frames[1]); err == nil {
		t.Fatal("one part of two was read as a signed transaction")
	}
}

func TestCheckSignedAgainstRequest(t *testing.T) {
	request := airgapFixture(t, "request.dcrtx")
	_, tx, err := ParseSignedTransaction(airgapFixture(t, "signed.dcrtx"))
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckSignedAgainstRequest(request, tx); err != nil {
		t.Fatal(err)
	}

	// Signed by the device for another request that spends the same coin.
	if err := CheckSignedAgainstRequest(airgapFixture(t, "send.dcrtx"), tx); !errors.Is(err, ErrSignedTxMismatch) {
		t.Fatalf("transaction of another request: %v", err)
	}
	if err := CheckSignedAgainstRequest([]byte("not a request"), tx); !errors.Is(err, ErrSignedTxMismatch) {
		t.Fatalf("unreadable request: %v", err)
	}

	damaged := tx.Copy()
	script := damaged.TxIn[0].SignatureScript
	script[len(script)/4] ^= 1
	if err := CheckSignedAgainstRequest(request, damaged); !errors.Is(err, ErrSignedTxMismatch) {
		t.Fatalf("damaged signature: %v", err)
	}
	moved := tx.Copy()
	moved.TxOut[0].Value++
	if err := CheckSignedAgainstRequest(request, moved); !errors.Is(err, ErrSignedTxMismatch) {
		t.Fatalf("changed output: %v", err)
	}
}
