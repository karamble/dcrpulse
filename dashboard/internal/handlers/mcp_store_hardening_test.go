// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package handlers

import (
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestParseGrantExpiryRejectsInvalidValues(t *testing.T) {
	now := time.Unix(1700000000, 0)
	for _, h := range []float64{-1, -0.01, math.NaN(), math.Inf(1), math.Inf(-1), maxMCPGrantExpiryHours + 1} {
		if _, err := parseGrantExpiry(h, now); err == nil {
			t.Fatalf("parseGrantExpiry(%v) succeeded, want error", h)
		}
	}
	if exp, err := parseGrantExpiry(0, now); err != nil || !exp.IsZero() {
		t.Fatalf("parseGrantExpiry(0) = (%v, %v), want zero time", exp, err)
	}
	if exp, err := parseGrantExpiry(24, now); err != nil || !exp.Equal(now.Add(24*time.Hour)) {
		t.Fatalf("parseGrantExpiry(24) = (%v, %v), want +24h", exp, err)
	}
}

func TestBisonrelayStoreProductsRejectsUnsafeSKU(t *testing.T) {
	for _, body := range []string{
		`{"sku":"bad\" }}{{ . }}","title":"t","price":0.01}`,
		`{"SKU":"../evil","title":"t","price":0.01}`,
		`{"sku":"a.tmpl","title":"t","price":0.01}`,
		`{"sku":"p1","SKU":"p2","title":"t","price":0.01}`,
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/br/store/products", strings.NewReader(body))
		rec := httptest.NewRecorder()
		BisonrelayStoreProductsHandler(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("BisonrelayStoreProductsHandler(%s) status = %d, want 400", body, rec.Code)
		}
	}
}
