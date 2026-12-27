// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package handlers

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	pb "decred.org/dcrwallet/v5/rpc/walletrpc"
	"github.com/decred/dcrd/chaincfg/chainhash"
	"github.com/decred/dcrd/wire"
	"google.golang.org/grpc"

	"dcrpulse/internal/rpc"
)

// rejectingWallet refuses every publish with dcrd's duplicate-inputs rejection.
type rejectingWallet struct {
	pb.WalletServiceClient
}

func (rejectingWallet) PublishTransaction(context.Context, *pb.PublishTransactionRequest, ...grpc.CallOption) (*pb.PublishTransactionResponse, error) {
	return nil, errors.New("rpc error: code = Unknown desc = transaction contains duplicate inputs")
}

// MSIG-17: dcrwallet already treats a genuinely known transaction as success,
// so a rejection that mentions "duplicate" must reach the user as a rejection.
func TestBroadcastReportsARejectionMentioningDuplicates(t *testing.T) {
	prev := rpc.WalletGrpcClient
	rpc.WalletGrpcClient = rejectingWallet{}
	t.Cleanup(func() { rpc.WalletGrpcClient = prev })

	tx := wire.NewMsgTx()
	tx.AddTxIn(wire.NewTxIn(wire.NewOutPoint(&chainhash.Hash{1}, 0, 0), 1e8, []byte{0x51}))
	tx.AddTxOut(wire.NewTxOut(5e7, []byte{0x51}))
	raw, err := tx.Bytes()
	if err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	BroadcastSignedTransactionHandler(rec, httptest.NewRequest(http.MethodPost, "/api/wallet/broadcast-signed",
		strings.NewReader(`{"signedTx":"`+hex.EncodeToString(raw)+`"}`)))
	if rec.Code == http.StatusOK || !strings.Contains(rec.Body.String(), "duplicate inputs") {
		t.Fatalf("got %d %q, want the rejection passed through", rec.Code, rec.Body.String())
	}
}

// publishingWallet records what it was asked to publish.
type publishingWallet struct {
	pb.WalletServiceClient
	published [][]byte
}

func (w *publishingWallet) PublishTransaction(_ context.Context, in *pb.PublishTransactionRequest, _ ...grpc.CallOption) (*pb.PublishTransactionResponse, error) {
	w.published = append(w.published, in.SignedTransaction)
	return &pb.PublishTransactionResponse{TransactionHash: make([]byte, chainhash.HashSize)}, nil
}

func airgapFile(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "airgap", name))
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b)
}

// A signed transaction sent with its sign request is published only when it
// is the transaction that request asked for.
func TestBroadcastChecksTheSignRequest(t *testing.T) {
	prev := rpc.WalletGrpcClient
	wallet := &publishingWallet{}
	rpc.WalletGrpcClient = wallet
	t.Cleanup(func() { rpc.WalletGrpcClient = prev })

	post := func(request string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		body := `{"signedTxB64":"` + airgapFile(t, "signed.dcrtx") + `","signRequestB64":"` + request + `"}`
		BroadcastSignedTransactionHandler(rec, httptest.NewRequest(http.MethodPost, "/api/wallet/broadcast-signed-transaction",
			strings.NewReader(body)))
		return rec
	}

	if rec := post(airgapFile(t, "send.dcrtx")); rec.Code != http.StatusBadRequest || len(wallet.published) != 0 {
		t.Fatalf("transaction of another request: got %d %q, published %d", rec.Code, rec.Body.String(), len(wallet.published))
	}
	if rec := post("AAAA"); rec.Code != http.StatusBadRequest || len(wallet.published) != 0 {
		t.Fatalf("unreadable request: got %d, published %d", rec.Code, len(wallet.published))
	}
	if rec := post(airgapFile(t, "request.dcrtx")); rec.Code != http.StatusOK || len(wallet.published) != 1 {
		t.Fatalf("matching request: got %d %q, published %d", rec.Code, rec.Body.String(), len(wallet.published))
	}
	if rec := post(""); rec.Code != http.StatusOK || len(wallet.published) != 2 {
		t.Fatalf("without a request: got %d, published %d", rec.Code, len(wallet.published))
	}
}
