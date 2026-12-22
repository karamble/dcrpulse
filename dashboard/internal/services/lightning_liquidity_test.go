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
	"time"

	"github.com/decred/dcrlnd/lnrpc"
	"google.golang.org/grpc"

	"dcrpulse/internal/types"
)

// The provider prices the channel itself, and nothing downstream bounds what it
// may ask: upstream's invoice check compares the invoice against the provider's
// own quoted rate, and outbound capacity only says what this node CAN pay. So
// the ceiling here is the only thing standing between a quoted rate and the
// wallet, and it has to hold when the approved figure is zero - which is what a
// free provider quotes.

func quote(feeAtoms int64) types.LiquidityEstimateResponse {
	return types.LiquidityEstimateResponse{ChanSizeAtoms: 1e8, EstimatedFeeAtoms: feeAtoms}
}

func TestApprovedFeeCeilingRefusesAQuoteAboveIt(t *testing.T) {
	// A provider that quoted nothing and then asks 5 DCR. Approving zero must
	// not read as approving anything.
	if err := ApprovedFeeCeiling(0)(context.Background(), quote(5e8)); err == nil {
		t.Fatal("a 5 DCR fee was accepted against a zero ceiling")
	}
	if err := ApprovedFeeCeiling(1e6)(context.Background(), quote(5e8)); err == nil {
		t.Fatal("a 5 DCR fee was accepted against a 0.01 DCR ceiling")
	}
}

// The naive fix - requiring a positive ceiling - would refuse a genuinely free
// channel, which is a real provider policy rather than a missing value.
func TestApprovedFeeCeilingAllowsAFreeChannel(t *testing.T) {
	if err := ApprovedFeeCeiling(0)(context.Background(), quote(0)); err != nil {
		t.Fatalf("a free channel was refused: %v", err)
	}
}

func TestApprovedFeeCeilingIsExact(t *testing.T) {
	if err := ApprovedFeeCeiling(1000)(context.Background(), quote(1000)); err != nil {
		t.Fatalf("a fee equal to the ceiling was refused: %v", err)
	}
	if err := ApprovedFeeCeiling(1000)(context.Background(), quote(1001)); err == nil {
		t.Fatal("a fee one atom over the ceiling was accepted")
	}
}

// Validation below the client check would answer "dcrlnd not available" and
// never name the real reason, so this runs with NO client: that is the state in
// which the two orderings give different answers.
func TestRequestLiquidityValidatesBeforeReachingDcrlnd(t *testing.T) {
	withLightning(t, nil)

	for _, tc := range []struct {
		name    string
		req     *types.RequestLiquidityRequest
		confirm LiquidityConfirmer
		want    string
	}{
		{"no channel size", &types.RequestLiquidityRequest{}, ApprovedFeeCeiling(0), "chanSizeAtoms must be positive"},
		{"negative channel size", &types.RequestLiquidityRequest{ChanSizeAtoms: -1}, ApprovedFeeCeiling(0), "chanSizeAtoms must be positive"},
		{"no confirmation", &types.RequestLiquidityRequest{ChanSizeAtoms: 1e8}, nil, "no fee confirmation supplied"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := RequestLiquidityChannel(context.Background(), tc.req, tc.confirm)
			if err == nil {
				t.Fatal("the request was accepted")
			}
			if err.Error() != tc.want {
				t.Fatalf("error = %q, want %q", err, tc.want)
			}
		})
	}
}

// A prompt nobody answers must abort the request rather than hold the payment
// open indefinitely.
func TestPromptLiquidityConfirmAbortsOnTimeout(t *testing.T) {
	withConfirmTimeout(t, 20*time.Millisecond)

	if err := PromptLiquidityConfirm(context.Background(), quote(1e6)); err == nil {
		t.Fatal("an unanswered prompt was treated as approval")
	}
	if p := PendingLiquidityConfirm(); p != nil {
		t.Fatalf("the timed-out prompt is still pending: %+v", p)
	}
}

func TestPromptLiquidityConfirmAbortsOnCancel(t *testing.T) {
	withConfirmTimeout(t, 5*time.Second)

	done := make(chan error, 1)
	go func() { done <- PromptLiquidityConfirm(context.Background(), quote(1e6)) }()

	id := awaitPrompt(t)
	if err := ResolveLiquidityConfirm(id, false); err != nil {
		t.Fatalf("ResolveLiquidityConfirm() = %v, want nil", err)
	}
	if err := <-done; err == nil {
		t.Fatal("a cancelled prompt was treated as approval")
	}
}

func TestPromptLiquidityConfirmProceedsOnApproval(t *testing.T) {
	withConfirmTimeout(t, 5*time.Second)

	done := make(chan error, 1)
	go func() { done <- PromptLiquidityConfirm(context.Background(), quote(1e6)) }()

	if err := ResolveLiquidityConfirm(awaitPrompt(t), true); err != nil {
		t.Fatalf("ResolveLiquidityConfirm() = %v, want nil", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("an approved prompt still refused: %v", err)
	}
}

// The id is what ties an answer to the request it was shown for; without it a
// click left over from an earlier dialog would approve a later payment.
func TestResolveLiquidityConfirmRejectsAnUnknownID(t *testing.T) {
	withConfirmTimeout(t, 5*time.Second)

	if err := ResolveLiquidityConfirm("deadbeef", true); err == nil {
		t.Fatal("an answer was accepted with no prompt pending")
	}

	done := make(chan error, 1)
	go func() { done <- PromptLiquidityConfirm(context.Background(), quote(1e6)) }()
	id := awaitPrompt(t)

	if err := ResolveLiquidityConfirm("deadbeef", true); err == nil {
		t.Fatal("a stale id approved the pending prompt")
	}
	if err := ResolveLiquidityConfirm(id, false); err != nil {
		t.Fatalf("ResolveLiquidityConfirm() = %v, want nil", err)
	}
	<-done
}

func TestPromptLiquidityConfirmRefusesASecondPrompt(t *testing.T) {
	withConfirmTimeout(t, 5*time.Second)

	done := make(chan error, 1)
	go func() { done <- PromptLiquidityConfirm(context.Background(), quote(1e6)) }()
	id := awaitPrompt(t)

	if err := PromptLiquidityConfirm(context.Background(), quote(2e6)); err == nil {
		t.Fatal("a second prompt was raised while one was pending")
	}
	// The refusal must not have disturbed the prompt already waiting.
	if p := PendingLiquidityConfirm(); p == nil || p.ID != id {
		t.Fatalf("the pending prompt changed: %+v", p)
	}
	if err := ResolveLiquidityConfirm(id, false); err != nil {
		t.Fatalf("ResolveLiquidityConfirm() = %v, want nil", err)
	}
	<-done
}

func withConfirmTimeout(t *testing.T, d time.Duration) {
	t.Helper()
	prev := liquidityConfirmTimeout
	liquidityConfirmTimeout = d
	t.Cleanup(func() {
		liquidityConfirmTimeout = prev
		clearPendingConfirm()
	})
}

// clearPendingConfirm drops whatever a failed test left behind, so one failure
// does not cascade into every later single-flight assertion.
func clearPendingConfirm() {
	liquidityConfirmMu.Lock()
	p := liquidityConfirmPending
	liquidityConfirmMu.Unlock()
	if p != nil {
		clearLiquidityConfirm(p.ev.ID)
	}
}

// awaitPrompt waits for the goroutine under test to register its prompt and
// returns its id.
func awaitPrompt(t *testing.T) string {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if p := PendingLiquidityConfirm(); p != nil {
			return p.ID
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("no prompt was ever raised")
	return ""
}

type stubLiquidityLN struct {
	lnrpc.LightningClient
	network string
}

func (s stubLiquidityLN) GetInfo(context.Context, *lnrpc.GetInfoRequest, ...grpc.CallOption) (*lnrpc.GetInfoResponse, error) {
	return &lnrpc.GetInfoResponse{
		Chains: []*lnrpc.Chain{{Chain: "decred", Network: s.network}},
	}, nil
}

func TestEstimateLiquidityBlocksRedirectSSRFAndValidatesSize(t *testing.T) {
	prevTor := liquidityTorEnabled
	liquidityTorEnabled = func() bool { return false }
	t.Cleanup(func() { liquidityTorEnabled = prevTor })

	t.Run("non-positive chanSizeAtoms rejected before dcrlnd", func(t *testing.T) {
		withLightning(t, nil)
		for _, badSize := range []int64{0, -100} {
			_, err := EstimateLiquidityChannel(context.Background(), &types.RequestLiquidityEstimateRequest{
				ChanSizeAtoms: badSize,
			})
			if err == nil || err.Error() != "chanSizeAtoms must be positive" {
				t.Fatalf("EstimateLiquidityChannel(size=%d) err = %v, want \"chanSizeAtoms must be positive\"", badSize, err)
			}
		}
	})

	t.Run("HTTP 302 redirect to internal service is refused and non-200 bodies stripped", func(t *testing.T) {
		var internalHits atomic.Int32
		internalSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			internalHits.Add(1)
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("SECRET_METADATA_TOKEN_12345"))
		}))
		t.Cleanup(internalSrv.Close)

		var direct500 atomic.Bool
		evilLP := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if direct500.Load() {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte("UPSTREAM_INTERNAL_BODY_LEAK"))
				return
			}
			http.Redirect(w, r, internalSrv.URL+"/latest/meta-data", http.StatusFound)
		}))
		t.Cleanup(evilLP.Close)

		certPEM := string(pem.EncodeToMemory(&pem.Block{
			Type:  "CERTIFICATE",
			Bytes: evilLP.Certificate().Raw,
		}))

		prevMainnet := liquidityDefaults["mainnet"]
		liquidityDefaults["mainnet"] = liquidityDefault{server: evilLP.URL, certPEM: certPEM}
		t.Cleanup(func() { liquidityDefaults["mainnet"] = prevMainnet })

		withLightning(t, stubLiquidityLN{network: "mainnet"})

		_, err := EstimateLiquidityChannel(context.Background(), &types.RequestLiquidityEstimateRequest{
			ChanSizeAtoms: 100_000_000,
			Server:        evilLP.URL,
			CertPEM:       certPEM,
		})
		if err == nil {
			t.Fatal("EstimateLiquidityChannel unexpectedly succeeded on redirecting LP")
		}
		if got := internalHits.Load(); got != 0 {
			t.Fatalf("LP 302 redirect reached internal server (%d hit(s)); err=%v", got, err)
		}
		if strings.Contains(err.Error(), "SECRET_METADATA_TOKEN_12345") {
			t.Fatalf("internal response body leaked in error: %v", err)
		}

		direct500.Store(true)
		_, err = EstimateLiquidityChannel(context.Background(), &types.RequestLiquidityEstimateRequest{
			ChanSizeAtoms: 100_000_000,
			Server:        evilLP.URL,
			CertPEM:       certPEM,
		})
		if err == nil || strings.Contains(err.Error(), "UPSTREAM_INTERNAL_BODY_LEAK") {
			t.Fatalf("upstream 500 body leaked in error: %v", err)
		}
	})

	t.Run("DNS rebinding to non-public IP at dial time is refused", func(t *testing.T) {
		var targetHits atomic.Int32
		rebindTarget := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			targetHits.Add(1)
			w.WriteHeader(http.StatusOK)
		}))
		t.Cleanup(rebindTarget.Close)

		_, port, err := net.SplitHostPort(strings.TrimPrefix(rebindTarget.URL, "https://"))
		if err != nil {
			t.Fatal(err)
		}
		var lookups atomic.Int32
		prevLookup := lpLookupIPAddr
		lpLookupIPAddr = func(_ context.Context, host string) ([]net.IPAddr, error) {
			if lookups.Add(1) == 1 {
				return []net.IPAddr{{IP: net.ParseIP("93.184.216.34")}}, nil
			}
			return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, nil
		}
		t.Cleanup(func() { lpLookupIPAddr = prevLookup })

		withLightning(t, stubLiquidityLN{network: "mainnet"})
		_, err = EstimateLiquidityChannel(context.Background(), &types.RequestLiquidityEstimateRequest{
			ChanSizeAtoms: 100_000_000,
			Server:        "https://rebind.example:" + port,
		})
		if err == nil || !strings.Contains(err.Error(), "non-public address") {
			t.Fatalf("DNS rebinding err = %v, want non-public address refusal", err)
		}
		if got := targetHits.Load(); got != 0 {
			t.Fatalf("DNS rebinding reached local target (%d hit(s))", got)
		}
	})
}
