// Copyright (c) 2026 The Decred developers
// Use of this source code is governed by an ISC license.
package handlers

import (
	"encoding/json"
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
	middleware.TreasuryScanPayments = middleware.Allowance{Name: t.Name() + "-payments", Every: time.Hour, Burst: 1}
	middleware.TreasuryScanFlows = middleware.Allowance{Name: t.Name() + "-flows", Every: time.Hour, Burst: 1}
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
