// Copyright (c) 2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"dcrpulse/internal/types"

	"github.com/decred/dcrd/rpcclient/v8"
	"github.com/decred/dcrd/wire"
)

// spendHeight is the TVI block of the mainnet fixture with one treasury spend;
// the fake dcrd serves it there and a plain block everywhere else.
const (
	spendHeight    = 1080576
	spendTxHash    = "9f65d78531acd1603fb82b985409bc63977bce03106564c0361d25f76d7da864"
	scanTBaseAtoms = 54683468 // Every fake block's treasurybase, as the fixture's
)

// scanEpoch is the fake time of the activation block; block h follows a
// minute per height.
var scanEpoch = time.Now().Add(-48 * time.Hour).Unix()

func scanBlockTime(h int64) int64 { return scanEpoch + 60*(h-TreasuryActivationHeight) }

func cloneScan(s treasuryScan) treasuryScan {
	if p := s.payments; p != nil {
		c := *p
		c.TSpends = append([]types.TSpendHistory(nil), p.TSpends...)
		s.payments = &c
	}
	if f := s.flows; f != nil {
		c := *f
		c.TAdds = append([]types.TreasuryTAdd(nil), f.TAdds...)
		c.TBaseByMonth = maps.Clone(f.TBaseByMonth)
		s.flows = &c
	}
	return s
}

func scanSnapshot() treasuryScan {
	scanMutex.RLock()
	defer scanMutex.RUnlock()
	return cloneScan(scan)
}

func setScan(s treasuryScan) {
	scanMutex.Lock()
	defer scanMutex.Unlock()
	scan = s
}

// seedScan puts a finished earlier scan in place, restored when the test ends.
func seedScan(t *testing.T) treasuryScan {
	t.Helper()
	old := scanSnapshot()
	t.Cleanup(func() { setScan(old) })
	networkMu.Lock()
	oldNet := networkVal
	networkVal = "mainnet"
	networkMu.Unlock()
	t.Cleanup(func() { networkMu.Lock(); networkVal = oldNet; networkMu.Unlock() })
	s := treasuryScan{kind: ScanFlows, phase: ScanFlows, from: 599990, current: 600000, tip: 600100, failed: 1,
		tspendFound: 1, taddFound: 1,
		payments: &types.TreasuryPaymentsResults{FromHeight: 599990, ToHeight: 600100,
			TSpends: []types.TSpendHistory{{TxHash: "prior"}}},
		flows: &types.TreasuryFlowsResults{FromHeight: 599990, ToHeight: 599999,
			TAdds: []types.TreasuryTAdd{{TxHash: "prior add"}}, TBaseByMonth: map[string]int64{"prior": 7}}}
	setScan(s)
	return cloneScan(s)
}

func awaitTreasuryScan(t *testing.T) treasuryScan {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if s := scanSnapshot(); !s.running {
			return s
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("scan did not release its running flag")
	return treasuryScan{}
}

// treasuryRPC serves a fake dcrd at tip and returns the heights whose hash was
// asked for, in order. hook can hold, fail or override any request.
func treasuryRPC(t *testing.T, tip int64, hook func(string, int64) (any, bool)) func() []int64 {
	t.Helper()
	spendBlock, spendUpdates := mainnetTSpendBlock(t)
	var buf bytes.Buffer
	if err := spendBlock.Serialize(&buf); err != nil {
		t.Fatal(err)
	}
	spendHex := hex.EncodeToString(buf.Bytes())

	var mu sync.Mutex
	var heights []int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			ID     json.RawMessage
			Method string
			Params []json.RawMessage
		}
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			t.Error(err)
			return
		}
		var h int64
		switch q.Method {
		case "getblockhash":
			json.Unmarshal(q.Params[0], &h)
			mu.Lock()
			heights = append(heights, h)
			mu.Unlock()
		case "gettreasurybalance", "getblockheader", "getblock":
			var hash string
			json.Unmarshal(q.Params[0], &hash)
			h, _ = strconv.ParseInt(strings.TrimLeft(hash, "0"), 16, 64)
		}
		var result any
		var rpcErr any
		override := false
		if hook != nil {
			result, override = hook(q.Method, h)
		}
		if err, ok := result.(error); ok {
			rpcErr = map[string]any{"code": -1, "message": err.Error()}
			result = nil
		}
		if !override {
			switch q.Method {
			case "getblockcount":
				result = tip
			case "getblockhash":
				result = fmt.Sprintf("%064x", h)
			case "gettreasurybalance":
				updates := []int64{scanTBaseAtoms}
				if h == spendHeight {
					updates = spendUpdates
				}
				result = map[string]any{"hash": fmt.Sprintf("%064x", h), "height": h, "balance": 0, "updates": updates}
			case "getblockheader":
				hdr := wire.BlockHeader{Height: uint32(h), Timestamp: time.Unix(scanBlockTime(h), 0)}
				b, _ := hdr.Bytes()
				result = hex.EncodeToString(b)
			case "getblock":
				if h != spendHeight {
					t.Errorf("read the whole block %d, which has no treasury spend", h)
				}
				result = spendHex
			default:
				t.Errorf("unexpected RPC %s", q.Method)
			}
		}

		json.NewEncoder(w).Encode(map[string]any{"id": q.ID, "result": result, "error": rpcErr})
	}))
	t.Cleanup(srv.Close)
	c, err := rpcclient.New(&rpcclient.ConnConfig{Host: strings.TrimPrefix(srv.URL, "http://"), User: "u", Pass: "p", HTTPPostMode: true, DisableTLS: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Shutdown)
	withDcrdClient(t, c)
	return func() []int64 { mu.Lock(); defer mu.Unlock(); return append([]int64(nil), heights...) }
}

func TestTreasuryPaymentsScanReadsOnlyTheVoteBlocks(t *testing.T) {
	seedScan(t)
	reads := treasuryRPC(t, 1081000, nil)
	if err := TriggerTreasuryScan(context.Background(), ScanPayments, 1079999, 0); err != nil {
		t.Fatal(err)
	}
	s := awaitTreasuryScan(t)
	if want := []int64{1080000, 1080288, 1080576, 1080864}; !reflect.DeepEqual(reads(), want) {
		t.Fatalf("read blocks %v, want the TVI blocks %v", reads(), want)
	}
	r := GetScanResults()
	if r.Kind != "payments" || r.Flows != nil || r.Payments == nil {
		t.Fatalf("results %+v", r)
	}
	p := r.Payments
	if p.FromHeight != 1079999 || p.ToHeight != 1081000 || len(p.TSpends) != 1 ||
		p.TSpends[0].TxHash != spendTxHash || p.TSpends[0].BlockHeight != spendHeight {
		t.Fatalf("payments %+v", p)
	}
	prog, _ := GetScanProgress()
	if s.failed != 0 || prog.TSpendFound != 1 || prog.Phase != "payments" || prog.CurrentHeight != 1081000 || prog.Progress != 100 {
		t.Fatalf("progress %+v", prog)
	}
}

func TestTreasuryFlowsScanBringsThePaymentsUpFirst(t *testing.T) {
	seedScan(t)
	const from, tip = 1080570, 1080580
	reads := treasuryRPC(t, tip, nil)
	if err := TriggerTreasuryScan(context.Background(), ScanFlows, from, from); err != nil {
		t.Fatal(err)
	}
	awaitTreasuryScan(t)
	want := []int64{spendHeight}
	for h := int64(from); h <= tip; h++ {
		want = append(want, h)
	}
	if !reflect.DeepEqual(reads(), want) {
		t.Fatalf("read blocks %v, want %v", reads(), want)
	}

	r := GetScanResults()
	if r.Kind != "flows" || r.Payments == nil || r.Flows == nil {
		t.Fatalf("results %+v", r)
	}
	if p := r.Payments; p.FromHeight != from || p.ToHeight != tip || len(p.TSpends) != 1 || p.TSpends[0].TxHash != spendTxHash {
		t.Fatalf("payments %+v", p)
	}
	block, _ := mainnetTSpendBlock(t)
	wantTBase := map[string]int64{}
	for h := int64(from); h <= tip; h++ {
		at := scanBlockTime(h)
		if h == spendHeight {
			at = block.Header.Timestamp.Unix()
		}
		wantTBase[flowMonth(at)] += scanTBaseAtoms
	}
	f := r.Flows
	if f.FromHeight != from || f.ToHeight != tip || len(f.TAdds) != 0 || !reflect.DeepEqual(f.TBaseByMonth, wantTBase) {
		t.Fatalf("flows %+v, want block reward %v", f, wantTBase)
	}
	prog, _ := GetScanProgress()
	if prog.Phase != "flows" || prog.TSpendFound != 1 || prog.FromHeight != from || prog.Progress != 100 {
		t.Fatalf("progress %+v", prog)
	}
}

func TestTreasuryFlowsScanSkipsCurrentPayments(t *testing.T) {
	seedScan(t)
	act := int64(TreasuryActivationHeight)
	reads := treasuryRPC(t, act+2, nil)
	if err := TriggerTreasuryScan(context.Background(), ScanFlows, act+3, act); err != nil {
		t.Fatal(err)
	}
	awaitTreasuryScan(t)
	if want := []int64{act, act + 1, act + 2}; !reflect.DeepEqual(reads(), want) {
		t.Fatalf("read blocks %v, want %v", reads(), want)
	}
	if r := GetScanResults(); r.Payments != nil || r.Flows == nil || r.Flows.ToHeight != act+2 {
		t.Fatalf("results %+v", r)
	}
}

func TestTreasuryScanUpToDateStartsNothing(t *testing.T) {
	for _, tc := range []struct {
		kind                    ScanKind
		paymentsFrom, flowsFrom int64
	}{{ScanPayments, 600001, 0}, {ScanFlows, 600001, 600001}} {
		t.Run(string(tc.kind), func(t *testing.T) {
			before := seedScan(t)
			reads := treasuryRPC(t, 600000, nil)
			err := TriggerTreasuryScan(context.Background(), tc.kind, tc.paymentsFrom, tc.flowsFrom)
			if !errors.Is(err, ErrScanUpToDate) {
				t.Fatalf("got %v", err)
			}
			if !reflect.DeepEqual(scanSnapshot(), before) || len(reads()) != 0 {
				t.Fatalf("an up to date request changed state or read %v", reads())
			}
		})
	}
}

func TestTreasuryScanRejectsWithoutMutation(t *testing.T) {
	before := seedScan(t)
	reads := treasuryRPC(t, 600000, nil)
	if err := TriggerTreasuryScan(context.Background(), "everything", 0, 0); !errors.Is(err, ErrUnknownScanKind) {
		t.Fatalf("unknown kind: %v", err)
	}
	for _, h := range []int64{600002, math.MaxInt64 - 287, math.MaxInt64 - 1, math.MaxInt64} {
		if err := TriggerTreasuryScan(context.Background(), ScanPayments, h, 0); !errors.Is(err, ErrInvalidScanHeight) {
			t.Fatalf("payments from %d: %v", h, err)
		}
		if err := TriggerTreasuryScan(context.Background(), ScanFlows, 600001, h); !errors.Is(err, ErrInvalidScanHeight) {
			t.Fatalf("flows from %d: %v", h, err)
		}
	}
	if !reflect.DeepEqual(scanSnapshot(), before) {
		t.Fatalf("rejection changed state: %+v", scanSnapshot())
	}
	if got := reads(); len(got) != 0 {
		t.Fatalf("invalid scan read blocks %v", got)
	}
}

func TestTreasuryScanAdmissionFailuresPreserveState(t *testing.T) {
	for _, mode := range []string{"nil client", "RPC error", "negative tip", "tip below activation", "cancelled", "deadline"} {
		t.Run(mode, func(t *testing.T) {
			before := seedScan(t)
			ctx := context.Background()
			var cancel context.CancelFunc
			switch mode {
			case "nil client":
				withDcrdClient(t, nil)
			case "RPC error":
				treasuryRPC(t, 600000, func(m string, _ int64) (any, bool) { return errors.New("offline"), true })
			case "negative tip":
				treasuryRPC(t, -1, nil)
			case "tip below activation":
				treasuryRPC(t, TreasuryActivationHeight-1, nil)
			case "cancelled":
				treasuryRPC(t, 600000, nil)
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			case "deadline":
				treasuryRPC(t, 600000, nil)
				ctx, cancel = context.WithDeadline(ctx, time.Now().Add(-time.Second))
				defer cancel()
			}
			if err := TriggerTreasuryScan(ctx, ScanFlows, 0, 0); err == nil {
				t.Fatal("expected admission failure")
			}
			if got := scanSnapshot(); !reflect.DeepEqual(got, before) {
				t.Fatalf("failure changed state: %+v", got)
			}
		})
	}
}

func TestTreasuryFlowsScanRanges(t *testing.T) {
	act := int64(TreasuryActivationHeight)
	for _, tc := range []struct {
		name       string
		start, tip int64
		want       []int64
	}{
		{"default", 0, act + 2, []int64{act, act + 1, act + 2}}, {"negative", -10, act + 1, []int64{act, act + 1}},
		{"below activation", 1, act, []int64{act}}, {"inside", act + 5, act + 7, []int64{act + 5, act + 6, act + 7}},
		{"tip", act + 9, act + 9, []int64{act + 9}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			seedScan(t)
			reads := treasuryRPC(t, tc.tip, nil)
			for i := 0; i < 2; i++ {
				if err := TriggerTreasuryScan(context.Background(), ScanFlows, tc.tip+1, tc.start); err != nil {
					t.Fatal(err)
				}
				s := awaitTreasuryScan(t)
				if s.current != tc.tip || s.tip != tc.tip || s.failed != 0 || s.tspendFound != 0 || s.payments != nil {
					t.Fatalf("bad state %+v", s)
				}
				wantTBase := map[string]int64{}
				for _, h := range tc.want {
					wantTBase[flowMonth(scanBlockTime(h))] += scanTBaseAtoms
				}
				r := GetScanResults()
				if r.Flows.FromHeight != tc.want[0] || r.Flows.ToHeight != tc.tip ||
					len(r.Flows.TAdds) != 0 || !reflect.DeepEqual(r.Flows.TBaseByMonth, wantTBase) {
					t.Fatalf("results not replaced correctly: %+v", r.Flows)
				}
			}
			want := append(append([]int64(nil), tc.want...), tc.want...)
			if !reflect.DeepEqual(reads(), want) {
				t.Fatalf("reads %v want %v", reads(), want)
			}
		})
	}
}

func TestTreasuryFlowsScanCountsEachBlockInItsOwnMonth(t *testing.T) {
	seedScan(t)
	act := int64(TreasuryActivationHeight)
	// The first block whose time falls in the month after activation's.
	next := act + (nextMonthStart(scanBlockTime(act))-scanBlockTime(act)+59)/60
	treasuryRPC(t, next+1, nil)
	if err := TriggerTreasuryScan(context.Background(), ScanFlows, next+2, next-2); err != nil {
		t.Fatal(err)
	}
	awaitTreasuryScan(t)
	got := GetScanResults().Flows.TBaseByMonth
	want := map[string]int64{
		flowMonth(scanBlockTime(next - 1)): 2 * scanTBaseAtoms,
		flowMonth(scanBlockTime(next)):     2 * scanTBaseAtoms,
	}
	if len(want) != 2 || !reflect.DeepEqual(got, want) {
		t.Fatalf("block reward by month = %v, want %v", got, want)
	}
}

func TestTreasuryFlowsScanStopsAtAnUnreadableBlock(t *testing.T) {
	seedScan(t)
	first := int64(TreasuryActivationHeight + 10)
	reads := treasuryRPC(t, first+5, func(m string, h int64) (any, bool) {
		if m == "getblockhash" && h == first+1 {
			return errors.New("unread block"), true
		}
		return nil, false
	})
	if err := TriggerTreasuryScan(context.Background(), ScanFlows, first+6, first); err != nil {
		t.Fatal(err)
	}
	s := awaitTreasuryScan(t)
	want := []int64{first, first + 1, first + 1, first + 1}
	if !reflect.DeepEqual(reads(), want) || s.failed != 1 {
		t.Fatalf("reads=%v state=%+v", reads(), s)
	}
	f := GetScanResults().Flows
	if f.ToHeight != first || f.TBaseByMonth[flowMonth(scanBlockTime(first))] != scanTBaseAtoms {
		t.Fatalf("results %+v, want only block %d", f, first)
	}
}

func TestTreasuryPaymentsStopEndsTheScan(t *testing.T) {
	seedScan(t)
	reads := treasuryRPC(t, 1081000, func(m string, h int64) (any, bool) {
		if m == "getblockhash" && h == 1080864 {
			return errors.New("unread block"), true
		}
		return nil, false
	})
	if err := TriggerTreasuryScan(context.Background(), ScanFlows, 1080000, 1080000); err != nil {
		t.Fatal(err)
	}
	s := awaitTreasuryScan(t)
	want := []int64{1080000, 1080288, 1080576, 1080864, 1080864, 1080864}
	if !reflect.DeepEqual(reads(), want) || s.failed != 1 {
		t.Fatalf("reads=%v state=%+v", reads(), s)
	}
	r := GetScanResults()
	if r.Flows != nil || r.Payments.ToHeight != 1080863 || len(r.Payments.TSpends) != 1 {
		t.Fatalf("results %+v", r)
	}
}

func TestTreasuryScanWithoutChainParamsReadsNothing(t *testing.T) {
	seedScan(t)
	reads := treasuryRPC(t, 600000, nil)
	networkMu.Lock()
	networkVal = "nowhere"
	networkMu.Unlock()
	if err := TriggerTreasuryScan(context.Background(), ScanFlows, 599000, 599000); err != nil {
		t.Fatal(err)
	}
	s := awaitTreasuryScan(t)
	if s.failed != 1 || len(reads()) != 0 || s.payments != nil || s.flows != nil {
		t.Fatalf("reads=%v state=%+v", reads(), s)
	}
	if p, _ := GetScanProgress(); !strings.Contains(p.Message, "could not be read") {
		t.Fatalf("progress %+v", p)
	}
}

func TestTreasuryScanTransientRetry(t *testing.T) {
	seedScan(t)
	attempt := 0
	reads := treasuryRPC(t, 552672, func(m string, _ int64) (any, bool) {
		if m == "getblockhash" {
			attempt++
			if attempt == 1 {
				return errors.New("transient"), true
			}
		}
		return nil, false
	})
	if err := TriggerTreasuryScan(context.Background(), ScanPayments, 552672, 0); err != nil {
		t.Fatal(err)
	}
	s := awaitTreasuryScan(t)
	if len(reads()) != 2 || s.failed != 0 || GetScanResults().Payments.ToHeight != 552672 {
		t.Fatalf("retry failed: %+v", s)
	}
}

func TestTreasuryScanConcurrentAdmissionAndDetachedWorker(t *testing.T) {
	seedScan(t)
	arrived := make(chan struct{}, 2)
	releaseTip := make(chan struct{})
	releaseBlock := make(chan struct{})
	blockEntered := make(chan struct{}, 1)
	var tipOnce, blockOnce sync.Once
	defer tipOnce.Do(func() { close(releaseTip) })
	defer blockOnce.Do(func() { close(releaseBlock) })
	treasuryRPC(t, 552672, func(m string, _ int64) (any, bool) {
		switch m {
		case "getblockcount":
			arrived <- struct{}{}
			<-releaseTip
		case "getblockhash":
			blockEntered <- struct{}{}
			<-releaseBlock
		}
		return nil, false
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() { results <- TriggerTreasuryScan(ctx, ScanPayments, 552672, 0) }()
	}
	select {
	case <-arrived:
	case <-time.After(time.Second):
		t.Fatal("tip lookup did not start")
	}
	// rpcclient serializes HTTP requests. While its first lookup is held,
	// progress must remain readable and the second admission may queue.
	readable := make(chan struct{})
	go func() { scanSnapshot(); close(readable) }()
	select {
	case <-readable:
	case <-time.After(time.Second):
		t.Fatal("admission held the state mutex during RPC")
	}

	tipOnce.Do(func() { close(releaseTip) })
	successes := 0
	for i := 0; i < 2; i++ {
		select {
		case err := <-results:
			if err == nil {
				successes++
			} else if !strings.Contains(err.Error(), "already in progress") {
				t.Fatal(err)
			}
		case <-time.After(time.Second):
			t.Fatal("admission blocked")
		}
	}
	if successes != 1 {
		t.Fatalf("%d scans admitted", successes)
	}
	<-blockEntered
	cancel()
	before := scanSnapshot()
	if err := TriggerTreasuryScan(context.Background(), ScanFlows, 552672, 552672); err == nil {
		t.Fatal("accepted during active scan")
	}
	if !reflect.DeepEqual(scanSnapshot(), before) {
		t.Fatal("busy request changed state")
	}
	blockOnce.Do(func() { close(releaseBlock) })
	s := awaitTreasuryScan(t)
	if s.failed != 0 || GetScanResults().Payments.ToHeight != 552672 {
		t.Fatalf("request cancellation killed accepted worker: %+v", s)
	}
}

func TestTreasuryScanPendingTipDeadline(t *testing.T) {
	before := seedScan(t)
	release := make(chan struct{})
	var once sync.Once
	defer once.Do(func() { close(release) })
	entered := make(chan struct{})
	treasuryRPC(t, 600000, func(m string, _ int64) (any, bool) {
		if m == "getblockcount" {
			close(entered)
			<-release
		}
		return nil, false
	})
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- TriggerTreasuryScan(ctx, ScanPayments, 552672, 0) }()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("tip lookup missing")
	}
	select {
	case err := <-done:
		if !errors.Is(err, rpcclient.ErrRequestCanceled) || !errors.Is(ctx.Err(), context.DeadlineExceeded) {
			t.Fatalf("got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("tip lookup ignored deadline")
	}
	if !reflect.DeepEqual(scanSnapshot(), before) {
		t.Fatal("timeout changed scan state")
	}
	once.Do(func() { close(release) })
}
