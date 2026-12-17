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

// A host list the listener cannot put in a certificate is the caller's
// mistake: 400, refused before anything is stored.
func TestSetMCPTLSRefusesBadHosts(t *testing.T) {
	for _, body := range []string{
		`{"enabled": true, "hosts": ["https://pulse.example"]}`,
		`{"enabled": true, "hosts": ["pulse example"]}`,
		`{"enabled": true, "hosts": ["pulse.example/mcp"]}`,
	} {
		rec := httptest.NewRecorder()
		SetMCPTLSHandler(rec, httptest.NewRequest(http.MethodPost, "/api/settings/mcp/tls", strings.NewReader(body)))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s, want 400", body, rec.Code, rec.Body.String())
		}
	}
}
