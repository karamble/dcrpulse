// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package handlers

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	pb "decred.org/dcrwallet/v5/rpc/walletrpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"dcrpulse/internal/rpc"
	"dcrpulse/internal/services"
)

// readyWallet only has to exist; the seams stand in for the wallet calls.
type readyWallet struct{ pb.WalletServiceClient }

func withReadyWallet(t *testing.T) {
	t.Helper()
	prev := rpc.WalletGrpcClient
	rpc.WalletGrpcClient = readyWallet{}
	t.Cleanup(func() { rpc.WalletGrpcClient = prev })
}

type signCall struct {
	address, message string
	passphrase       []byte
}

func stubSign(t *testing.T, sig string, err error) *signCall {
	t.Helper()
	call := &signCall{}
	prev := signAddressMessage
	signAddressMessage = func(_ context.Context, address, message string, passphrase []byte) (string, error) {
		call.address, call.message, call.passphrase = address, message, passphrase
		return sig, err
	}
	t.Cleanup(func() { signAddressMessage = prev })
	return call
}

func postSign(body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	SignMessageHandler(rec, httptest.NewRequest(http.MethodPost, "/api/wallet/sign-message", strings.NewReader(body)))
	return rec
}

func TestSignMessageSignsTheExactMessage(t *testing.T) {
	withReadyWallet(t)
	call := stubSign(t, "c2ln", nil)

	rec := postSign(`{"address":" DsOwn ","message":" hello \n","passphrase":"hunter2"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), `"signature":"c2ln"`) {
		t.Errorf("body %s, want the signature", rec.Body)
	}
	if call.address != "DsOwn" {
		t.Errorf("address %q, want it trimmed", call.address)
	}
	if call.message != " hello \n" {
		t.Errorf("message %q, want it exactly as sent", call.message)
	}
}

func TestSignMessageWipesThePassphrase(t *testing.T) {
	withReadyWallet(t)
	call := stubSign(t, "c2ln", nil)

	postSign(`{"address":"DsOwn","message":"hello","passphrase":"hunter2"}`)
	if len(call.passphrase) != len("hunter2") || !bytes.Equal(call.passphrase, make([]byte, len(call.passphrase))) {
		t.Errorf("passphrase left as %q after the request", call.passphrase)
	}
}

func TestSignMessageAnswersEachRefusal(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"wrong passphrase", services.ErrWrongPassphrase, http.StatusUnauthorized},
		{"not owned", services.ErrAddressNotOwned, http.StatusBadRequest},
		{"invalid", services.ErrInvalidAddress, http.StatusBadRequest},
		{"watch-only account", services.ErrAddressWatchOnly, http.StatusBadRequest},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			withReadyWallet(t)
			stubSign(t, "", c.err)
			if rec := postSign(`{"address":"DsAny","message":"hello","passphrase":"hunter2"}`); rec.Code != c.want {
				t.Errorf("status %d, want %d (%s)", rec.Code, c.want, rec.Body)
			}
		})
	}
}

func TestSignMessageNeedsAPassphrase(t *testing.T) {
	withReadyWallet(t)
	call := stubSign(t, "c2ln", nil)
	if rec := postSign(`{"address":"DsOwn","message":"hello"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("status %d, want 400 without a passphrase", rec.Code)
	}
	if call.address != "" {
		t.Error("signed without a passphrase")
	}
}

func stubVerify(t *testing.T, valid bool, err error) {
	t.Helper()
	prev := verifyAddressMessage
	verifyAddressMessage = func(context.Context, string, string, string) (bool, error) { return valid, err }
	t.Cleanup(func() { verifyAddressMessage = prev })
}

func postVerify(body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	VerifyMessageHandler(rec, httptest.NewRequest(http.MethodPost, "/api/wallet/verify-message", strings.NewReader(body)))
	return rec
}

func TestVerifyMessageAnswers(t *testing.T) {
	const body = `{"address":"DsAny","message":"hello","signature":"3q2+7w=="}`
	cases := []struct {
		name     string
		valid    bool
		err      error
		want     int
		wantBody string
	}{
		{"valid", true, nil, http.StatusOK, `"valid":true`},
		{"invalid", false, nil, http.StatusOK, `"valid":false`},
		{"bad encoding", false, services.ErrBadSignatureEncoding, http.StatusBadRequest, "base64"},
		{"bad address", false, status.Error(codes.InvalidArgument, "invalid address"), http.StatusBadRequest, "invalid address"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			withReadyWallet(t)
			stubVerify(t, c.valid, c.err)
			rec := postVerify(body)
			if rec.Code != c.want || !strings.Contains(rec.Body.String(), c.wantBody) {
				t.Errorf("got %d %q, want %d containing %q", rec.Code, rec.Body, c.want, c.wantBody)
			}
		})
	}
}
