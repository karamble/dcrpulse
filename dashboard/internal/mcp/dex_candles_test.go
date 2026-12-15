// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package mcp

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"
)

type testCandle struct {
	StartStamp uint64 `json:"startStamp"`
	EndStamp   uint64 `json:"endStamp"`
	EndRate    uint64 `json:"endRate"`
}

type testCandles struct {
	Dur     string       `json:"dur"`
	Ms      uint64       `json:"ms"`
	Candles []testCandle `json:"candles"`
}

// hourlyCandles builds n hourly candles, oldest first, the newest ending now.
// Each candle's endRate is its index, so the survivors can be named.
func hourlyCandles(t *testing.T, n int, now time.Time) json.RawMessage {
	t.Helper()
	p := testCandles{Dur: "1h", Ms: uint64(time.Hour.Milliseconds())}
	for i := 0; i < n; i++ {
		end := now.Add(-time.Duration(n-1-i) * time.Hour)
		p.Candles = append(p.Candles, testCandle{
			StartStamp: uint64(end.Add(-time.Hour).UnixMilli()),
			EndStamp:   uint64(end.UnixMilli()),
			EndRate:    uint64(i),
		})
	}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func trimmed(t *testing.T, raw json.RawMessage, since int64, count int) testCandles {
	t.Helper()
	out, err := trimCandles(raw, since, count)
	if err != nil {
		t.Fatalf("trimCandles: %v", err)
	}
	var p testCandles
	if err := json.Unmarshal(out, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func rates(p testCandles) []uint64 {
	out := make([]uint64, 0, len(p.Candles))
	for _, c := range p.Candles {
		out = append(out, c.EndRate)
	}
	return out
}

func sameRates(got []uint64, want ...uint64) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func TestTrimCandlesWithoutLimitsReturnsThePayload(t *testing.T) {
	raw := hourlyCandles(t, 5, time.Now())
	out, err := trimCandles(raw, 0, 0)
	if err != nil || !bytes.Equal(out, raw) {
		t.Fatalf("got %s (%v), want the payload unchanged", out, err)
	}
}

func TestTrimCandlesKeepsTheNewestCount(t *testing.T) {
	p := trimmed(t, hourlyCandles(t, 10, time.Now()), 0, 3)
	if got := rates(p); !sameRates(got, 7, 8, 9) {
		t.Fatalf("candles %v, want the newest three, oldest first: [7 8 9]", got)
	}
	if p.Dur != "1h" || p.Ms != uint64(time.Hour.Milliseconds()) {
		t.Errorf("dur %q ms %d, want them passed through", p.Dur, p.Ms)
	}
	if got := rates(trimmed(t, hourlyCandles(t, 2, time.Now()), 0, 5)); !sameRates(got, 0, 1) {
		t.Errorf("count above the set: %v, want all of [0 1]", got)
	}
}

func TestTrimCandlesDropsThoseEndedBeforeSince(t *testing.T) {
	now := time.Now()
	raw := hourlyCandles(t, 10, now)
	// Candles 7, 8 and 9 end within the last two and a half hours.
	since := now.Add(-150 * time.Minute).Unix()
	if got := rates(trimmed(t, raw, since, 0)); !sameRates(got, 7, 8, 9) {
		t.Fatalf("since: %v, want [7 8 9]", got)
	}
	if got := rates(trimmed(t, raw, since, 2)); !sameRates(got, 8, 9) {
		t.Fatalf("since and count: %v, want [8 9]", got)
	}
}

func TestTrimCandlesRefusesMalformedPayloads(t *testing.T) {
	for _, raw := range []string{`[1,2]`, `{"candles":"no"}`, `{"candles":[{"endStamp":"x"}]}`} {
		if out, err := trimCandles(json.RawMessage(raw), time.Now().Unix(), 1); err == nil {
			t.Errorf("%s: got %s, want an error", raw, out)
		}
	}
}
