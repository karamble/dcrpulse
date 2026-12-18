// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package handlers

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/decred/dcrd/chaincfg/chainhash"
	"github.com/decred/dcrd/chaincfg/v3"
	"github.com/decred/dcrd/wire"

	"dcrpulse/internal/msig"
)

func TestMsigPreviewPassesTheRecipientsAndReportsRefusals(t *testing.T) {
	var got []msig.Recipient
	var gotSendAll bool
	refuse := false
	prev := msigPreviewSpend
	msigPreviewSpend = func(_ context.Context, walletID string, recipients []msig.Recipient, sendAll bool) (*msig.SpendPreview, error) {
		if refuse {
			return nil, errors.New("no spendable funds: every output is claimed by another proposal")
		}
		got, gotSendAll = recipients, sendAll
		return &msig.SpendPreview{
			Outputs:  []msig.ProposalOutput{{Address: "DsPayee", Atoms: 100_000_000}},
			FeeAtoms: 4_000, TotalAtoms: 100_004_000,
		}, nil
	}
	t.Cleanup(func() { msigPreviewSpend = prev })

	post := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		MsigPreviewHandler(rec, httptest.NewRequest(http.MethodPost, "/api/msig/proposals/preview", strings.NewReader(body)))
		return rec
	}
	rec := post(`{"walletId":"w","recipients":[{"address":"DsPayee","amountAtoms":100000000}],"sendAll":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if len(got) != 1 || got[0].Address != "DsPayee" || got[0].Atoms != 100_000_000 || !gotSendAll {
		t.Errorf("preview got %+v, send all %v", got, gotSendAll)
	}
	var body struct {
		FeeAtoms   int64 `json:"feeAtoms"`
		TotalAtoms int64 `json:"totalAtoms"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.FeeAtoms != 4_000 || body.TotalAtoms != 100_004_000 {
		t.Errorf("body %s (%v)", rec.Body, err)
	}

	got = nil
	if rec := post(`{"walletId":"w","recipients":[{"address":"DsPayee","amountAtoms":2200000000000000}]}`); rec.Code != http.StatusBadRequest || got != nil {
		t.Errorf("amount past the supply: status %d, previewed %v", rec.Code, got)
	}
	refuse = true
	if rec := post(`{"walletId":"w","recipients":[{"address":"DsPayee","amountAtoms":1}]}`); rec.Code != http.StatusBadRequest {
		t.Errorf("refused preview: status %d, want 400", rec.Code)
	}
}

// rawTxExpiring serializes a one-in, one-out transaction expiring at height.
func rawTxExpiring(t *testing.T, height uint32) string {
	t.Helper()
	tx := wire.NewMsgTx()
	tx.AddTxIn(wire.NewTxIn(wire.NewOutPoint(&chainhash.Hash{1}, 0, 0), 100_000_000, nil))
	tx.AddTxOut(wire.NewTxOut(99_000_000, []byte{0x76}))
	tx.Expiry = height
	b, err := tx.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b)
}

func TestMsigDetailTellsWhenLiveRequestsExpire(t *testing.T) {
	const tip = 900_000
	tipAsked := false
	prevTip := msigTipHeight
	msigTipHeight = func(context.Context) (int64, error) { tipAsked = true; return tip, nil }
	t.Cleanup(func() { msigTipHeight = prevTip })

	live := &msig.Proposal{TxID: "live", Status: msig.ProposalCollecting, RawTx: rawTxExpiring(t, tip+msig.RequestExpiryBlocks)}
	ended := &msig.Proposal{TxID: "ended", Status: msig.ProposalExpired, RawTx: rawTxExpiring(t, tip-1)}
	stubMsigDetail(t, &msig.WalletRecord{
		TempID: "round", Label: "shared", M: 2, N: 2, Network: "mainnet", Status: msig.StatusActive,
		Role: msig.RoleInitiator, Proposals: map[string]*msig.Proposal{"live": live, "ended": ended},
	})
	body := getMsigDetail(t)

	var record struct {
		Proposals map[string]struct {
			Status       string `json:"status"`
			ExpiryHeight int64  `json:"expiryHeight"`
		} `json:"proposals"`
	}
	if err := json.Unmarshal(body["record"], &record); err != nil {
		t.Fatal(err)
	}
	if p := record.Proposals["live"]; p.ExpiryHeight != tip+msig.RequestExpiryBlocks || p.Status != msig.ProposalCollecting {
		t.Errorf("live proposal %+v, want expiry %d", p, tip+msig.RequestExpiryBlocks)
	}
	if p := record.Proposals["ended"]; p.ExpiryHeight != tip-1 {
		t.Errorf("ended proposal expiry %d, want %d", p.ExpiryHeight, tip-1)
	}
	var gotTip, gotSecs int64
	_ = json.Unmarshal(body["tipHeight"], &gotTip)
	_ = json.Unmarshal(body["blockSeconds"], &gotSecs)
	if !tipAsked || gotTip != tip {
		t.Errorf("tipHeight %d (asked %v), want %d", gotTip, tipAsked, tip)
	}
	if want := int64(chaincfg.MainNetParams().TargetTimePerBlock / time.Second); gotSecs != want {
		t.Errorf("blockSeconds %d, want the network's %d", gotSecs, want)
	}
}

func TestMsigDetailSkipsTheTipWithoutLiveRequests(t *testing.T) {
	tipAsked := false
	prevTip := msigTipHeight
	msigTipHeight = func(context.Context) (int64, error) { tipAsked = true; return 1, nil }
	t.Cleanup(func() { msigTipHeight = prevTip })
	stubMsigDetail(t, &msig.WalletRecord{
		TempID: "round", Label: "shared", M: 2, N: 2, Network: "mainnet", Status: msig.StatusActive,
		Role: msig.RoleInitiator, Proposals: map[string]*msig.Proposal{
			"done": {TxID: "done", Status: msig.ProposalConfirmed, RawTx: rawTxExpiring(t, 10)},
		},
	})
	body := getMsigDetail(t)
	if _, ok := body["tipHeight"]; ok || tipAsked {
		t.Errorf("tipHeight sent (asked %v) with no live payment", tipAsked)
	}
	var secs, blocks int64
	_ = json.Unmarshal(body["blockSeconds"], &secs)
	_ = json.Unmarshal(body["requestExpiryBlocks"], &blocks)
	if secs != int64(chaincfg.MainNetParams().TargetTimePerBlock/time.Second) || blocks != msig.RequestExpiryBlocks {
		t.Errorf("blockSeconds %d and requestExpiryBlocks %d, want the network's and the protocol's", secs, blocks)
	}
}

func TestMsigPendingCarriesTheApprovalCount(t *testing.T) {
	prevPending, prevRequests := msigPending, msigRequests
	msigPending = func(context.Context) ([]msig.PendingItem, error) {
		return []msig.PendingItem{{TempID: "a", Kind: "invite"}}, nil
	}
	msigRequests = func(context.Context) ([]msig.PendingRequest, error) {
		return []msig.PendingRequest{{TempID: "w1", TxID: "t1", AmountAtoms: 7}, {TempID: "w1", TxID: "t2"}}, nil
	}
	t.Cleanup(func() { msigPending, msigRequests = prevPending, prevRequests })

	rec := httptest.NewRecorder()
	MsigPendingHandler(rec, httptest.NewRequest(http.MethodGet, "/api/msig/pending", nil))
	var body struct {
		Count     int                   `json:"count"`
		Approvals int                   `json:"approvals"`
		Requests  []msig.PendingRequest `json:"requests"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Count != 1 || body.Approvals != 2 {
		t.Errorf("count %d, approvals %d; want 1 and 2", body.Count, body.Approvals)
	}
	if len(body.Requests) != 2 || body.Requests[0].TxID != "t1" || body.Requests[0].AmountAtoms != 7 {
		t.Errorf("requests %+v, want both, in order", body.Requests)
	}
}

// A failure to read the requests leaves an empty list, never null.
func TestMsigPendingWithoutRequests(t *testing.T) {
	prevPending, prevRequests := msigPending, msigRequests
	msigPending = func(context.Context) ([]msig.PendingItem, error) { return nil, nil }
	msigRequests = func(context.Context) ([]msig.PendingRequest, error) { return nil, errors.New("no store") }
	t.Cleanup(func() { msigPending, msigRequests = prevPending, prevRequests })

	rec := httptest.NewRecorder()
	MsigPendingHandler(rec, httptest.NewRequest(http.MethodGet, "/api/msig/pending", nil))
	if !strings.Contains(rec.Body.String(), `"requests":[]`) || !strings.Contains(rec.Body.String(), `"approvals":0`) {
		t.Errorf("body %s, want an empty request list", rec.Body.String())
	}
}
