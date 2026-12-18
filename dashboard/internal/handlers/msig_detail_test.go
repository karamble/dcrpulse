// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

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

func TestMsigDetailCarriesTheSetupDeadline(t *testing.T) {
	rec := &msig.WalletRecord{
		TempID: "round", Label: "shared", M: 2, N: 3, Status: msig.StatusConfirming,
		Role: msig.RoleCosigner, CreatedAt: time.Now().Add(-time.Hour).Unix(),
	}
	stubMsigDetail(t, rec)
	var got int64
	if err := json.Unmarshal(getMsigDetail(t)["setupExpiresAt"], &got); err != nil {
		t.Fatalf("setupExpiresAt: %v", err)
	}
	want, _ := msig.SetupDeadline(rec)
	if got != want.Unix() {
		t.Errorf("setupExpiresAt %d, want %d", got, want.Unix())
	}
}

func TestMsigListCarriesDeadlinesAndTheHiddenFlag(t *testing.T) {
	now := time.Now()
	setup := &msig.WalletRecord{
		TempID: "setup", Label: "setup", M: 2, N: 2, Status: msig.StatusInviting,
		Role: msig.RoleInitiator, CreatedAt: now.Add(-time.Hour).Unix(),
	}
	cleared := &msig.WalletRecord{
		TempID: "cleared", Label: "cleared", M: 2, N: 2, Status: msig.StatusFailed,
		Role: msig.RoleInitiator, CreatedAt: now.Add(-48 * time.Hour).Unix(), Hidden: true,
	}
	prev := msigListWallets
	msigListWallets = func(context.Context) (string, []*msig.WalletRecord, error) {
		return "main", []*msig.WalletRecord{setup, cleared}, nil
	}
	t.Cleanup(func() { msigListWallets = prev })

	rec := httptest.NewRecorder()
	MsigWalletsHandler(rec, httptest.NewRequest(http.MethodGet, "/api/msig/wallets", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var body struct {
		Wallets []struct {
			TempID         string `json:"tempId"`
			Hidden         bool   `json:"hidden"`
			SetupExpiresAt int64  `json:"setupExpiresAt"`
		} `json:"wallets"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Wallets) != 2 {
		t.Fatalf("got %d wallets, want both, hidden ones included", len(body.Wallets))
	}
	want, _ := msig.SetupDeadline(setup)
	if w := body.Wallets[0]; w.TempID != "setup" || w.SetupExpiresAt != want.Unix() || w.Hidden {
		t.Errorf("setup entry %+v, want deadline %d and not hidden", w, want.Unix())
	}
	if w := body.Wallets[1]; w.TempID != "cleared" || w.SetupExpiresAt != 0 || !w.Hidden {
		t.Errorf("ended entry %+v, want hidden with no deadline", w)
	}
}

func TestMsigHidePassesTheFlagAndReportsRefusals(t *testing.T) {
	var gotID string
	var gotHidden bool
	refuse := false
	prev := msigSetHidden
	msigSetHidden = func(_ context.Context, id string, hidden bool) error {
		if refuse {
			return errors.New("only a setup that ended can be cleared from the list")
		}
		gotID, gotHidden = id, hidden
		return nil
	}
	t.Cleanup(func() { msigSetHidden = prev })

	post := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		MsigHideHandler(rec, httptest.NewRequest(http.MethodPost, "/api/msig/hide", strings.NewReader(body)))
		return rec
	}
	if rec := post(`{"id":"round","hidden":true}`); rec.Code != http.StatusNoContent || gotID != "round" || !gotHidden {
		t.Errorf("hide: status %d, id %q, hidden %v", rec.Code, gotID, gotHidden)
	}
	if rec := post(`{"id":"round","hidden":false}`); rec.Code != http.StatusNoContent || gotHidden {
		t.Errorf("restore: status %d, hidden %v", rec.Code, gotHidden)
	}
	if rec := post(`{"hidden":true}`); rec.Code != http.StatusBadRequest {
		t.Errorf("missing id: status %d, want 400", rec.Code)
	}
	refuse = true
	if rec := post(`{"id":"live","hidden":true}`); rec.Code != http.StatusBadRequest {
		t.Errorf("refused hide: status %d, want 400", rec.Code)
	}
}

func TestMsigDetailListsNoticeOnlyPaymentsWithEmptyOutputs(t *testing.T) {
	stubMsigDetail(t, &msig.WalletRecord{
		TempID: "round", Label: "shared", M: 2, N: 3, Status: msig.StatusActive, Role: msig.RoleCosigner,
		Proposals: map[string]*msig.Proposal{
			"notice": {TxID: "notice", Role: msig.RoleCosigner, Status: msig.ProposalBroadcast, NoticeOnly: true},
			"signed": {TxID: "signed", Role: msig.RoleCosigner, Status: msig.ProposalBroadcast,
				Outputs: []msig.ProposalOutput{{Address: "DsRecipient", Atoms: 5}}},
		},
	})
	var record struct {
		Proposals map[string]map[string]json.RawMessage `json:"proposals"`
	}
	if err := json.Unmarshal(getMsigDetail(t)["record"], &record); err != nil {
		t.Fatalf("record: %v", err)
	}
	notice := record.Proposals["notice"]
	if string(notice["inputs"]) != "[]" || string(notice["outputs"]) != "[]" {
		t.Errorf("notice-only payment sends inputs %s and outputs %s, want empty lists", notice["inputs"], notice["outputs"])
	}
	if !strings.Contains(string(record.Proposals["signed"]["outputs"]), "DsRecipient") {
		t.Errorf("a signed payment lost its outputs: %s", record.Proposals["signed"]["outputs"])
	}
}
