// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package mcp

import (
	"context"
	"strings"
	"testing"

	"dcrpulse/internal/rpc"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPServerRecoversHandlerPanics(t *testing.T) {
	a := testAgent("panic-agent", "panic", map[string]bool{"node": true})
	s := buildServer(a)
	mcp.AddTool(s, &mcp.Tool{Name: "test_panic_tool", Description: "panics"},
		func(context.Context, *mcp.CallToolRequest, emptyInput) (*mcp.CallToolResult, any, error) {
			panic("boom inside async dispatch")
		})

	st, ct := mcp.NewInMemoryTransports()
	ss, err := s.Connect(context.Background(), st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	cs, err := client.Connect(context.Background(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })

	out, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "test_panic_tool", Arguments: map[string]any{}})
	if err == nil && (out == nil || !out.IsError) {
		t.Fatalf("expected error from panicking tool, got out=%+v err=%v", out, err)
	}
}

func TestTimestampValidateAndFullNodeNilDcrdGuards(t *testing.T) {
	if !needsFullNode("timestamp", "timestamp_validate") {
		t.Error("timestamp_validate must require the full node")
	}

	prevOff := dcrdOff
	prevClient := rpc.DcrdClient
	t.Cleanup(func() {
		dcrdOff = prevOff
		rpc.DcrdClient = prevClient
	})

	// SPV mode refuses timestamp_validate before touching dcrd.
	dcrdOff = func() bool { return true }
	rpc.DcrdClient = nil
	cs := connectTo(t, testAgent("ts-spv", "ts-spv", map[string]bool{"timestamp": true, "explorer": true}))
	out, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "timestamp_validate",
		Arguments: map[string]any{"digest": strings.Repeat("a", 64)},
	})
	if err != nil {
		t.Fatalf("transport error: %v", err)
	}
	if !out.IsError || !strings.Contains(resultText(out), "needs the full node") {
		t.Errorf("timestamp_validate in SPV = %q, want full-node refusal", resultText(out))
	}

	// Non-SPV mode with nil rpc.DcrdClient must return an error cleanly instead
	// of panicking inside explorer_transaction -> services.FetchTransaction.
	dcrdOff = func() bool { return false }
	out, err = cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "explorer_transaction",
		Arguments: map[string]any{"txHash": strings.Repeat("1", 64)},
	})
	if err != nil {
		t.Fatalf("transport error: %v", err)
	}
	if !out.IsError || !strings.Contains(resultText(out), "dcrd client not available") {
		t.Fatalf("explorer_transaction with nil DcrdClient = %q, want dcrd unavailable error", resultText(out))
	}
}
