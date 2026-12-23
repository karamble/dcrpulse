// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package mcp

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestRejectJSONRPCBatchArrays verifies that legacy 2025-03-26 JSON-RPC batch
// arrays (omitting MCP-Protocol-Version or specifying 2025-03-26) are rejected
// with 400 Bad Request before reaching go-sdk's parallel batch dispatcher.
func TestRejectJSONRPCBatchArrays(t *testing.T) {
	url, token := newWireServer(t)

	var items []string
	for i := 1; i <= 5; i++ {
		items = append(items, fmt.Sprintf(
			`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":"capabilities","arguments":{}}}`, i,
		))
	}
	batch := "[" + strings.Join(items, ",") + "]"

	for _, tc := range []struct {
		name string
		body string
	}{
		{name: "bare batch array", body: batch},
		{name: "whitespace prefixed batch array", body: "  \n\t " + batch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp, body := postMCP(t, url, token, tc.body)
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("batch POST status = %d, want 400 (body: %s)", resp.StatusCode, body)
			}
			if !strings.Contains(strings.ToLower(body), "batch") {
				t.Fatalf("batch POST body = %q, want mention of batch rejection", body)
			}
		})
	}

	t.Run("single JSON-RPC object still succeeds", func(t *testing.T) {
		resp, body := postMCP(t, url, token,
			`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"capabilities","arguments":{}}}`)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("single POST status = %d, want 200 (body: %s)", resp.StatusCode, body)
		}
	})
}

// TestMCPBodyCapScopedToBisonRelayWrites verifies that non-upload agents are
// held to the default request body cap, while agents holding the bisonrelay
// domain and write scope retain the 16 MiB cap needed for base64 file uploads.
func TestMCPBodyCapScopedToBisonRelayWrites(t *testing.T) {
	r := newRegistry()
	const (
		nodeID, nodeTok     = "cap-node-agent", "cap-node-tok"
		brReadID, brReadTok = "cap-br-read-agent", "cap-br-read-tok"
		brWrID, brWrTok     = "cap-br-write-agent", "cap-br-write-tok"
	)
	r.addToken(nodeID, "node", nodeTok)
	r.addToken(brReadID, "br-read", brReadTok)
	r.setDomains(brReadID, []string{"node", "bisonrelay"})
	r.addToken(brWrID, "br-write", brWrTok)
	r.setDomains(brWrID, []string{"node", "bisonrelay"})
	grants.set(brWrID, GrantSpec{WriteScopes: []string{scopeBR}}, time.Now())
	t.Cleanup(func() {
		grants.revoke(brWrID)
		invalidateAgentServer(nodeID)
		invalidateAgentServer(brReadID)
		invalidateAgentServer(brWrID)
	})

	srv := httptest.NewServer(agentHandler(r))
	t.Cleanup(srv.Close)

	// A valid JSON-RPC request just past the default cap, well below 16 MiB.
	padded := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"capabilities","arguments":{}}}` +
		strings.Repeat(" ", defaultMCPRequestBodyBytes+1)

	t.Run("node-only agent rejected with 413 over the default cap", func(t *testing.T) {
		resp, body := postMCP(t, srv.URL, nodeTok, padded)
		if resp.StatusCode != http.StatusRequestEntityTooLarge {
			t.Fatalf("node-only oversized POST status = %d, want 413 (body: %s)", resp.StatusCode, body)
		}
	})

	t.Run("bisonrelay read-only agent rejected with 413 over the default cap", func(t *testing.T) {
		resp, body := postMCP(t, srv.URL, brReadTok, padded)
		if resp.StatusCode != http.StatusRequestEntityTooLarge {
			t.Fatalf("br-read oversized POST status = %d, want 413 (body: %s)", resp.StatusCode, body)
		}
	})

	t.Run("bisonrelay write-scoped agent allowed over the default cap", func(t *testing.T) {
		resp, body := postMCP(t, srv.URL, brWrTok, padded)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("br-write oversized POST status = %d, want 200 (body: %s)", resp.StatusCode, body)
		}
	})
}

// TestPerAgentConcurrentCallCap verifies that one agent cannot execute more
// than 16 concurrent non-listen MCP requests at once, while another agent is
// unaffected and slots are released once in-flight calls return.
func TestPerAgentConcurrentCallCap(t *testing.T) {
	const capLimit = 16
	const totalCalls = capLimit + 4

	a1 := testAgent("conc-a1", "a1", map[string]bool{"node": true})
	a2 := testAgent("conc-a2", "a2", map[string]bool{"node": true})
	srv1, cs1 := connectToWithOptions(t, a1, nil)
	_, cs2 := connectToWithOptions(t, a2, nil)

	entered := make(chan struct{}, totalCalls)
	release := make(chan struct{})
	var active, peak atomic.Int32

	mcp.AddTool(srv1, &mcp.Tool{Name: "test_block", Description: "blocks until released"},
		func(ctx context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, any, error) {
			cur := active.Add(1)
			for {
				p := peak.Load()
				if cur <= p || peak.CompareAndSwap(p, cur) {
					break
				}
			}
			entered <- struct{}{}
			select {
			case <-release:
			case <-ctx.Done():
			}
			active.Add(-1)
			return nil, toolResult{Data: "ok"}, nil
		})

	var wg sync.WaitGroup
	errs := make(chan error, totalCalls)
	for i := 0; i < totalCalls; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := cs1.CallTool(context.Background(), &mcp.CallToolParams{Name: "test_block"})
			errs <- err
		}()
	}

	// Wait until capLimit calls are blocked inside the handler.
	for i := 0; i < capLimit; i++ {
		select {
		case <-entered:
		case <-time.After(3 * time.Second):
			close(release)
			t.Fatalf("only %d/%d calls entered handler", i, capLimit)
		}
	}

	// The 4 overflow calls must fail immediately with a concurrency refusal
	// while the 16 in-flight calls are still parked.
	rejected := 0
	deadline := time.After(2 * time.Second)
	for rejected < totalCalls-capLimit {
		select {
		case err := <-errs:
			if err == nil {
				close(release)
				t.Fatal("overflow call succeeded while cap was full")
			}
			if !strings.Contains(strings.ToLower(err.Error()), "concurrent") {
				close(release)
				t.Fatalf("overflow error = %v, want concurrency limit error", err)
			}
			rejected++
		case <-deadline:
			close(release)
			wg.Wait()
			t.Fatalf("only %d/%d overflow calls were rejected (peak active = %d, want <= %d)",
				rejected, totalCalls-capLimit, peak.Load(), capLimit)
		}
	}

	if p := peak.Load(); p > capLimit {
		close(release)
		wg.Wait()
		t.Fatalf("peak concurrent executions = %d, want <= %d", p, capLimit)
	}

	// Another agent must remain unaffected while a1 is at its cap.
	if res, err := cs2.CallTool(context.Background(), &mcp.CallToolParams{Name: "capabilities"}); err != nil || res.IsError {
		close(release)
		wg.Wait()
		t.Fatalf("second agent blocked by first agent's cap: err=%v res=%v", err, res)
	}

	// Release the 16 in-flight calls and confirm all slots recover.
	close(release)
	wg.Wait()
	for i := 0; i < capLimit; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("legitimate in-flight call %d failed: %v", i, err)
		}
	}
	if res, err := cs1.CallTool(context.Background(), &mcp.CallToolParams{Name: "capabilities"}); err != nil || res.IsError {
		t.Fatalf("post-release call failed (slot leak?): err=%v res=%v", err, res)
	}
}
