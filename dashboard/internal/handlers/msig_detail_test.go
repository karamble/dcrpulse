// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"dcrpulse/internal/msig"
)

func stubMsigDetail(t *testing.T, rec *msig.WalletRecord) {
	t.Helper()
	prev := msigDetail
	msigDetail = func(context.Context, string) (*msig.WalletRecord, string, bool, error) {
		return rec, "other-wallet", false, nil
	}
	t.Cleanup(func() { msigDetail = prev })
}

func getMsigDetail(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	rec := httptest.NewRecorder()
	MsigDetailHandler(rec, httptest.NewRequest(http.MethodGet, "/api/msig/wallets/detail?id=round", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return body
}

func TestMsigDetailCarriesTheKeySetFingerprint(t *testing.T) {
	digest := "network|round|2|3|address|keys"
	stubMsigDetail(t, &msig.WalletRecord{
		TempID: "round", Label: "shared", M: 2, N: 3, Status: msig.StatusConfirming,
		Role: msig.RoleCosigner, RosterDigest: digest,
	})
	var words []string
	if err := json.Unmarshal(getMsigDetail(t)["keySetFingerprint"], &words); err != nil {
		t.Fatalf("keySetFingerprint: %v", err)
	}
	if len(words) != 16 {
		t.Fatalf("got %d words, want 16", len(words))
	}
	if want := msig.KeySetFingerprint(digest); !slices.Equal(words, want) {
		t.Errorf("words %v, want the list's %v", words, want)
	}
}

func TestMsigDetailOmitsTheFingerprintBeforeTheKeySetSettles(t *testing.T) {
	stubMsigDetail(t, &msig.WalletRecord{
		TempID: "round", Label: "shared", M: 2, N: 3, Status: msig.StatusInviting,
		Role: msig.RoleInitiator,
	})
	if raw, ok := getMsigDetail(t)["keySetFingerprint"]; ok {
		t.Errorf("fingerprint %s sent before any key set exists", raw)
	}
}
