// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"dcrpulse/internal/services"
)

func stubSetChainMode(t *testing.T, err error) *string {
	t.Helper()
	var got string
	prev := setChainMode
	setChainMode = func(_ context.Context, mode string) error {
		got = mode
		return err
	}
	t.Cleanup(func() { setChainMode = prev })
	return &got
}

func postChainMode(body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	SetChainModeHandler(rec, httptest.NewRequest(http.MethodPost, "/api/wallet/chain-mode", strings.NewReader(body)))
	return rec
}

func TestSetChainModePassesTheMode(t *testing.T) {
	got := stubSetChainMode(t, nil)
	if rec := postChainMode(`{"mode":"spv"}`); rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if *got != "spv" {
		t.Errorf("switched to %q, want spv", *got)
	}
}

func TestSetChainModeAnswersEachRefusal(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"unknown mode", services.ErrUnknownChainMode, http.StatusBadRequest},
		{"mixer running", services.ErrModeWhileMixing, http.StatusConflict},
		{"purchase running", services.ErrModeWhilePurchasing, http.StatusConflict},
		{"DEX trading", services.ErrModeWhileTrading, http.StatusConflict},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			stubSetChainMode(t, c.err)
			if rec := postChainMode(`{"mode":"spv"}`); rec.Code != c.want {
				t.Errorf("status %d, want %d", rec.Code, c.want)
			}
		})
	}
}
