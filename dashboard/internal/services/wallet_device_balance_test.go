// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	pb "decred.org/dcrwallet/v5/rpc/walletrpc"
	"github.com/karamble/dcrairgap"
	"github.com/karamble/dcrairgap/ur"
	"google.golang.org/grpc"

	"dcrpulse/internal/rpc"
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

// balanceWallet is a paired wallet that also lists its accounts.
type balanceWallet struct {
	pairedWallet
	accounts []*pb.AccountsResponse_Account
}

func (w balanceWallet) Accounts(context.Context, *pb.AccountsRequest, ...grpc.CallOption) (*pb.AccountsResponse, error) {
	return &pb.AccountsResponse{Accounts: w.accounts}, nil
}

// withNextIndexes answers the wallet's live address counter per account name.
func withNextIndexes(t *testing.T, next map[string]uint32) {
	t.Helper()
	prev := nextReceiveIndex
	t.Cleanup(func() { nextReceiveIndex = prev })
	nextReceiveIndex = func(_ context.Context, name string) (uint32, error) {
		index, ok := next[name]
		if !ok {
			return 0, errors.New("no such account")
		}
		return index, nil
	}
}

// The file and the code of every account both carry the index of the address
// the wallet hands out next for that account. The key counts of the account
// listing lag behind it and are not what is sent.
func TestBuildDeviceBalanceCarriesTheNextIndex(t *testing.T) {
	onMainnet(t)
	withRates(t, false)
	prev := rpc.WalletGrpcClient
	t.Cleanup(func() { rpc.WalletGrpcClient = prev })
	rpc.WalletGrpcClient = balanceWallet{accounts: []*pb.AccountsResponse_Account{
		{AccountNumber: 1, AccountName: "savings", TotalBalance: 5, ExternalKeyCount: 7},
		{AccountNumber: 1<<31 - 1, AccountName: "imported", ExternalKeyCount: 9},
		{AccountNumber: 0, AccountName: "default", TotalBalance: 100000000, ExternalKeyCount: 1},
	}}
	withNextIndexes(t, map[string]uint32{"default": 4, "savings": 0})

	export, err := BuildDeviceBalance(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []uint32{4, 0}
	if len(export.Accounts) != len(want) {
		t.Fatalf("%d accounts exported", len(export.Accounts))
	}
	for i, a := range export.Accounts {
		if a.Number != uint32(i) || a.NextIndex != want[i] {
			t.Errorf("entry %d is account %d with index %d", i, a.Number, a.NextIndex)
		}
		file, err := base64.StdEncoding.DecodeString(a.BalanceB64)
		if err != nil {
			t.Fatal(err)
		}
		line := fmt.Sprintf("\nnext_index=%d\n", want[i])
		if !strings.Contains(string(file), line) {
			t.Errorf("account %d: the file lacks %q:\n%s", a.Number, line, file)
		}
		urType, payload, err := ur.Decode(a.BalanceUR)
		if err != nil || urType != dcrairgap.URBalance {
			t.Fatalf("account %d: code is %q (%v)", a.Number, urType, err)
		}
		if string(payload) != string(file) {
			t.Errorf("account %d: the code holds\n%s\nthe file\n%s", a.Number, payload, file)
		}
		b, err := dcrairgap.ParseBalance(payload)
		if err != nil || b.NextIndex == nil || *b.NextIndex != want[i] {
			t.Errorf("account %d: the code reads back as %+v (%v)", a.Number, b, err)
		}
	}
}

// Without the wallet's counter no balance is built: a guessed index would
// point the device at the wrong address.
func TestBuildDeviceBalanceNeedsTheNextIndex(t *testing.T) {
	onMainnet(t)
	withRates(t, false)
	prev := rpc.WalletGrpcClient
	t.Cleanup(func() { rpc.WalletGrpcClient = prev })
	rpc.WalletGrpcClient = balanceWallet{accounts: []*pb.AccountsResponse_Account{
		{AccountNumber: 0, AccountName: "default", ExternalKeyCount: 3},
	}}
	withNextIndexes(t, nil)
	if export, err := BuildDeviceBalance(context.Background()); err == nil {
		t.Fatalf("a balance was built without the counter: %+v", export)
	}
}
