// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"dcrpulse/internal/rpc"

	"github.com/decred/dcrd/rpcclient/v8"
)

// FetchWalletStatus folds every RPC failure into a "no_wallet" status rather
// than an error, so an assertion on its result proves nothing about whether an
// RPC was attempted: a wrong port and a cancelled context look the same. These
// tests watch the wire instead - a JSON-RPC server that counts what arrives.

// walletRPCServer installs rpc.WalletClient pointed at a JSON-RPC server whose
// every request runs reply, and returns the request counter.
func walletRPCServer(t *testing.T, reply func(w http.ResponseWriter, id json.RawMessage)) *atomic.Int32 {
	t.Helper()
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		var req struct {
			ID json.RawMessage `json:"id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		reply(w, req.ID)
	}))
	t.Cleanup(srv.Close)
	c, err := rpcclient.New(&rpcclient.ConnConfig{
		Host: strings.TrimPrefix(srv.URL, "http://"), User: "u", Pass: "p",
		HTTPPostMode: true, DisableTLS: true,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Shutdown)
	withWalletClient(t, c)
	return &n
}

func rpcError(w http.ResponseWriter, id json.RawMessage) {
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"result":null,"error":{"code":-1,"message":"test"},"id":%s}`, id)
}

// A caller that has already given up must not cost the wallet an RPC.
func TestFetchWalletStatusHonoursTheCallersContext(t *testing.T) {
	withDcrdClient(t, nil)
	calls := walletRPCServer(t, rpcError)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	if _, err := FetchWalletStatus(ctx); err != nil {
		t.Fatalf("FetchWalletStatus() = %v; it folds failures into the status, so this should be nil", err)
	}
	if took := time.Since(start); took > time.Second {
		t.Fatalf("a cancelled context still took %v", took)
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("%d RPC(s) reached the wallet on a context that was already cancelled", got)
	}
}

// Nothing above FetchWalletStatus carries a deadline, so it has to keep one of
// its own even now that it honours the caller's context.
func TestFetchWalletStatusKeepsItsOwnCeiling(t *testing.T) {
	withDcrdClient(t, nil)
	release := make(chan struct{})
	walletRPCServer(t, func(w http.ResponseWriter, id json.RawMessage) {
		<-release
		rpcError(w, id)
	})
	// Registered after the server, so it runs before srv.Close (cleanups are
	// LIFO); otherwise Close waits forever on the handler parked above.
	t.Cleanup(func() { close(release) })

	prev := walletStatusTimeout
	walletStatusTimeout = 50 * time.Millisecond
	t.Cleanup(func() { walletStatusTimeout = prev })

	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = FetchWalletStatus(context.Background()) // no deadline of its own
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("FetchWalletStatus ran past its ceiling on a context with no deadline")
	}
}

// A dashboard fetch cut short by its deadline still returns a struct - with
// zeroed balances and an empty account list - and every inner fetch reports
// nil, because they treat "gave up" as "found nothing". The caller must be told
// the difference, or those zeros get rendered as the wallet's balance.
func TestDashboardDataReportsACutShortFetch(t *testing.T) {
	withDcrdClient(t, nil)
	walletRPCServer(t, rpcError)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	data, err := FetchWalletDashboardData(ctx)
	if data == nil {
		t.Fatal("no data returned at all; the partial struct is still expected")
	}
	if err != context.Canceled {
		t.Fatalf("err = %v, want context.Canceled so the caller can refuse to show zeros", err)
	}
	if data.Accounts == nil {
		t.Fatal("Accounts is nil; the JSON would say null instead of []")
	}
}

// Against a dcrd link, dcrwallet's getinfo puts dcrd's version in "version"
// and its own in "walletversion"; the status must show the wallet's own.
func TestFetchWalletStatusShowsTheWalletsOwnVersion(t *testing.T) {
	withDcrdClient(t, nil)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method string          `json:"method"`
			ID     json.RawMessage `json:"id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Method != "getinfo" {
			rpcError(w, req.ID)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"result":{"version":2020000,"walletversion":2010700},"error":null,"id":%s}`, req.ID)
	}))
	t.Cleanup(srv.Close)
	c, err := rpcclient.New(&rpcclient.ConnConfig{
		Host: strings.TrimPrefix(srv.URL, "http://"), User: "u", Pass: "p",
		HTTPPostMode: true, DisableTLS: true,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Shutdown)
	withWalletClient(t, c)

	st, err := FetchWalletStatus(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st.Version != "v2.1.7" {
		t.Fatalf("Version = %q, want the wallet's own v2.1.7", st.Version)
	}
}

func TestWalletCallsDoNotPanicWhenClientsNil(t *testing.T) {
	withDcrdClient(t, nil)
	withWalletClient(t, nil)
	prevGrpc := rpc.WalletGrpcClient
	rpc.WalletGrpcClient = nil
	t.Cleanup(func() { rpc.WalletGrpcClient = prevGrpc })

	ctx := context.Background()

	st, err := FetchWalletStatus(ctx)
	if err != nil {
		t.Fatalf("FetchWalletStatus err = %v, want nil", err)
	}
	if st == nil || st.Status != "no_wallet" {
		t.Fatalf("FetchWalletStatus = %+v, want Status=no_wallet", st)
	}

	dash, err := FetchWalletDashboardData(ctx)
	if err != nil {
		t.Fatalf("FetchWalletDashboardData err = %v, want nil", err)
	}
	if dash == nil || dash.WalletStatus.Status != "no_wallet" {
		t.Fatalf("FetchWalletDashboardData = %+v, want Status=no_wallet", dash)
	}

	if _, err := FetchWalletStakingInfo(ctx); err == nil {
		t.Fatal("FetchWalletStakingInfo expected error when rpc.WalletClient is nil")
	}

	if _, err := ListTransactions(ctx, 10, 0); err == nil {
		t.Fatal("ListTransactions expected error when rpc.WalletClient is nil")
	}

	if _, err := unlockAllAccountsForSpend(ctx, []byte("pass")); err == nil {
		t.Fatal("unlockAllAccountsForSpend expected error when rpc.WalletGrpcClient is nil")
	}
}

func TestFetchAllAccountsPropagatesRPCErrors(t *testing.T) {
	ctx := context.Background()

	t.Run("jsonrpc_failure_fails_closed", func(t *testing.T) {
		withDcrdClient(t, nil)
		walletRPCServer(t, rpcError)

		if accts, err := FetchAllAccounts(ctx); err == nil {
			t.Fatalf("FetchAllAccounts returned err=nil, accts=%+v on JSON-RPC failure", accts)
		}
		if names, err := ClaimableReservedNames(ctx); err == nil {
			t.Fatalf("ClaimableReservedNames returned err=nil, names=%v on JSON-RPC failure", names)
		}
		if _, _, err := SetupPrivacyAccounts(ctx, []byte("pass")); err == nil {
			t.Fatal("SetupPrivacyAccounts returned err=nil on JSON-RPC failure")
		}
	})

	t.Run("grpc_accounts_unavailable_does_not_return_zero_account_numbers", func(t *testing.T) {
		withDcrdClient(t, nil)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				Method string          `json:"method"`
				ID     json.RawMessage `json:"id"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.Method != "getbalance" {
				rpcError(w, req.ID)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"result":{"balances":[{"accountname":"default","total":1},{"accountname":"trezor","total":2}],"blockhash":"00"},"error":null,"id":%s}`, req.ID)
		}))
		t.Cleanup(srv.Close)
		c, err := rpcclient.New(&rpcclient.ConnConfig{
			Host: strings.TrimPrefix(srv.URL, "http://"), User: "u", Pass: "p",
			HTTPPostMode: true, DisableTLS: true,
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(c.Shutdown)
		withWalletClient(t, c)

		prevGrpc := rpc.WalletGrpcClient
		rpc.WalletGrpcClient = nil
		t.Cleanup(func() { rpc.WalletGrpcClient = prevGrpc })

		if accts, err := FetchAllAccounts(ctx); err == nil {
			t.Fatalf("FetchAllAccounts returned err=nil with zeroed AccountNumbers when gRPC unavailable: %+v", accts)
		}
	})
}


