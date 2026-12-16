// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package handlers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func serveGuarded(t *testing.T, off bool, path string) (*httptest.ResponseRecorder, bool) {
	t.Helper()
	prev := dcrdOff
	dcrdOff = func() bool { return off }
	t.Cleanup(func() { dcrdOff = prev })
	reached := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reached = true })
	rec := httptest.NewRecorder()
	RequireFullNode(next).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec, reached
}

func TestNodeRoutesSayTheyNeedTheFullNodeInSPV(t *testing.T) {
	for _, path := range []string{
		"/api/dashboard",
		"/api/explorer/search",
		"/api/treasury/info",
		"/api/wallet/privacy/mixpool",
		"/api/wallet/privacy/mixpool/history",
		"/api/wallet/governance/agendas/treasury/votes",
	} {
		rec, reached := serveGuarded(t, true, path)
		if reached || rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"needsFullNode":true`) {
			t.Errorf("%s: status %d, reached %v, body %s; want a 409 needing the full node", path, rec.Code, reached, rec.Body)
		}
	}
}

func TestWalletRoutesStillWorkInSPV(t *testing.T) {
	for _, path := range []string{
		"/api/wallet/status",
		"/api/wallet/governance/agendas",
		"/api/wallet/governance/agendas/set",
		"/api/wallet/privacy/status",
		"/api/node/sync/stream",
	} {
		if _, reached := serveGuarded(t, true, path); !reached {
			t.Errorf("%s was blocked in SPV mode", path)
		}
	}
}

func TestNodeRoutesPassOnAFullNode(t *testing.T) {
	if _, reached := serveGuarded(t, false, "/api/explorer/search"); !reached {
		t.Error("a full node blocked the explorer")
	}
}
