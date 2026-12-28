// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"strings"
	"testing"
	"time"

	"github.com/karamble/dcrairgap"
	"github.com/karamble/dcrairgap/ur"
)

func TestDeviceBalanceEntry(t *testing.T) {
	fp := [4]byte{0x6e, 0xbc, 0x83, 0x32}
	now := time.Now()
	text, code, err := deviceBalanceEntry(dcrairgap.Mainnet, fp, 1234560000, 7, 20.5, now)
	if err != nil {
		t.Fatal(err)
	}
	b, err := dcrairgap.ParseBalance(text)
	if err != nil {
		t.Fatal(err)
	}
	if b.Network != dcrairgap.Mainnet || b.AccountFP == nil || *b.AccountFP != fp || b.Atoms != 1234560000 {
		t.Fatalf("balance reads back as %+v", b)
	}
	// 12.3456 DCR at 20.5 USD.
	if b.Fiat != 253.08 || b.Currency != "USD" || b.Via != deviceBalanceVia {
		t.Fatalf("fiat %v %s via %q", b.Fiat, b.Currency, b.Via)
	}
	if b.AsOf != now.UTC().Format(deviceBalanceTimeLayout) || !strings.HasSuffix(b.AsOf, " UTC") {
		t.Fatalf("asof %q", b.AsOf)
	}
	if b.NextIndex == nil || *b.NextIndex != 7 {
		t.Fatalf("next index reads back as %v", b.NextIndex)
	}

	urType, payload, err := ur.Decode(code)
	if err != nil || urType != dcrairgap.URBalance || string(payload) != string(text) {
		t.Fatalf("code holds %q %q (%v)", urType, payload, err)
	}
}

func TestDeviceBalanceEntryWithoutRate(t *testing.T) {
	text, _, err := deviceBalanceEntry(dcrairgap.Testnet3, [4]byte{1, 2, 3, 4}, 0, 0, 0, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(text), "fiat=") || strings.Contains(string(text), "currency=") {
		t.Fatalf("fiat written without a rate:\n%s", text)
	}
	if !strings.Contains(string(text), "network=testnet3\n") || !strings.Contains(string(text), "dcr=0.00000000\n") {
		t.Fatalf("unexpected text:\n%s", text)
	}
	// An account that has handed out no address yet starts at index 0.
	if !strings.HasSuffix(string(text), "next_index=0\n") {
		t.Fatalf("index 0 not written:\n%s", text)
	}
}

func TestDeviceBalanceEntryRefusesAHardenedIndex(t *testing.T) {
	if _, _, err := deviceBalanceEntry(dcrairgap.Mainnet, [4]byte{1, 2, 3, 4}, 1, 1<<31, 0, time.Now()); err == nil {
		t.Fatal("a balance with a hardened address index was built")
	}
	if _, _, err := deviceBalanceEntry(dcrairgap.Mainnet, [4]byte{1, 2, 3, 4}, 1, 1<<31-1, 0, time.Now()); err != nil {
		t.Fatalf("the largest index was refused: %v", err)
	}
}

func TestDeviceBalanceEntryRefusesAnUnknownNetwork(t *testing.T) {
	if _, _, err := deviceBalanceEntry("simnet", [4]byte{}, 1, 0, 0, time.Now()); err == nil {
		t.Fatal("a balance for simnet was built")
	}
}
