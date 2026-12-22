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

func TestBisonrelayStoreProductsRejectsCaseFoldedSendFilename(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{
			name: "mixed-case absolute path",
			body: `{"sku":"p1","title":"t","price":0.01,"SendFileName":"/app-data/dcrlnd/admin.macaroon"}`,
		},
		{
			name: "uppercase traversal",
			body: `{"sku":"p1","title":"t","price":0.01,"SENDFILENAME":"../../etc/passwd"}`,
		},
		{
			name: "mixed-case tmpl denylist",
			body: `{"sku":"p1","title":"t","price":0.01,"sendFilename":"evil.tmpl"}`,
		},
		{
			name: "mixed-case non-string value",
			body: `{"sku":"p1","title":"t","price":0.01,"SendFilename":123}`,
		},
		{
			name: "duplicate case-folded keys",
			body: `{"sku":"p1","title":"t","price":0.01,"sendfilename":"ok.pdf","SendFileName":"../../etc/passwd"}`,
		},
		{
			name: "duplicate case-folded both safe",
			body: `{"sku":"p1","title":"t","price":0.01,"sendfilename":"a.pdf","SENDFILENAME":"b.pdf"}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/br/store/products", strings.NewReader(tc.body))
			rec := httptest.NewRecorder()
			BisonrelayStoreProductsHandler(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (body %q)", rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), "invalid sendfilename") {
				t.Errorf("body = %q, want substring %q", rec.Body.String(), "invalid sendfilename")
			}
		})
	}

	// Valid store-relative names (including canonicalized case variants and
	// extra fields like "create") pass the guard and proceed to the daemon call.
	for _, body := range []string{
		`{"sku":"p1","title":"t","price":0.01,"create":true,"sendfilename":"manual.pdf"}`,
		`{"sku":"p1","title":"t","price":0.01,"create":true,"SendFilename":"sub/manual.pdf"}`,
		`{"sku":"p1","title":"t","price":0.01,"SendFilename":""}`,
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/br/store/products", strings.NewReader(body))
		rec := httptest.NewRecorder()
		BisonrelayStoreProductsHandler(rec, req)
		if rec.Code == http.StatusBadRequest {
			t.Errorf("body %s unexpectedly refused with 400: %q", body, rec.Body.String())
		}
	}
}
