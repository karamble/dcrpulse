// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package msig

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/decred/dcrd/txscript/v4"

	"dcrpulse/internal/services"
)

// Package tests never reach the real Alerts center; a test that checks the
// events records them with recordAlerts.
func TestMain(m *testing.M) {
	emitAlertSeam = func(code, scope, detail, dedupeKey string) {}
	os.Exit(m.Run())
}

type firedAlert struct {
	code, scope, detail, key, who string
}

type alertLog struct {
	h     *hsHarness
	fired []firedAlert
}

// recordAlerts captures every event, with the node that raised it.
func recordAlerts(t *testing.T, h *hsHarness) *alertLog {
	t.Helper()
	l := &alertLog{h: h}
	prev := emitAlertSeam
	t.Cleanup(func() { emitAlertSeam = prev })
	emitAlertSeam = func(code, scope, detail, dedupeKey string) {
		l.fired = append(l.fired, firedAlert{code, scope, detail, dedupeKey, h.current.nick})
	}
	return l
}

func (l *alertLog) of(code string) []firedAlert {
	var out []firedAlert
	for _, a := range l.fired {
		if a.code == code {
			out = append(out, a)
		}
	}
	return out
}

// expectOne asserts exactly one event of code, raised by who, scoped and keyed as given.
func (l *alertLog) expectOne(t *testing.T, code, who, scope, key string, says ...string) firedAlert {
	t.Helper()
	got := l.of(code)
	var mine []firedAlert
	for _, a := range got {
		if a.who == who {
			mine = append(mine, a)
		}
	}
	if len(mine) != 1 {
		t.Fatalf("%s raised %d %s events, want 1 (all: %+v)", who, len(mine), code, l.fired)
	}
	a := mine[0]
	if a.scope != scope || a.key != key {
		t.Fatalf("%s scope %q key %q, want %q and %q", code, a.scope, a.key, scope, key)
	}
	for _, s := range says {
		if !strings.Contains(a.detail, s) {
			t.Fatalf("%s detail %q does not mention %q", code, a.detail, s)
		}
	}
	return a
}

// recordFrames keeps a copy of every frame sent from now on.
func recordFrames(t *testing.T, h *hsHarness) *[]hsFrame {
	t.Helper()
	var sent []hsFrame
	prev := sendPMSeam
	t.Cleanup(func() { sendPMSeam = prev })
	sendPMSeam = func(ctx context.Context, user, msg string) error {
		sent = append(sent, hsFrame{from: h.current, to: user, body: msg})
		return prev(ctx, user, msg)
	}
	return &sent
}

// replay delivers frames again exactly as they first arrived.
func replay(h *hsHarness, frames []hsFrame) {
	h.queue = append(h.queue, frames...)
	h.pump()
}

func TestAlertsFollowTheSetup(t *testing.T) {
	hd := newHDHarness(t, "alice", "bob")
	alerts := recordAlerts(t, hd.hsHarness)
	seen := recordFrames(t, hd.hsHarness)
	tempID := hd.createHD(t, 2, "alice", "bob")
	hd.pump()
	alerts.expectOne(t, alertInviteReceived, "bob", tempID, tempID+"|invited", "alice", `"hd drill"`)

	hd.as("bob")
	if err := AcceptInviteHD(hd.ctx, tempID, []byte("wallet-pass")); err != nil {
		t.Fatal(err)
	}
	hd.pump()
	alerts.expectOne(t, alertActionNeeded, "alice", tempID, tempID+"|reviewing", `"hd drill"`, "sign the key set")

	hd.as("alice")
	if err := ActivateRound(hd.ctx, tempID, []byte("wallet-pass")); err != nil {
		t.Fatal(err)
	}
	hd.pump()
	alerts.expectOne(t, alertActionNeeded, "bob", tempID, tempID+"|confirming", `"hd drill"`, "16-word fingerprint")

	hd.as("bob")
	if err := ConfirmRoster(hd.ctx, tempID, []byte("wallet-pass")); err != nil {
		t.Fatal(err)
	}
	hd.pump()
	if hd.record("alice", tempID).Status != StatusActive || hd.record("bob", tempID).Status != StatusActive {
		t.Fatal("setup did not finish")
	}
	alerts.expectOne(t, alertWalletActive, "alice", tempID, tempID+"|active", `"hd drill" is ready`)
	alerts.expectOne(t, alertWalletActive, "bob", tempID, tempID+"|active", `"hd drill" is ready`)
	if len(alerts.fired) != 5 {
		t.Fatalf("setup raised %d events, want 5: %+v", len(alerts.fired), alerts.fired)
	}

	// Every frame again, the sweep and the resume steps: nothing new.
	if len(*seen) < 5 {
		t.Fatalf("only %d frames went out", len(*seen))
	}
	replay(hd.hsHarness, *seen)
	for _, nick := range []string{"alice", "bob"} {
		hd.as(nick)
		ResumePending(hd.ctx)
		sweepProposals(hd.ctx, hd.store(nick))
	}
	hd.pump()
	if len(alerts.fired) != 5 {
		t.Fatalf("replays raised more events: %+v", alerts.fired[5:])
	}
}

// A hand-carried invitation alerts like one over Bison Relay, under the name
// the importer gave its sender, and importing it twice alerts once.
func TestAlertsForAnImportedInvitation(t *testing.T) {
	hd := newHDHarness(t, "alice", "bob")
	alerts := recordAlerts(t, hd.hsHarness)
	rec := createManual(t, hd, "alice", 2, "ferry-peer")
	invite := exportOne(t, hd, "alice", rec.TempID, TypeInvite)
	importAs(t, hd, "bob", invite.Body, "", "", "Alice from work")
	importAs(t, hd, "bob", invite.Body, "", "", "Alice from work")
	alerts.expectOne(t, alertInviteReceived, "bob", rec.TempID, rec.TempID+"|invited", "Alice from work", `"manual drill"`)
	if len(alerts.fired) != 1 {
		t.Fatalf("events: %+v", alerts.fired)
	}
}

func TestAlertsForARequestAndItsPayment(t *testing.T) {
	sh, tempID := newSpendHarness(t, 2, "alice", "bob")
	alerts := recordAlerts(t, sh.hsHarness)
	rec := sh.record("alice", tempID)
	sh.fund(rec.Address, 500_000_000, 0)

	sh.as("alice")
	p, err := ProposeSpend(sh.ctx, tempID, []Recipient{{Address: payeeAddress(t), Atoms: 125_000_000}}, false,
		[]string{sh.nodeByNick("bob").uid}, "", 0, []byte("pass"))
	if err != nil {
		t.Fatal(err)
	}
	request := append([]hsFrame(nil), sh.queue...)
	sh.pump()
	alerts.expectOne(t, alertPaymentRequest, "bob", tempID, p.TxID+"|incoming", "alice", "1.25 DCR", `"hd drill"`)

	// The same frame again, and a fresh copy of the request: still one.
	replay(sh.hsHarness, request)
	sh.resendSignReq(t, rec.Address, p.TxID, p.RawTx, "alice", "bob")
	sh.queue = nil

	sh.as("bob")
	if err := SignIncomingProposal(sh.ctx, tempID, p.TxID, []byte("pass")); err != nil {
		t.Fatal(err)
	}
	signed := append([]hsFrame(nil), sh.queue...)
	sh.pump()
	alerts.expectOne(t, alertPaymentSent, "alice", tempID, p.TxID+"|broadcast", "1.25 DCR", `"hd drill"`, "was sent")

	replay(sh.hsHarness, signed)
	sh.as("alice")
	if err := RebroadcastProposal(sh.ctx, tempID, p.TxID); err != nil {
		t.Fatal(err)
	}
	sh.txConfs[p.TxID] = 1
	for _, nick := range []string{"alice", "bob", "alice"} {
		sh.as(nick)
		sweepProposals(sh.ctx, sh.store(nick))
	}
	if sh.proposal(t, "alice", tempID, p.TxID).Status != ProposalConfirmed {
		t.Fatal("payment did not confirm")
	}
	if len(alerts.fired) != 2 {
		t.Fatalf("events: %+v", alerts.fired)
	}
}

// A send that reported failure but reached the chain is reported sent once,
// whether the sweep finds it waiting in a block or already mined.
func TestAlertsForASendFoundOnTheChain(t *testing.T) {
	for _, mined := range []bool{false, true} {
		t.Run(fmt.Sprintf("mined=%v", mined), func(t *testing.T) { sendFoundOnTheChain(t, mined) })
	}
}

func sendFoundOnTheChain(t *testing.T, mined bool) {
	sh, tempID := newSpendHarness(t, 2, "alice", "bob")
	alerts := recordAlerts(t, sh.hsHarness)
	rec := sh.record("alice", tempID)
	sh.fund(rec.Address, 500_000_000, 0)
	prev := broadcastSeam
	t.Cleanup(func() { broadcastSeam = prev })
	broadcastSeam = func(ctx context.Context, signedTx []byte) (string, error) {
		if _, err := prev(ctx, signedTx); err != nil {
			return "", err
		}
		return "", errors.New("connection reset")
	}

	sh.as("alice")
	p, err := ProposeSpend(sh.ctx, tempID, []Recipient{{Address: payeeAddress(t), Atoms: 100_000_000}}, false,
		[]string{sh.nodeByNick("bob").uid}, "", 0, []byte("pass"))
	if err != nil {
		t.Fatal(err)
	}
	sh.pump()
	sh.as("bob")
	if err := SignIncomingProposal(sh.ctx, tempID, p.TxID, []byte("pass")); err != nil {
		t.Fatal(err)
	}
	sh.pump()
	if got := sh.proposal(t, "alice", tempID, p.TxID).Status; got != ProposalReady {
		t.Fatalf("after a failed send: %s", got)
	}
	if len(alerts.of(alertPaymentSent)) != 0 {
		t.Fatal("a failed send was reported sent")
	}
	want := ProposalBroadcast
	if mined {
		sh.txConfs[p.TxID] = 1
		want = ProposalConfirmed
	}
	sh.as("alice")
	for range 2 {
		sweepProposals(sh.ctx, sh.store("alice"))
	}
	if got := sh.proposal(t, "alice", tempID, p.TxID).Status; got != want {
		t.Fatalf("after the sweep: %s, want %s", got, want)
	}
	alerts.expectOne(t, alertPaymentSent, "alice", tempID, p.TxID+"|broadcast", "1 DCR")
}

func TestAlertsWhenNoCosignerIsLeft(t *testing.T) {
	sh, tempID := newSpendHarness(t, 2, "alice", "bob")
	alerts := recordAlerts(t, sh.hsHarness)
	rec := sh.record("alice", tempID)
	sh.fund(rec.Address, 500_000_000, 0)
	sh.as("alice")
	p, err := ProposeSpend(sh.ctx, tempID, []Recipient{{Address: payeeAddress(t), Atoms: 100_000_000}}, false,
		[]string{sh.nodeByNick("bob").uid}, "", 0, []byte("pass"))
	if err != nil {
		t.Fatal(err)
	}
	sh.pump()
	sh.as("bob")
	if err := RejectIncomingProposal(sh.ctx, tempID, p.TxID, "no"); err != nil {
		t.Fatal(err)
	}
	decline := append([]hsFrame(nil), sh.queue...)
	sh.pump()
	alerts.expectOne(t, alertPaymentFailed, "alice", tempID, p.TxID+"|failed", "1 DCR", "no cosigner is left")

	replay(sh.hsHarness, decline)
	sh.as("alice")
	advanceProposal(sh.store("alice"), tempID, p.TxID)
	sweepProposals(sh.ctx, sh.store("alice"))
	if len(alerts.of(alertPaymentFailed)) != 1 {
		t.Fatalf("events: %+v", alerts.fired)
	}
	// Declining is this member's own act, so bob hears nothing about it.
	if len(alerts.fired) != 2 {
		t.Fatalf("events: %+v", alerts.fired)
	}
}

func TestAlertsForSignaturesThatDoNotCheckOut(t *testing.T) {
	sh, tempID := newSpendHarness(t, 2, "alice", "bob")
	alerts := recordAlerts(t, sh.hsHarness)
	rec := sh.record("alice", tempID)
	s := sh.store("alice")
	sh.fund(rec.Address, 500_000_000, 0)
	sh.as("alice")
	p, err := ProposeSpend(sh.ctx, tempID, []Recipient{{Address: payeeAddress(t), Atoms: 100_000_000}}, false,
		[]string{sh.nodeByNick("bob").uid}, "", 0, []byte("pass"))
	if err != nil {
		t.Fatal(err)
	}
	sh.queue = nil
	good, err := sh.signAs(t, sh.nodeByNick("bob"), p.RawTx)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := DecodeTxHex(good)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := entryAt(rec, BranchExternal, 0)
	if err != nil {
		t.Fatal(err)
	}
	pushes, err := sigPushes(tx.TxIn[0].SignatureScript, entry.Script)
	if err != nil {
		t.Fatal(err)
	}
	tx.TxIn[0].SignatureScript, err = txscript.NewScriptBuilder().AddData(pushes[1]).AddData(pushes[0]).AddData(entry.Script).Script()
	if err != nil {
		t.Fatal(err)
	}
	bad, err := tx.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateProposal(tempID, p.TxID, false, func(_ *WalletRecord, q *Proposal) error {
		q.Status, q.RawTx, q.SigCount = ProposalReady, fmt.Sprintf("%x", bad), 2
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := RebroadcastProposal(sh.ctx, tempID, p.TxID); err == nil {
			t.Fatal("an unexecutable stack was sent")
		}
	}
	sweepProposals(sh.ctx, s)
	alerts.expectOne(t, alertPaymentFailed, "alice", tempID, p.TxID+"|invalid", "1 DCR", "do not check out")
	if len(alerts.fired) != 1 {
		t.Fatalf("events: %+v", alerts.fired)
	}
}

// The proposer hears its payment was overtaken; a member that only held the
// request hears nothing, as nothing waits on it any more.
func TestAlertsForASupersededPayment(t *testing.T) {
	sh, tempID := newSpendHarness(t, 2, "alice", "bob", "carol")
	rec := sh.record("alice", tempID)
	sh.fund(rec.Address, 500_000_000, 0)
	sh.as("alice")
	first, err := ProposeSpend(sh.ctx, tempID, []Recipient{{Address: payeeAddress(t), Atoms: 100_000_000}}, false,
		[]string{sh.nodeByNick("bob").uid}, "", 0, []byte("pass"))
	if err != nil {
		t.Fatal(err)
	}
	sh.pump()
	if err := AbortProposal(sh.ctx, tempID, first.TxID); err != nil {
		t.Fatal(err)
	}
	sh.queue = nil
	second, err := ProposeSpend(sh.ctx, tempID, []Recipient{{Address: payeeAddress(t), Atoms: 50_000_000}}, false,
		[]string{sh.nodeByNick("carol").uid}, "", 0, []byte("pass"))
	if err != nil {
		t.Fatal(err)
	}
	sh.pump()
	sh.as("carol")
	if err := SignIncomingProposal(sh.ctx, tempID, second.TxID, []byte("pass")); err != nil {
		t.Fatal(err)
	}
	sh.pump()
	sh.txConfs[second.TxID] = 1
	store := sh.store("alice")
	if err := store.UpdateProposal(tempID, first.TxID, false, func(_ *WalletRecord, p *Proposal) error {
		p.Status = ProposalCollecting
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got := sh.proposal(t, "bob", tempID, first.TxID).Status; got != ProposalIncoming {
		t.Fatalf("bob holds the first request as %s", got)
	}

	alerts := recordAlerts(t, sh.hsHarness)
	for range 2 {
		for _, nick := range []string{"alice", "bob"} {
			sh.as(nick)
			sweepProposals(sh.ctx, sh.store(nick))
		}
	}
	if got := sh.proposal(t, "bob", tempID, first.TxID).Status; got != ProposalSuperseded {
		t.Fatalf("bob's copy is %s", got)
	}
	alerts.expectOne(t, alertPaymentFailed, "alice", tempID, first.TxID+"|superseded", "1 DCR", "another payment spent its funds first")
	if len(alerts.fired) != 1 {
		t.Fatalf("events: %+v", alerts.fired)
	}
}

// The proposer and the member it asked each hear about the expiry once.
func TestAlertsForAnExpiredPayment(t *testing.T) {
	sh, tempID := newSpendHarness(t, 2, "alice", "bob")
	alerts := recordAlerts(t, sh.hsHarness)
	rec := sh.record("alice", tempID)
	sh.fund(rec.Address, 500_000_000, 0)
	tip := int64(4242)
	orig := tipHeightSeam
	t.Cleanup(func() { tipHeightSeam = orig })
	tipHeightSeam = func(context.Context) (int64, error) { return tip, nil }

	sh.as("alice")
	p, err := ProposeSpend(sh.ctx, tempID, []Recipient{{Address: payeeAddress(t), Atoms: 100_000_000}}, false,
		[]string{sh.nodeByNick("bob").uid}, "", 0, []byte("pass"))
	if err != nil {
		t.Fatal(err)
	}
	sh.pump()
	tip += RequestExpiryBlocks - 1
	for range 2 {
		for _, nick := range []string{"alice", "bob"} {
			sh.as(nick)
			sweepProposals(sh.ctx, sh.store(nick))
		}
	}
	alerts.expectOne(t, alertPaymentExpired, "alice", tempID, p.TxID+"|expired", "The payment of 1 DCR", "free again")
	alerts.expectOne(t, alertPaymentExpired, "bob", tempID, p.TxID+"|expired", "The payment request for 1 DCR", "free again")
	if len(alerts.of(alertPaymentExpired)) != 2 {
		t.Fatalf("events: %+v", alerts.fired)
	}
}

func TestAlertsForAWithdrawnRequest(t *testing.T) {
	sh, tempID := newSpendHarness(t, 2, "alice", "bob")
	alerts := recordAlerts(t, sh.hsHarness)
	rec := sh.record("alice", tempID)
	sh.fund(rec.Address, 500_000_000, 0)
	sh.as("alice")
	p, err := ProposeSpend(sh.ctx, tempID, []Recipient{{Address: payeeAddress(t), Atoms: 100_000_000}}, false,
		[]string{sh.nodeByNick("bob").uid}, "", 0, []byte("pass"))
	if err != nil {
		t.Fatal(err)
	}
	sh.pump()
	sh.as("alice")
	if err := AbortProposal(sh.ctx, tempID, p.TxID); err != nil {
		t.Fatal(err)
	}
	withdrawal := append([]hsFrame(nil), sh.queue...)
	sh.pump()
	alerts.expectOne(t, alertPaymentWithdrawn, "bob", tempID, p.TxID+"|aborted", "alice withdrew", "1 DCR")
	replay(sh.hsHarness, withdrawal)
	if len(alerts.of(alertPaymentWithdrawn)) != 1 {
		t.Fatalf("events: %+v", alerts.fired)
	}
}

// A request this member already approved is withdrawn quietly: nothing waits on it.
func TestNoAlertWhenAnApprovedRequestIsWithdrawn(t *testing.T) {
	sh, tempID := newSpendHarness(t, 3, "alice", "bob", "carol")
	alerts := recordAlerts(t, sh.hsHarness)
	rec := sh.record("alice", tempID)
	sh.fund(rec.Address, 500_000_000, 0)
	bob, carol := sh.nodeByNick("bob"), sh.nodeByNick("carol")
	sh.as("alice")
	p, err := ProposeSpend(sh.ctx, tempID, []Recipient{{Address: payeeAddress(t), Atoms: 100_000_000}}, false,
		[]string{bob.uid, carol.uid}, "", 0, []byte("pass"))
	if err != nil {
		t.Fatal(err)
	}
	sh.pumpTo("bob")
	sh.as("bob")
	if err := SignIncomingProposal(sh.ctx, tempID, p.TxID, []byte("pass")); err != nil {
		t.Fatal(err)
	}
	sh.pump()
	sh.as("carol")
	if err := RejectIncomingProposal(sh.ctx, tempID, p.TxID, "no"); err != nil {
		t.Fatal(err)
	}
	sh.pump()
	if got := sh.proposal(t, "bob", tempID, p.TxID).Status; got != ProposalAborted {
		t.Fatalf("bob's approved copy is %s", got)
	}
	if n := len(alerts.of(alertPaymentWithdrawn)); n != 0 {
		t.Fatalf("%d withdrawal events for an approved request", n)
	}
	alerts.expectOne(t, alertPaymentFailed, "alice", tempID, p.TxID+"|failed")
}

// The pending list names the requests waiting in the active wallet and
// nothing else, read from the registry alone.
func TestIncomingRequestsListTheActiveWalletOnly(t *testing.T) {
	sh, tempID := newSpendHarness(t, 2, "alice", "bob")
	rec := sh.record("alice", tempID)
	sh.fund(rec.Address, 500_000_000, 0)
	sh.as("alice")
	before := time.Now().Unix()
	p, err := ProposeSpend(sh.ctx, tempID, []Recipient{{Address: payeeAddress(t), Atoms: 125_000_000}}, false,
		[]string{sh.nodeByNick("bob").uid}, "", 0, []byte("pass"))
	if err != nil {
		t.Fatal(err)
	}
	sh.pump()
	// A second, older request lists first.
	sh.fund(rec.Address, 300_000_000, 1)
	sh.as("alice")
	older, err := ProposeSpend(sh.ctx, tempID, []Recipient{{Address: payeeAddress(t), Atoms: 50_000_000}}, false,
		[]string{sh.nodeByNick("bob").uid}, "", 0, []byte("pass"))
	if err != nil {
		t.Fatal(err)
	}
	sh.pump()
	if err := sh.store("bob").UpdateProposal(tempID, older.TxID, false, func(_ *WalletRecord, q *Proposal) error {
		q.CreatedAt = before - 3600
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	noRPC := func(string) { t.Helper(); t.Fatal("listing the requests reached the wallet") }
	origList, origTip, origLookup, origSign := listUTXOsMultiSeam, tipHeightSeam, txLookupSeam, signSeam
	t.Cleanup(func() {
		listUTXOsMultiSeam, tipHeightSeam, txLookupSeam, signSeam = origList, origTip, origLookup, origSign
	})
	listUTXOsMultiSeam = func(context.Context, []string) ([]UTXO, error) { noRPC("utxos"); return nil, nil }
	tipHeightSeam = func(context.Context) (int64, error) { noRPC("tip"); return 0, nil }
	txLookupSeam = func(context.Context, string) (int64, bool, error) { noRPC("lookup"); return 0, false, nil }
	signSeam = func(context.Context, string, []services.MsigPrevInput, uint32, []byte) (string, error) {
		noRPC("sign")
		return "", nil
	}

	sh.as("bob")
	got, err := IncomingRequests(sh.ctx)
	if err != nil || len(got) != 2 {
		t.Fatalf("bob's requests %+v (%v), want two", got, err)
	}
	if got[0].TxID != older.TxID || got[0].AmountAtoms != 50_000_000 {
		t.Fatalf("first listed %+v, want the older request", got[0])
	}
	hop := sh.proposal(t, "alice", tempID, p.TxID).Queue[0]
	r := got[1]
	if r.TempID != tempID || r.Label != "hd drill" || r.TxID != p.TxID || r.FromUID != sh.nodeByNick("alice").uid ||
		r.FromNick != "alice" || r.AmountAtoms != 125_000_000 || r.CreatedAt < before || r.AnswerBy != hop.Deadline || r.AnswerBy == 0 {
		t.Fatalf("request %+v, want alice's 1.25 DCR answered by %d", r, hop.Deadline)
	}
	sh.as("alice")
	if mine, err := IncomingRequests(sh.ctx); err != nil || len(mine) != 0 {
		t.Fatalf("alice's wallet lists %+v (%v); bob's request belongs to bob's wallet", mine, err)
	}
}
