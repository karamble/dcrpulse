// Copyright (c) 2026 The Decred developers
// Use of this source code is governed by an ISC license.
package handlers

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

	"dcrpulse/internal/middleware"
	"dcrpulse/internal/rpc"
	"dcrpulse/internal/services"
	"github.com/decred/dcrd/rpcclient/v8"
)

// treasuryAllowanceRun numbers the allowance names a test takes: a bucket lives by name
// for the whole process, so a repeated run needs a name of its own.
var treasuryAllowanceRun atomic.Int64

func TestTreasuryScanHTTPValidatesTheRequest(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var req struct {
			ID     json.RawMessage
			Method string
		}
		json.NewDecoder(r.Body).Decode(&req)
		if req.Method != "getblockcount" {
			t.Errorf("unexpected block work: %s", req.Method)
		}
		json.NewEncoder(w).Encode(map[string]any{"id": req.ID, "result": 600000, "error": nil})
	}))
	defer srv.Close()
	c, err := rpcclient.New(&rpcclient.ConnConfig{Host: strings.TrimPrefix(srv.URL, "http://"), User: "u", Pass: "p", HTTPPostMode: true, DisableTLS: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Shutdown()
	old := rpc.DcrdClient
	rpc.DcrdClient = c
	defer func() { rpc.DcrdClient = old }()
	oldPayments, oldFlows := middleware.TreasuryScanPayments, middleware.TreasuryScanFlows
	middleware.TreasuryScanPayments = middleware.Allowance{Name: t.Name() + "-payments", Every: time.Minute, Burst: 100}
	middleware.TreasuryScanFlows = middleware.Allowance{Name: t.Name() + "-flows", Every: time.Minute, Burst: 100}
	defer func() { middleware.TreasuryScanPayments, middleware.TreasuryScanFlows = oldPayments, oldFlows }()

	for _, tc := range []struct {
		body   string
		status int
		rpc    bool
		reason string
	}{
		{`{"kind":"payments","paymentsFrom":9223372036854775807}`, 400, true, "exceeds current chain tip"},
		{`{"kind":"payments","paymentsFrom":600002}`, 400, true, "exceeds current chain tip"},
		{`{"kind":"flows","paymentsFrom":600001,"flowsFrom":600002}`, 400, true, "exceeds current chain tip"},
		{`{"kind":"flows","flowsFrom":9223372036854775807}`, 400, true, "exceeds current chain tip"},
		{`{"kind":"payments","paymentsFrom":600001}`, 200, true, `"upToDate":true`},
		{`{"kind":"flows","paymentsFrom":600001,"flowsFrom":600001}`, 200, true, `"upToDate":true`},
		{``, 400, false, "kind must be"}, {`{}`, 400, false, "kind must be"}, {`{"kind":"all"}`, 400, false, "kind must be"},
		{`{"kind":"payments","paymentsFrom":9223372036854775808}`, 400, false, "invalid scan request"},
		{`{"kind":"payments","paymentsFrom":"552448"}`, 400, false, "invalid scan request"},
		{`{"kind":7}`, 400, false, "invalid scan request"}, {`{"kind":"flows","flowsFrom":1.5}`, 400, false, "invalid scan request"},
		{`{`, 400, false, "invalid scan request"}, {`[]`, 400, false, "invalid scan request"},
		{`{} {}`, 400, false, "invalid scan request"},
	} {
		t.Run(tc.body, func(t *testing.T) {
			before := calls.Load()
			w := httptest.NewRecorder()
			TriggerTSpendScanHandler(w, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tc.body)))
			if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.reason) {
				t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
			}
			if gotRPC := calls.Load() > before; gotRPC != tc.rpc {
				t.Fatalf("RPC=%v want %v", gotRPC, tc.rpc)
			}
		})
	}
	p, _ := services.GetScanProgress()
	if p.IsScanning {
		t.Fatal("invalid HTTP request launched scan")
	}
}

func TestTreasuryScanHTTPKeepsAnAllowancePerKind(t *testing.T) {
	oldPayments, oldFlows := middleware.TreasuryScanPayments, middleware.TreasuryScanFlows
	middleware.TreasuryScanPayments = middleware.Allowance{Name: fmt.Sprintf("%s-%d-payments", t.Name(), treasuryAllowanceRun.Add(1)), Every: time.Hour, Burst: 1}
	middleware.TreasuryScanFlows = middleware.Allowance{Name: fmt.Sprintf("%s-%d-flows", t.Name(), treasuryAllowanceRun.Load()), Every: time.Hour, Burst: 1}
	defer func() { middleware.TreasuryScanPayments, middleware.TreasuryScanFlows = oldPayments, oldFlows }()
	old := rpc.DcrdClient
	rpc.DcrdClient = nil
	defer func() { rpc.DcrdClient = old }()

	post := func(kind string) int {
		w := httptest.NewRecorder()
		TriggerTSpendScanHandler(w, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"kind":"`+kind+`"}`)))
		return w.Code
	}
	// Without dcrd the start fails after the allowance is spent.
	if got := post("payments"); got != http.StatusInternalServerError {
		t.Fatalf("first payments start answered %d", got)
	}
	if got := post("payments"); got != http.StatusTooManyRequests {
		t.Fatalf("second payments start answered %d", got)
	}
	if got := post("flows"); got != http.StatusInternalServerError {
		t.Fatalf("a payments refusal held up the flows: %d", got)
	}
}

func TestTreasuryRunwayRejectsABadSpend(t *testing.T) {
	for _, q := range []string{"", "monthlySpendAtoms=0", "monthlySpendAtoms=-5", "monthlySpendAtoms=abc", "monthlySpendAtoms=2100000000000001"} {
		rec := httptest.NewRecorder()
		GetTreasuryRunwayHandler(rec, httptest.NewRequest(http.MethodGet, "/api/treasury/runway?"+q, nil))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%q: status %d", q, rec.Code)
		}
	}
}

func TestExplorerAndTreasuryReadsCancelWithRequest(t *testing.T) {
	// A slow daemon RPC that blocks until the caller cancels or the test ends.
	unblock := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-unblock:
		}
	}))
	t.Cleanup(func() {
		close(unblock)
		srv.Close()
	})

	c, err := rpcclient.New(&rpcclient.ConnConfig{
		Host:         strings.TrimPrefix(srv.URL, "http://"),
		User:         "u",
		Pass:         "p",
		HTTPPostMode: true,
		DisableTLS:   true,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Shutdown)
	old := rpc.DcrdClient
	rpc.DcrdClient = c
	t.Cleanup(func() { rpc.DcrdClient = old })

	cases := []struct {
		name    string
		url     string
		handler http.HandlerFunc
	}{
		{"explorer mempool", "/api/explorer/mempool", GetMempoolTransactionsHandler},
		{"explorer search", "/api/explorer/search?q=100", SearchHandler},
		{"treasury spend limit", "/api/treasury/spend-limit", GetTreasurySpendLimitHandler},
		{"treasury outlook", "/api/treasury/outlook", GetTreasuryOutlookHandler},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			req := httptest.NewRequest(http.MethodGet, tc.url, nil).WithContext(ctx)
			rec := httptest.NewRecorder()

			done := make(chan struct{})
			go func() {
				defer close(done)
				tc.handler(rec, req)
			}()

			time.Sleep(30 * time.Millisecond)
			cancel()

			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Fatalf("%s did not stop when request context was canceled", tc.name)
			}
		})
	}
}
