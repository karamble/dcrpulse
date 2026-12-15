// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package mcp

import (
	"testing"

	"dcrpulse/internal/services"
)

func TestMixpoolResultDropsRequestRows(t *testing.T) {
	snap := services.MixpoolSnapshot{
		Available: true,
		Groups:    []services.MixpoolGroup{{MixAmount: 1, Requests: 2}},
		Requests:  []services.MixpoolRequest{{Hash: "a"}, {Hash: "b"}},
	}
	rounds := []services.MixRound{{Epoch: 1}, {Epoch: 2}}
	got := mixpoolResult(snap, rounds)
	if got.Pool.Requests != nil {
		t.Fatalf("request rows kept: %+v", got.Pool.Requests)
	}
	if len(got.Pool.Groups) != 1 || got.Pool.Groups[0].Requests != 2 || !got.Pool.Available {
		t.Fatalf("pool changed: %+v", got.Pool)
	}
	if len(got.Rounds) != 2 || got.Rounds[1].Epoch != 2 {
		t.Fatalf("rounds: %+v", got.Rounds)
	}
	if len(snap.Requests) != 2 {
		t.Fatal("caller's snapshot modified")
	}
}
