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

// Requests naming no chat, both kinds, or a malformed id are refused here,
// before anything is sent to brclientd.
func TestBisonrelayUnreadRoutesRejectBadRequests(t *testing.T) {
	id := strings.Repeat("ab", 32)
	for _, tc := range []struct {
		name    string
		handler http.HandlerFunc
		method  string
		target  string
		body    string
		want    string
	}{
		{"unread with both ids", BisonrelayUnreadHandler, http.MethodGet, "/api/br/unread?uid=" + id + "&gcid=" + id, "", "not both"},
		{"unread with a bad uid", BisonrelayUnreadHandler, http.MethodGet, "/api/br/unread?uid=zz", "", "uid"},
		{"unread with a bad gcid", BisonrelayUnreadHandler, http.MethodGet, "/api/br/unread?gcid=" + id[:63], "", "gcid"},
		{"mark-read with neither id", BisonrelayMarkReadHandler, http.MethodPost, "/api/br/unread/mark-read", "{}", "exactly one"},
		{"mark-read with both ids", BisonrelayMarkReadHandler, http.MethodPost, "/api/br/unread/mark-read", `{"uid":"` + id + `","gcid":"` + id + `"}`, "exactly one"},
		{"mark-read with a bad uid", BisonrelayMarkReadHandler, http.MethodPost, "/api/br/unread/mark-read", `{"uid":"zz"}`, "uid"},
		{"mark-read with a bad gcid", BisonrelayMarkReadHandler, http.MethodPost, "/api/br/unread/mark-read", `{"gcid":"` + id + `/x"}`, "gcid"},
		{"mark-read with a broken body", BisonrelayMarkReadHandler, http.MethodPost, "/api/br/unread/mark-read", "{", "decode body"},
	} {
		rec := httptest.NewRecorder()
		tc.handler(rec, httptest.NewRequest(tc.method, tc.target, strings.NewReader(tc.body)))
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tc.want) {
			t.Errorf("%s: %d %q, want 400 naming %q", tc.name, rec.Code, rec.Body.String(), tc.want)
		}
	}
}
