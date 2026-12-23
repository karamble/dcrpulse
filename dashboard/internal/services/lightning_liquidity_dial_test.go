// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"context"
	"encoding/pem"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"dcrpulse/internal/types"

	lpclient "github.com/decred/dcrlnlpd/client"
)

func certPEMOf(srv *httptest.Server) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
}

// Simnet providers run on localhost, so only there the client dials on its own.
func TestLiquidityDialerByNetwork(t *testing.T) {
	if liquidityDialer("simnet") != nil {
		t.Fatal("simnet got a dial function")
	}
	for _, network := range []string{"mainnet", "testnet3", ""} {
		dial := liquidityDialer(network)
		if dial == nil {
			t.Fatalf("%q got no dial function", network)
		}
		if c, err := dial(context.Background(), "tcp", "127.0.0.1:9"); err == nil {
			c.Close()
			t.Fatalf("%q: a local address was dialed", network)
		}
	}
}

// A provider on this machine is not reached, whatever certificate it shows.
func TestLiquidityClientReachesNoLocalProvider(t *testing.T) {
	var hits atomic.Int64
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer srv.Close()

	c, err := lpclient.New(lpclient.Config{Address: srv.URL, Certificates: certPEMOf(srv), Dialer: liquidityDialer("mainnet")})
	if err != nil {
		t.Fatal(err)
	}
	err = c.RequestChannel(context.Background(), 1e8)
	if err == nil || !strings.Contains(err.Error(), "non-public") {
		t.Fatalf("request to a local provider: %v, want a non-public refusal", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("the local provider saw %d request(s)", hits.Load())
	}
}

// The client follows redirects, and the connection a redirect opens comes
// through the same dial function: one that points at this machine is refused.
func TestLiquidityRedirectToALocalAddressIsNotReached(t *testing.T) {
	var innerHits, outerHits atomic.Int64
	inner := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { innerHits.Add(1) }))
	defer inner.Close()
	outer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		outerHits.Add(1)
		http.Redirect(w, r, inner.URL+"/api/v1/policy", http.StatusTemporaryRedirect)
	}))
	defer outer.Close()

	// example.com stands for a public provider and is routed to the outer
	// server; every other address takes the real dial function.
	public := liquidityDialer("mainnet")
	dial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr == "example.com:443" {
			return (&net.Dialer{}).DialContext(ctx, network, outer.Listener.Addr().String())
		}
		return public(ctx, network, addr)
	}
	c, err := lpclient.New(lpclient.Config{Address: "https://example.com", Certificates: certPEMOf(outer), Dialer: dial})
	if err != nil {
		t.Fatal(err)
	}
	err = c.RequestChannel(context.Background(), 1e8)
	if err == nil || !strings.Contains(err.Error(), "non-public") {
		t.Fatalf("redirected request: %v, want a non-public refusal", err)
	}
	if outerHits.Load() != 1 || innerHits.Load() != 0 {
		t.Fatalf("outer saw %d request(s), inner %d; want 1 and 0", outerHits.Load(), innerHits.Load())
	}
}

// A size of zero or less is refused before anything else, also for an
// estimate.
func TestEstimateLiquidityRefusesANonPositiveSize(t *testing.T) {
	withLightning(t, nil)
	for _, size := range []int64{0, -1} {
		_, err := EstimateLiquidityChannel(context.Background(), &types.RequestLiquidityEstimateRequest{ChanSizeAtoms: size})
		if err == nil || err.Error() != "chanSizeAtoms must be positive" {
			t.Fatalf("size %d: %v", size, err)
		}
	}
}
