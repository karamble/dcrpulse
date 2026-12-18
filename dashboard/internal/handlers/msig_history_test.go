// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"dcrpulse/internal/msig"
)

func stubMsigHistory(t *testing.T, entries []msig.HistoryEntry, err error) {
	t.Helper()
	prev := msigHistory
	msigHistory = func(context.Context, string) ([]msig.HistoryEntry, int64, error) { return entries, 4242, err }
	t.Cleanup(func() { msigHistory = prev })
}

func getMsigHistory(t *testing.T) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	MsigHistoryHandler(rec, httptest.NewRequest(http.MethodGet, "/api/msig/wallets/history?id=round", nil))
	return rec
}

func TestMsigHistoryListsEntriesAndTheTip(t *testing.T) {
	stubMsigHistory(t, []msig.HistoryEntry{{TxID: "ab", Kind: msig.HistorySent, AmountAtoms: 5, Part: msig.PartNotAsked}}, nil)
	rec := getMsigHistory(t)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, `"tipHeight":4242`) ||
		!strings.Contains(body, `"kind":"sent"`) || !strings.Contains(body, `"part":"not_asked"`) {
		t.Fatalf("status %d body %s", rec.Code, body)
	}
}

func TestMsigHistorySendsAnEmptyListNotNull(t *testing.T) {
	stubMsigHistory(t, nil, nil)
	if body := getMsigHistory(t).Body.String(); !strings.Contains(body, `"entries":[]`) {
		t.Fatalf("empty history: %s", body)
	}
}

func TestMsigHistoryPassesRefusalsOn(t *testing.T) {
	stubMsigHistory(t, nil, errors.New(`this shared wallet belongs to wallet "savings"; switch to it first`))
	rec := getMsigHistory(t)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "switch to it first") {
		t.Fatalf("status %d body %s", rec.Code, rec.Body)
	}
}
