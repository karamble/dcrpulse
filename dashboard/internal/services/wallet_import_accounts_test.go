// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"dcrpulse/internal/rpc"
	"dcrpulse/internal/types"

	pb "decred.org/dcrwallet/v5/rpc/walletrpc"
	"github.com/decred/dcrd/chaincfg/v3"
	"google.golang.org/grpc"
)

// importWallet is a watch-only wallet that takes account imports.
type importWallet struct {
	pb.WalletServiceClient
	accounts []types.AccountInfo
	xpubs    map[uint32]string
	// rpcCalls lists the JSON-RPC methods asked of the wallet.
	rpcCalls []string
	// failImport names an account whose import the wallet refuses.
	failImport string
	// indexes is what was recorded as the device index of an account number.
	indexes map[uint32]uint32
}

func (w *importWallet) Accounts(context.Context, *pb.AccountsRequest, ...grpc.CallOption) (*pb.AccountsResponse, error) {
	out := &pb.AccountsResponse{}
	for _, a := range w.accounts {
		out.Accounts = append(out.Accounts, &pb.AccountsResponse_Account{AccountName: a.AccountName, AccountNumber: a.AccountNumber})
	}
	return out, nil
}

func (w *importWallet) GetAccountExtendedPubKey(_ context.Context, in *pb.GetAccountExtendedPubKeyRequest, _ ...grpc.CallOption) (*pb.GetAccountExtendedPubKeyResponse, error) {
	if x, ok := w.xpubs[in.AccountNumber]; ok {
		return &pb.GetAccountExtendedPubKeyResponse{AccExtendedPubKey: x}, nil
	}
	return nil, errors.New("no key")
}

// useImportWallet makes w the active wallet of the test.
func useImportWallet(t *testing.T, w *importWallet) {
	t.Helper()
	onMainnet(t)
	w.indexes = map[uint32]uint32{}
	if w.xpubs == nil {
		w.xpubs = map[uint32]string{}
	}
	prevG, prevRaw, prevRec, prevList := rpc.WalletGrpcClient, walletRawRequest, recordXpubAccountIndex, listAccounts
	rpc.WalletGrpcClient = w
	walletRawRequest = func(_ context.Context, method string, params []json.RawMessage) (json.RawMessage, error) {
		w.rpcCalls = append(w.rpcCalls, method)
		if method != "importxpub" {
			return nil, errors.New("unexpected request " + method)
		}
		var name, xpub string
		if err := json.Unmarshal(params[0], &name); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(params[1], &xpub); err != nil {
			return nil, err
		}
		if name == w.failImport {
			return nil, errors.New("wallet says no")
		}
		number := importedXpubAccountBase + uint32(len(w.xpubs))
		w.accounts = append(w.accounts, types.AccountInfo{AccountName: name, AccountNumber: number})
		w.xpubs[number] = xpub
		return json.RawMessage("null"), nil
	}
	recordXpubAccountIndex = func(_ context.Context, acct, index uint32) error {
		w.indexes[acct] = index
		return nil
	}
	listAccounts = func(context.Context) ([]types.AccountInfo, error) { return w.accounts, nil }
	t.Cleanup(func() {
		rpc.WalletGrpcClient, walletRawRequest, recordXpubAccountIndex, listAccounts = prevG, prevRaw, prevRec, prevList
	})
}

// keystoneImports returns import requests for accounts 1 to 4 of the
// simulator's Keystone, as the wizard sends them after creating a wallet
// from account 0.
func keystoneImports(t *testing.T) (account0 string, further []types.ImportXpubRequest) {
	t.Helper()
	entries, _, err := parseAccountExport(airgapFixture(t, "keystone-accounts.ur"), chaincfg.MainNetParams())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries[1:] {
		index := e.Account
		further = append(further, types.ImportXpubRequest{Xpub: e.Dpub, AccountName: "account-" + string(rune('0'+e.Account)), AccountIndex: &index})
	}
	return entries[0].Dpub, further
}

func TestImportAccountsImportsEveryAccountInOneGo(t *testing.T) {
	account0, further := keystoneImports(t)
	w := &importWallet{
		accounts: []types.AccountInfo{{AccountName: "default", AccountNumber: 0}},
		xpubs:    map[uint32]string{0: account0},
	}
	useImportWallet(t, w)

	results, imported := ImportAccounts(context.Background(), further)
	if imported != 4 || len(results) != 4 {
		t.Fatalf("%d imported, %d results", imported, len(results))
	}
	for i, r := range results {
		if !r.Imported || r.Error != "" || r.AccountName != further[i].AccountName || *r.AccountIndex != uint32(i+1) {
			t.Errorf("result %d: %+v", i, r)
		}
	}
	// Four imports and nothing else: no discovery and no rescan per account.
	if got := strings.Join(w.rpcCalls, ","); got != "importxpub,importxpub,importxpub,importxpub" {
		t.Errorf("wallet requests: %s", got)
	}
	for i := range further {
		number := importedXpubAccountBase + 1 + uint32(i)
		if w.indexes[number] != uint32(i+1) || w.xpubs[number] != further[i].Xpub {
			t.Errorf("account %d: index %d recorded", i+1, w.indexes[number])
		}
	}
}

func TestImportAccountsGoesOnAfterARefusal(t *testing.T) {
	account0, further := keystoneImports(t)
	w := &importWallet{
		accounts:   []types.AccountInfo{{AccountName: "default", AccountNumber: 0}},
		xpubs:      map[uint32]string{0: account0},
		failImport: "account-3",
	}
	useImportWallet(t, w)

	zero := uint32(0)
	reqs := []types.ImportXpubRequest{
		further[0],
		{Xpub: further[0].Xpub, AccountName: "again", AccountIndex: further[0].AccountIndex},     // same key twice
		{Xpub: account0, AccountName: "first", AccountIndex: &zero},                              // the wallet's own key
		{Xpub: further[1].Xpub, AccountName: "account-1", AccountIndex: further[1].AccountIndex}, // name taken
		{Xpub: further[1].Xpub, AccountName: "mixed", AccountIndex: further[1].AccountIndex},     // reserved name
		{Xpub: "dpubNotAKey", AccountName: "broken"},
		further[2], // the wallet refuses this one
		further[3],
	}
	results, imported := ImportAccounts(context.Background(), reqs)
	if imported != 2 {
		t.Fatalf("%d imported, want 2", imported)
	}
	wantImported := []bool{true, false, false, false, false, false, false, true}
	wantError := []string{"", "already imported", "already imported", "name already exists", "reserved", "", "wallet says no", ""}
	for i, r := range results {
		if r.Imported != wantImported[i] {
			t.Errorf("result %d imported=%v: %+v", i, r.Imported, r)
		}
		if (r.Error == "") != (wantImported[i]) || !strings.Contains(r.Error, wantError[i]) {
			t.Errorf("result %d error %q, want it to contain %q", i, r.Error, wantError[i])
		}
	}
}

func TestImportXpubAccountWithoutAnIndexRecordsNone(t *testing.T) {
	_, further := keystoneImports(t)
	w := &importWallet{}
	useImportWallet(t, w)
	imported, err := ImportXpubAccount(context.Background(), "watched", further[0].Xpub, nil)
	if !imported || err != nil {
		t.Fatalf("imported=%v: %v", imported, err)
	}
	if len(w.indexes) != 0 {
		t.Errorf("an index was recorded: %v", w.indexes)
	}
	// An account that is in the wallet without its index says so.
	recordXpubAccountIndex = func(context.Context, uint32, uint32) error { return errors.New("no config") }
	index := uint32(2)
	imported, err = ImportXpubAccount(context.Background(), "second", further[1].Xpub, &index)
	if !imported || err == nil || !strings.Contains(err.Error(), "index was not recorded") {
		t.Errorf("imported=%v: %v", imported, err)
	}
}

func TestCheckXpubImportStatuses(t *testing.T) {
	account0, further := keystoneImports(t)
	w := &importWallet{
		accounts: []types.AccountInfo{{AccountName: "default", AccountNumber: 0}, {AccountName: "Savings", AccountNumber: 1}},
		xpubs:    map[uint32]string{0: account0},
	}
	useImportWallet(t, w)
	big := uint32(1) << 31
	key := further[0].Xpub
	cases := []struct {
		name   string
		req    types.ImportXpubRequest
		status int
	}{
		{"a key of no network", types.ImportXpubRequest{Xpub: "dpubNotAKey", AccountName: "a"}, http.StatusOK},
		{"no name", types.ImportXpubRequest{Xpub: key, AccountName: "  "}, http.StatusBadRequest},
		{"a long name", types.ImportXpubRequest{Xpub: key, AccountName: strings.Repeat("n", 51)}, http.StatusBadRequest},
		{"a hardened index", types.ImportXpubRequest{Xpub: key, AccountName: "a", AccountIndex: &big}, http.StatusBadRequest},
		{"a reserved name", types.ImportXpubRequest{Xpub: key, AccountName: "Imported"}, http.StatusBadRequest},
		{"a taken name", types.ImportXpubRequest{Xpub: key, AccountName: "savings"}, http.StatusConflict},
		{"a key in the wallet", types.ImportXpubRequest{Xpub: account0, AccountName: "a"}, http.StatusConflict},
	}
	for _, tc := range cases {
		_, refusal := CheckXpubImport(context.Background(), tc.req)
		if refusal == nil || refusal.Status != tc.status || refusal.Message == "" {
			t.Errorf("%s: %+v, want status %d", tc.name, refusal, tc.status)
		}
	}
	name, refusal := CheckXpubImport(context.Background(), types.ImportXpubRequest{Xpub: " " + key + "\n", AccountName: " spending "})
	if refusal != nil || name != "spending" {
		t.Errorf("a good import: %q, %+v", name, refusal)
	}
	listAccounts = func(context.Context) ([]types.AccountInfo, error) { return nil, errors.New("down") }
	if _, refusal := CheckXpubImport(context.Background(), types.ImportXpubRequest{Xpub: key, AccountName: "a"}); refusal == nil || refusal.Status != http.StatusBadGateway {
		t.Errorf("accounts not listed: %+v", refusal)
	}
}
