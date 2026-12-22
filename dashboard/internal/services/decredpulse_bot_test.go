// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"context"
	"crypto/sha256"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// The solver must stop at its caller's deadline instead of grinding the
// iteration cap out - the cap alone costs over a minute of CPU.
func TestSolvePoWStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()

	start := time.Now()
	_, err := solvePoW(ctx, "nonce", powMaxBits)
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("a cancelled solve reported success")
	}
	if ctx.Err() == nil || err.Error() != ctx.Err().Error() {
		t.Fatalf("solve returned %v, want the context's error", err)
	}
	if elapsed > time.Second {
		t.Fatalf("solve ran %s after cancellation, want a prompt stop", elapsed)
	}
}

// A challenge above the ceiling is refused before any hashing: expected work
// is 2^bits, so it could not finish inside the deadline or the cap anyway.
func TestSolvePoWRefusesUnreasonableBits(t *testing.T) {
	start := time.Now()
	_, err := solvePoW(context.Background(), "nonce", powMaxBits+1)
	if err == nil {
		t.Fatal("an unsolvable challenge was accepted")
	}
	if time.Since(start) > 10*time.Millisecond {
		t.Fatal("the refusal iterated instead of returning immediately")
	}
}

// The happy path still solves, and the solution verifies the same way the
// brulse bot checks it.
func TestSolvePoWSolves(t *testing.T) {
	sol, err := solvePoW(context.Background(), "nonce", 8)
	if err != nil {
		t.Fatalf("solve: %v", err)
	}
	sum := sha256.Sum256([]byte("nonce:" + sol))
	if leadingZeroBits(sum[:]) < 8 {
		t.Fatalf("solution %q does not meet the difficulty", sol)
	}
}

func TestValidateAndProbeDecredPulseBotURLBlocksSSRFRedirectsAndBodyEcho(t *testing.T) {
	bad := []string{
		"http://brulse.decredcommunity.org",
		"https://brulse.decredcommunity.org/custom#",
		"https://brulse.decredcommunity.org/custom?x=1",
		"https://user:pass@brulse.decredcommunity.org",
		"https://localhost:8080",
		"https://127.0.0.1:8080",
		"https://169.254.169.254/latest/meta-data",
		"https://10.0.0.5:8080",
		"https://[::1]:8080",
	}
	for _, raw := range bad {
		if _, err := ValidateDecredPulseBotURL(raw, false); err == nil {
			t.Errorf("ValidateDecredPulseBotURL(%q, false) succeeded, want error", raw)
		}
	}
	for _, okURL := range []string{
		"https://brulse.decredcommunity.org",
		"https://brulse.decredcommunity.org/api/",
		"http://abcdefghij234567.onion",
	} {
		if _, err := ValidateDecredPulseBotURL(okURL, false); err != nil {
			t.Errorf("ValidateDecredPulseBotURL(%q, false) = %v, want nil", okURL, err)
		}
	}
	if _, err := ValidateDecredPulseBotURL("http://127.0.0.1:8085", true); err != nil {
		t.Errorf("allowLocal BRULSE_API_URL loopback rejected: %v", err)
	}
	if _, err := ValidateDecredPulseBotURL("http://127.0.0.1:8085/custom#", true); err == nil {
		t.Error("allowLocal BRULSE_API_URL accepted fragment smuggling")
	}

	prevClient := externalHTTPClient
	t.Cleanup(func() { externalHTTPClient = prevClient })

	// 3xx redirects are refused even from a valid public HTTPS origin.
	externalHTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		h := make(http.Header)
		h.Set("Location", "http://169.254.169.254/latest/meta-data")
		return &http.Response{StatusCode: http.StatusFound, Header: h, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}
	if err := CheckDecredPulseBotHealth(context.Background(), "https://bot.example"); err == nil || !strings.Contains(err.Error(), "redirects are not allowed") {
		t.Fatalf("redirect probe err = %v, want redirect refusal", err)
	}

	// Non-200 responses must never echo upstream response bodies.
	externalHTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusInternalServerError,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader("TOP_SECRET_UPSTREAM_BODY")),
		}, nil
	})}
	err := CheckDecredPulseBotHealth(context.Background(), "https://bot.example")
	if err == nil {
		t.Fatal("expected error on HTTP 500")
	}
	if strings.Contains(err.Error(), "TOP_SECRET_UPSTREAM_BODY") {
		t.Fatalf("error echoed upstream response body: %v", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

