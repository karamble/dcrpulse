// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package mcp

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"dcrpulse/internal/middleware"
	"dcrpulse/internal/types"
)

// vspAllowanceRun numbers the allowance a run takes, since a bucket lives by
// name for the whole process.
var vspAllowanceRun atomic.Int64

func withVSPLists(t *testing.T, used, registry []types.VSPInfo) {
	t.Helper()
	prevUsed, prevRegistry := usedVSPs, registryVSPs
	usedVSPs = func(context.Context) ([]types.VSPInfo, error) { return used, nil }
	registryVSPs = func(context.Context) ([]types.VSPInfo, error) { return registry, nil }
	t.Cleanup(func() { usedVSPs, registryVSPs = prevUsed, prevRegistry })
}

// A maintenance run hands tickets and their fee to the VSP it names, outside
// the caps, so it takes only a VSP the wallet already uses. Buying a ticket,
// which the caps and the approval do cover, may still pick one from the
// registry.
func TestMaintenanceRunTakesOnlyAUsedVSP(t *testing.T) {
	withVSPLists(t,
		[]types.VSPInfo{{Host: "https://mine.example", PubKey: "minekey"}},
		[]types.VSPInfo{{Host: "https://mine.example", PubKey: "minekey"}, {Host: "https://other.example", PubKey: "otherkey"}},
	)
	ctx := context.Background()

	if v, err := resolveUsedVSP(ctx, "mine.example", "minekey"); err != nil || v.Host != "https://mine.example" {
		t.Fatalf("the wallet's own VSP: %+v %v", v, err)
	}
	if _, err := resolveUsedVSP(ctx, "https://other.example", "otherkey"); err == nil || !strings.Contains(err.Error(), "staking_used_vsps") {
		t.Fatalf("a registry VSP the wallet never used: %v, want a refusal naming staking_used_vsps", err)
	}
	if _, err := resolveUsedVSP(ctx, "https://mine.example", "wrongkey"); err == nil {
		t.Fatal("the wallet's VSP under another key was accepted")
	}
	if _, err := resolveUsedVSP(ctx, "", "minekey"); err == nil {
		t.Fatal("an empty host was accepted")
	}

	if _, err := resolveKnownVSP(ctx, "https://other.example", "otherkey"); err != nil {
		t.Fatalf("a purchase may still name a registry VSP: %v", err)
	}
}

// The tools refuse a registry VSP with a denied audit row and never reach the
// wallet.
func TestMaintenanceToolsRefuseARegistryVSP(t *testing.T) {
	const id = "vsp-maint-used-only"
	withVSPLists(t, nil, []types.VSPInfo{{Host: "https://other.example", PubKey: "otherkey"}})
	useTempAuditFile(t)
	grants.set(id, GrantSpec{WriteScopes: []string{scopeStaking}, Accounts: []uint32{0}}, time.Now())
	t.Cleanup(func() { grants.revoke(id) })
	a := testAgent(id, "staker", map[string]bool{"staking": true})

	for _, tool := range []string{"staking_sync_failed_vsp_tickets", "staking_process_unmanaged_vsp_tickets"} {
		allowance := middleware.Allowance{Name: fmt.Sprintf("%s-%d", t.Name(), vspAllowanceRun.Add(1)), Every: time.Minute, Burst: 1}
		_, err := vspMaintenanceRun(context.Background(), a, tool, allowance, vspTicketMaintenanceInput{
			VSPHost: "https://other.example", VSPPubkey: "otherkey",
		}, func(context.Context, uint32, []byte) (*types.SyncFailedVSPTicketsResponse, error) {
			t.Fatalf("%s reached the wallet with a VSP the wallet never used", tool)
			return nil, nil
		})
		if err == nil || !strings.Contains(err.Error(), "staking_used_vsps") {
			t.Errorf("%s: %v, want a refusal naming staking_used_vsps", tool, err)
		}
		if n := deniedRows(id, tool); n != 1 {
			t.Errorf("%s: %d denied audit rows, want 1", tool, n)
		}
	}
}
