// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/decred/dcrd/dcrjson/v4"
	"github.com/decred/dcrd/mixing"
)

const testEpoch = 600

func utxo(txid string, vout uint32) rawMixUTXO {
	return rawMixUTXO{Txid: txid, Vout: vout, Tree: 0}
}

func req(hash string, outputs uint32, input float64, utxos ...rawMixUTXO) rawMixPairReq {
	return rawMixPairReq{Hash: hash, Identity: "id-" + hash, MessageCount: outputs, InputValue: input, UTXOs: utxos, Expiry: 1141400}
}

func pairing(amount float64, reqs ...rawMixPairReq) rawMixPairing {
	return rawMixPairing{MixAmount: amount, ScriptClass: "P2PKH-secp256k1-v0", TxVersion: 1, PairingFlags: 3, PairRequests: reqs}
}

func TestBuildMixpoolSnapshotAggregates(t *testing.T) {
	now := time.Now()
	next := now.Add(4 * time.Minute).Unix()
	raw := rawMixpoolInfo{
		Epoch:     testEpoch,
		NextEpoch: next,
		Pairings: []rawMixPairing{
			pairing(0.16777216,
				req("small-a", 2, 0.4, utxo("aa", 0)),
				req("small-b", 1, 0.2, utxo("bb", 1))),
			pairing(2.68435456,
				req("big-a", 1, 3, utxo("cc", 0)),
				req("big-b", 1, 3.5, utxo("dd", 2), utxo("ee", 0)),
				req("big-c", 1, 2.9, utxo("ff", 0)),
				req("big-d", 1, 2.75, utxo("gg", 5))),
		},
	}
	locked := map[outpointKey]bool{{"ee", 0}: true, {"bb", 1}: true}

	b, err := buildMixpool(now, raw, locked, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	snap, ours := b.snap, b.ours
	if snap.Running != nil {
		t.Fatalf("running without a running round: %+v", snap.Running)
	}
	if !b.ready["big-a"] || !b.ready["big-d"] || b.ready["small-a"] || len(b.ready) != 4 {
		t.Fatalf("ready hashes: %v", b.ready)
	}
	if b.round.Epoch != next || b.round.Totals != snap.Totals || len(b.round.Groups) != 2 || b.round.Groups[0].Mine != 1 || !b.round.Groups[0].EnoughPeers {
		t.Fatalf("round summary: %+v", b.round)
	}
	if !snap.Available || snap.EpochSeconds != testEpoch || snap.NextEpoch != next || snap.MinPeers != mixing.MinPeers {
		t.Fatalf("header: %+v", snap)
	}
	if len(snap.Groups) != 2 || snap.Groups[0].MixAmount != 2.68435456 || snap.Groups[1].MixAmount != 0.16777216 {
		t.Fatalf("groups not sorted by amount desc: %+v", snap.Groups)
	}
	big, small := snap.Groups[0], snap.Groups[1]
	if big.Requests != 4 || big.Outputs != 4 || big.Input != 12.15 || !big.EnoughPeers {
		t.Fatalf("big group: %+v", big)
	}
	if small.Requests != 2 || small.Outputs != 3 || small.Input != 0.6 || small.EnoughPeers {
		t.Fatalf("small group: %+v", small)
	}
	if big.Mine != (MixpoolTally{Requests: 1, Outputs: 1, Input: 3.5}) || small.Mine != (MixpoolTally{Requests: 1, Outputs: 1, Input: 0.2}) {
		t.Fatalf("mine per group: big %+v small %+v", big.Mine, small.Mine)
	}
	if snap.Totals != (MixpoolTally{Requests: 6, Outputs: 7, Input: 12.75}) {
		t.Fatalf("totals: %+v", snap.Totals)
	}
	if snap.Mine != (MixpoolTally{Requests: 2, Outputs: 2, Input: 3.7}) {
		t.Fatalf("mine: %+v", snap.Mine)
	}
	if len(snap.Requests) != 6 || !snap.Requests[0].Mine || !snap.Requests[1].Mine || snap.Requests[2].Mine {
		t.Fatalf("details must list ours first: %+v", snap.Requests)
	}
	if snap.Requests[0].Hash != "big-b" || snap.Requests[0].UTXOs != 2 || snap.Requests[0].Identity != "id-big-b" {
		t.Fatalf("detail row: %+v", snap.Requests[0])
	}
	if len(ours) != 2 {
		t.Fatalf("ours: %+v", ours)
	}
	peers := map[string]int{}
	for _, o := range ours {
		peers[o.hash] = o.peers
	}
	if peers["small-b"] != 2 || peers["big-b"] != 4 {
		t.Fatalf("our peer counts: %v", peers)
	}
}

// A running request leaves the queue but still counts in the round summary;
// a group left with only running requests disappears from the queue.
func TestBuildMixpoolMovesRunningRequestsOut(t *testing.T) {
	now := time.Now()
	raw := rawMixpoolInfo{Epoch: testEpoch, NextEpoch: now.Add(9 * time.Minute).Unix(), Pairings: []rawMixPairing{
		pairing(1, req("a", 1, 1, utxo("aa", 0)), req("b", 2, 2, utxo("bb", 0))),
		pairing(0.5, req("c", 1, 0.6, utxo("cc", 0))),
	}}
	running := map[string]bool{"a": true, "c": true}
	b, err := buildMixpool(now, raw, map[outpointKey]bool{{"cc", 0}: true}, running, now.Add(-time.Minute).Unix())
	if err != nil {
		t.Fatal(err)
	}
	if len(b.snap.Groups) != 1 || b.snap.Groups[0].MixAmount != 1 || b.snap.Groups[0].Requests != 1 {
		t.Fatalf("queue groups: %+v", b.snap.Groups)
	}
	if b.snap.Totals != (MixpoolTally{Requests: 1, Outputs: 2, Input: 2}) || b.snap.Mine.Requests != 0 {
		t.Fatalf("queue totals %+v mine %+v", b.snap.Totals, b.snap.Mine)
	}
	if b.round.Totals != (MixpoolTally{Requests: 3, Outputs: 4, Input: 3.6}) || b.round.Mine.Requests != 1 || len(b.round.Groups) != 2 {
		t.Fatalf("round summary must count every request: %+v", b.round)
	}
	if r := b.snap.Running; r == nil || r.Requests != 2 || r.Mine.Requests != 1 || r.Mine.Input != 0.6 {
		t.Fatalf("running: %+v", b.snap.Running)
	}
	if len(b.ours) != 1 || b.ours[0].hash != "c" {
		t.Fatalf("ours must include running requests: %+v", b.ours)
	}
}

func TestBuildMixpoolSnapshotRejectsBadAmount(t *testing.T) {
	now := time.Now()
	raw := rawMixpoolInfo{Epoch: testEpoch, NextEpoch: now.Unix(), Pairings: []rawMixPairing{pairing(math.NaN(), req("x", 1, 1, utxo("aa", 0)))}}
	if _, err := buildMixpool(now, raw, nil, nil, 0); err == nil {
		t.Fatal("NaN mix amount accepted")
	}
	raw = rawMixpoolInfo{Epoch: testEpoch, NextEpoch: now.Unix(), Pairings: []rawMixPairing{pairing(1, req("x", 1, math.Inf(1), utxo("aa", 0)))}}
	if _, err := buildMixpool(now, raw, nil, nil, 0); err == nil {
		t.Fatal("infinite input accepted")
	}
}

func TestIsMethodNotFound(t *testing.T) {
	notFound := &dcrjson.RPCError{Code: dcrjson.ErrRPCMethodNotFound.Code, Message: "Method not found"}
	if !isMethodNotFound(fmt.Errorf("wrapped: %w", notFound)) {
		t.Fatal("wrapped method-not-found missed")
	}
	if isMethodNotFound(&dcrjson.RPCError{Code: dcrjson.ErrRPCInvalidParams.Code}) {
		t.Fatal("other RPC error treated as method-not-found")
	}
	if isMethodNotFound(errors.New("connection refused")) {
		t.Fatal("transport error treated as method-not-found")
	}
}

// tick builds a snapshot for the round at next and feeds it to the tracker.
func tick(t *testing.T, tr *mixTracker, now time.Time, next int64, locked map[outpointKey]bool, spent func(mixOutpoint) (bool, error), pairings ...rawMixPairing) []mixEvent {
	t.Helper()
	evs, err := tr.ingest(now, rawMixpoolInfo{Epoch: testEpoch, NextEpoch: next, Pairings: pairings}, locked, spent)
	if err != nil {
		t.Fatal(err)
	}
	return evs
}

func noSpent(mixOutpoint) (bool, error) {
	panic("spent must not be called")
}

func eventsText(evs []mixEvent) string {
	var b strings.Builder
	for _, e := range evs {
		b.WriteString(e.level + ": " + e.msg + "\n")
	}
	return b.String()
}

func TestMixTrackerClosesRoundOnEpochAdvance(t *testing.T) {
	now := time.Now()
	e := now.Add(5 * time.Minute).Unix()
	tr := newMixTracker()

	tick(t, tr, now, e, nil, noSpent, pairing(1, req("a", 1, 1, utxo("aa", 0))))
	tick(t, tr, now.Add(15*time.Second), e, nil, noSpent,
		pairing(1, req("a", 1, 1, utxo("aa", 0)), req("b", 1, 1, utxo("bb", 0))))
	if len(tr.rounds) != 0 {
		t.Fatalf("round closed before the epoch advanced: %+v", tr.rounds)
	}
	tick(t, tr, now.Add(6*time.Minute), e+testEpoch, nil, noSpent)
	if len(tr.rounds) != 1 {
		t.Fatalf("rounds: %+v", tr.rounds)
	}
	r := tr.rounds[0]
	if r.Epoch != e || r.Totals.Requests != 2 || len(r.Groups) != 1 || r.Groups[0].Requests != 2 {
		t.Fatalf("closed round must hold the last snapshot before the boundary: %+v", r)
	}
	if got := MixpoolSnapshot(tr.latest); got.NextEpoch != e+testEpoch {
		t.Fatalf("latest not updated: %+v", got)
	}
}

func TestMixTrackerResolvesOurRequests(t *testing.T) {
	cases := []struct {
		name       string
		spent      bool
		peers      int
		wantMixed  int
		wantNot    int
		wantLevel  string
		wantSubstr string
	}{
		{"mixed", true, 4, 1, 0, "info", "Mixed 1 request (2.68435456 DCR)"},
		{"not mixed, too few peers", false, 3, 0, 1, "warn", "not mixed in its round: 3 of 4 peers"},
		{"not mixed, enough peers", false, 4, 0, 1, "warn", "1 request (2.68435456 DCR) not mixed in its round"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Now()
			e := now.Add(3 * time.Minute).Unix()
			tr := newMixTracker()
			ours := map[outpointKey]bool{{"aa", 0}: true}
			reqs := []rawMixPairReq{req("mine", 1, 2.7, utxo("aa", 0))}
			for i := 1; i < tc.peers; i++ {
				reqs = append(reqs, req(fmt.Sprintf("peer%d", i), 1, 2.7, utxo(fmt.Sprintf("p%d", i), 0)))
			}
			evs := tick(t, tr, now, e, ours, noSpent, pairing(2.68435456, reqs...))
			if !strings.Contains(eventsText(evs), "Queued 1 request for the next round (2.68435456 DCR)") {
				t.Fatalf("queued event: %s", eventsText(evs))
			}
			// The round ran; the coins are no longer locked and the request
			// has left the pool.
			var asked []mixOutpoint
			spent := func(op mixOutpoint) (bool, error) {
				asked = append(asked, op)
				return tc.spent, nil
			}
			evs = tick(t, tr, now.Add(4*time.Minute), e+testEpoch, map[outpointKey]bool{}, spent)
			if len(asked) != 1 || asked[0] != (mixOutpoint{"aa", 0, 0}) {
				t.Fatalf("spent asked for %+v", asked)
			}
			r := tr.rounds[0]
			if r.Mixed != tc.wantMixed || r.NotMixed != tc.wantNot || r.Pending != 0 || r.Mine.Requests != 1 {
				t.Fatalf("round outcome: %+v", r)
			}
			if len(evs) != 1 || evs[0].level != tc.wantLevel || !strings.Contains(evs[0].msg, tc.wantSubstr) {
				t.Fatalf("events: %s", eventsText(evs))
			}
			if tc.peers >= mixing.MinPeers && strings.Contains(evs[0].msg, "peers") {
				t.Fatalf("peer note on a full group: %s", evs[0].msg)
			}
			if len(tr.pending) != 0 {
				t.Fatalf("pending left: %+v", tr.pending)
			}
		})
	}
}

func TestMixTrackerWaitsWhileLockedOrUnknown(t *testing.T) {
	now := time.Now()
	e := now.Add(2 * time.Minute).Unix()
	tr := newMixTracker()
	locked := map[outpointKey]bool{{"aa", 0}: true}
	tick(t, tr, now, e, locked, noSpent, pairing(1, req("mine", 1, 1, utxo("aa", 0))))

	// Round started, request gone from the pool, coins still locked: the mix
	// is in progress.
	if evs := tick(t, tr, now.Add(3*time.Minute), e+testEpoch, locked, noSpent); len(evs) != 0 {
		t.Fatalf("events while locked: %s", eventsText(evs))
	}
	failing := func(mixOutpoint) (bool, error) { return false, errors.New("dcrd down") }
	if evs := tick(t, tr, now.Add(4*time.Minute), e+testEpoch, map[outpointKey]bool{}, failing); len(evs) != 0 {
		t.Fatalf("events on a failed check: %s", eventsText(evs))
	}
	if tr.rounds[0].Pending != 1 || len(tr.pending) != 1 {
		t.Fatalf("request resolved too early: %+v %+v", tr.rounds[0], tr.pending)
	}
	spent := func(mixOutpoint) (bool, error) { return true, nil }
	tick(t, tr, now.Add(5*time.Minute), e+testEpoch, map[outpointKey]bool{}, spent)
	if tr.rounds[0].Mixed != 1 || tr.rounds[0].Pending != 0 {
		t.Fatalf("round after resolve: %+v", tr.rounds[0])
	}
}

func TestMixTrackerRequeueResolvesEarlierRound(t *testing.T) {
	now := time.Now()
	e := now.Add(time.Minute).Unix()
	tr := newMixTracker()
	locked := map[outpointKey]bool{{"aa", 0}: true}
	tick(t, tr, now, e, locked, noSpent, pairing(1, req("first", 1, 1, utxo("aa", 0))))
	evs := tick(t, tr, now.Add(2*time.Minute), e+testEpoch, locked, noSpent,
		pairing(1, req("second", 1, 1, utxo("aa", 0))))
	text := eventsText(evs)
	if !strings.Contains(text, "warn: 1 request (1 DCR) not mixed in its round: 1 of 4 peers") || !strings.Contains(text, "Queued 1 request") {
		t.Fatalf("requeue events: %s", text)
	}
	if tr.rounds[0].NotMixed != 1 || tr.rounds[0].Pending != 0 {
		t.Fatalf("earlier round: %+v", tr.rounds[0])
	}
	if p, ok := tr.pending["second"]; !ok || p.round != e+testEpoch || len(tr.pending) != 1 {
		t.Fatalf("pending: %+v", tr.pending)
	}
	// Seeing the same request again announces nothing new.
	if evs := tick(t, tr, now.Add(2*time.Minute+15*time.Second), e+testEpoch, locked, noSpent,
		pairing(1, req("second", 1, 1, utxo("aa", 0)))); len(evs) != 0 {
		t.Fatalf("repeat events: %s", eventsText(evs))
	}
}

func TestMixTrackerDropsStalePending(t *testing.T) {
	now := time.Now()
	e := now.Unix()
	tr := newMixTracker()
	locked := map[outpointKey]bool{{"aa", 0}: true}
	tick(t, tr, now, e, locked, noSpent, pairing(1, req("mine", 1, 1, utxo("aa", 0))))
	late := e + (mixpoolPendingRounds+1)*testEpoch
	tick(t, tr, now.Add(time.Hour), late, locked, noSpent)
	if len(tr.pending) != 0 {
		t.Fatalf("stale pending kept: %+v", tr.pending)
	}
}

func TestMixTrackerKeepsADayOfRounds(t *testing.T) {
	now := time.Now()
	e := now.Unix()
	tr := newMixTracker()
	total := mixpoolMaxRounds + 6
	for i := 0; i <= total; i++ {
		tick(t, tr, now.Add(time.Duration(i)*10*time.Minute), e+int64(i)*testEpoch, nil, noSpent)
	}
	if len(tr.rounds) != mixpoolMaxRounds {
		t.Fatalf("rounds kept: %d", len(tr.rounds))
	}
	if first := tr.rounds[0].Epoch; first != e+int64(total-mixpoolMaxRounds)*testEpoch {
		t.Fatalf("oldest round %d, want the newest %d kept", first, mixpoolMaxRounds)
	}
}

func TestMixTrackerWalletSwitchForgetsPending(t *testing.T) {
	now := time.Now()
	tr := newMixTracker()
	tr.setWallet("default")
	tick(t, tr, now, now.Unix(), map[outpointKey]bool{{"aa", 0}: true}, noSpent,
		pairing(1, req("mine", 1, 1, utxo("aa", 0))))
	tr.setWallet("default")
	if len(tr.pending) != 1 {
		t.Fatal("same wallet cleared pending")
	}
	tr.setWallet("other")
	if len(tr.pending) != 0 {
		t.Fatal("wallet switch kept pending")
	}
}

func TestMixTrackerUnavailableKeepsHistory(t *testing.T) {
	now := time.Now()
	e := now.Unix()
	tr := newMixTracker()
	if tr.latest.Available || tr.latest.Reason != MixpoolLoading {
		t.Fatalf("initial: %+v", tr.latest)
	}
	tick(t, tr, now, e, nil, noSpent)
	tick(t, tr, now.Add(10*time.Minute), e+testEpoch, nil, noSpent)
	tr.setUnavailable(now.Add(11*time.Minute), MixpoolUnsupported, "")
	if tr.latest.Available || tr.latest.Reason != MixpoolUnsupported || tr.latest.Groups == nil {
		t.Fatalf("unavailable: %+v", tr.latest)
	}
	if len(tr.rounds) != 1 {
		t.Fatal("history dropped when dcrd became unavailable")
	}
}

func TestMixTrackerWaitsForTheRoundToStart(t *testing.T) {
	now := time.Now()
	e := now.Add(8 * time.Minute).Unix()
	tr := newMixTracker()
	tick(t, tr, now, e, map[outpointKey]bool{{"aa", 0}: true}, noSpent,
		pairing(1, req("mine", 1, 1, utxo("aa", 0))))
	// Gone from the pool and unlocked before its round started: nothing to
	// report until the round has run.
	if evs := tick(t, tr, now.Add(time.Minute), e, map[outpointKey]bool{}, noSpent); len(evs) != 0 {
		t.Fatalf("resolved before the round: %s", eventsText(evs))
	}
	if len(tr.pending) != 1 {
		t.Fatalf("pending: %+v", tr.pending)
	}
}

// Pair requests name no round: the ones that went into a round stay in the
// pool until their mix spends them, and must not count toward the next round.
func TestMixTrackerSeparatesTheRunningRound(t *testing.T) {
	now := time.Now()
	e := now.Add(time.Minute).Unix()
	tr := newMixTracker()
	ours := map[outpointKey]bool{{"aa", 0}: true}
	ready := pairing(0.67108864,
		req("mine", 2, 2, utxo("aa", 0)), req("p1", 1, 1, utxo("b1", 0)),
		req("p2", 1, 1, utxo("b2", 0)), req("p3", 1, 1, utxo("b3", 0)))
	lonely := pairing(2.68435456, req("solo", 1, 3, utxo("cc", 0)))
	tick(t, tr, now, e, ours, noSpent, ready, lonely)

	// The round started; its requests are still in the pool, mixing, and a
	// new request arrived for the next round.
	late := pairing(0.67108864,
		req("mine", 2, 2, utxo("aa", 0)), req("p1", 1, 1, utxo("b1", 0)),
		req("p2", 1, 1, utxo("b2", 0)), req("p3", 1, 1, utxo("b3", 0)),
		req("new", 1, 1, utxo("dd", 0)))
	tick(t, tr, now.Add(90*time.Second), e+testEpoch, ours, noSpent, late, lonely)
	snap := tr.latest
	if snap.Running == nil || snap.Running.Epoch != e || snap.Running.Requests != 4 || snap.Running.Outputs != 5 ||
		snap.Running.Mine != (MixpoolTally{Requests: 1, Outputs: 2, Input: 2}) {
		t.Fatalf("running: %+v", snap.Running)
	}
	if snap.Totals.Requests != 2 || snap.Mine.Requests != 0 || len(snap.Groups) != 2 {
		t.Fatalf("queue must hold only the new and the waiting request: %+v", snap)
	}
	for _, g := range snap.Groups {
		if g.Requests != 1 || g.EnoughPeers {
			t.Fatalf("queued group: %+v", g)
		}
	}
	if len(snap.Requests) != 2 {
		t.Fatalf("details must leave out the running round: %+v", snap.Requests)
	}
	// Our request is still mixing, so nothing is resolved yet.
	if len(tr.pending) != 1 || tr.rounds[0].Pending != 1 || tr.pending["mine"].peers != 4 {
		t.Fatalf("pending: %+v round %+v", tr.pending, tr.rounds[0])
	}

	// The mix was published: its requests leave the pool and the coins are spent.
	spent := func(mixOutpoint) (bool, error) { return true, nil }
	evs := tick(t, tr, now.Add(3*time.Minute), e+testEpoch, map[outpointKey]bool{}, spent,
		pairing(0.67108864, req("new", 1, 1, utxo("dd", 0))), lonely)
	if tr.latest.Running != nil || tr.running != nil {
		t.Fatalf("running kept after the drain: %+v", tr.latest.Running)
	}
	if tr.latest.Totals.Requests != 2 || tr.rounds[0].Mixed != 1 {
		t.Fatalf("after drain: %+v round %+v", tr.latest.Totals, tr.rounds[0])
	}
	if !strings.Contains(eventsText(evs), "Mixed 1 request (1.34217728 DCR)") {
		t.Fatalf("events: %s", eventsText(evs))
	}
	// The next boundary closes a round from all requests, not the filtered view.
	tick(t, tr, now.Add(11*time.Minute), e+2*testEpoch, map[outpointKey]bool{}, noSpent)
	if r := tr.rounds[1]; r.Epoch != e+testEpoch || r.Totals.Requests != 2 {
		t.Fatalf("second round: %+v", r)
	}
}

func TestClassifyMixpoolErr(t *testing.T) {
	notFound := &dcrjson.RPCError{Code: dcrjson.ErrRPCMethodNotFound.Code, Message: "Method not found"}
	if r, m := classifyMixpoolErr(fmt.Errorf("x: %w", notFound)); r != MixpoolUnsupported || m != "" {
		t.Fatalf("method not found: %q %q", r, m)
	}
	failed := &dcrjson.RPCError{Code: dcrjson.ErrRPCNoTxInfo, Message: "No information available about transaction ab"}
	if r, m := classifyMixpoolErr(failed); r != MixpoolErrored || m != failed.Message {
		t.Fatalf("rpc error: %q %q", r, m)
	}
	if r, m := classifyMixpoolErr(errors.New("dial tcp: connection refused")); r != MixpoolUnreachable || m != "" {
		t.Fatalf("transport: %q %q", r, m)
	}
	tr := newMixTracker()
	tr.setUnavailable(time.Now(), MixpoolErrored, failed.Message)
	if tr.latest.Reason != MixpoolErrored || tr.latest.Error != failed.Message || tr.latest.Available {
		t.Fatalf("snapshot: %+v", tr.latest)
	}
}
