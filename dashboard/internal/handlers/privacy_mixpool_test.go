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

// Before the tracker's first poll both routes answer with empty, typed JSON
// rather than null, so the page can render without special cases.
func TestMixpoolRoutesBeforeFirstPoll(t *testing.T) {
	rec := httptest.NewRecorder()
	MixpoolHandler(rec, httptest.NewRequest(http.MethodGet, "/api/wallet/privacy/mixpool", nil))
	body := rec.Body.String()
	for _, want := range []string{`"available":false`, `"reason":"loading"`, `"groups":[]`} {
		if !strings.Contains(body, want) {
			t.Fatalf("mixpool body %s missing %s", body, want)
		}
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("content type %q", ct)
	}

	rec = httptest.NewRecorder()
	MixpoolHistoryHandler(rec, httptest.NewRequest(http.MethodGet, "/api/wallet/privacy/mixpool/history", nil))
	if got := strings.TrimSpace(rec.Body.String()); got != "[]" {
		t.Fatalf("history body %q, want []", got)
	}
}
