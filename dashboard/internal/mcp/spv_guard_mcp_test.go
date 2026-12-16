// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestNodeToolsSayTheyNeedTheFullNodeInSPV(t *testing.T) {
	prev := dcrdOff
	dcrdOff = func() bool { return true }
	t.Cleanup(func() { dcrdOff = prev })

	cs := connectTo(t, testAgent("spv-agent", "spv", map[string]bool{"node": true}))
	out, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "node_status", Arguments: map[string]any{}})
	if err != nil {
		t.Fatalf("transport error: %v", err)
	}
	if !out.IsError || !strings.Contains(resultText(out), "needs the full node") {
		t.Errorf("node_status in SPV: %q, want the full-node refusal", resultText(out))
	}
	out, err = cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "capabilities", Arguments: map[string]any{}})
	if err != nil || out.IsError {
		t.Errorf("capabilities refused in SPV mode: %v %q", err, resultText(out))
	}
}

func TestToolsThatNeedTheFullNode(t *testing.T) {
	for _, c := range []struct {
		domain, name string
		want         bool
	}{
		{"node", "node_status", true},
		{"node", "capabilities", false},
		{"explorer", "explorer_search", true},
		{"treasury", "treasury_info", true},
		{"privacy", "privacy_mixpool", true},
		{"privacy", "privacy_status", false},
		{"wallet", "wallet_status", false},
		{"governance", "governance_agendas", false},
	} {
		if got := needsFullNode(c.domain, c.name); got != c.want {
			t.Errorf("%s: needsFullNode %v, want %v", c.name, got, c.want)
		}
	}
}
