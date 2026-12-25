// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package mcp

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dcrpulse/internal/rpc"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestBRStoreOrderCommentAndPostRelayIsolation(t *testing.T) {
	const approverUID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	prevOversight := oversightSettings
	oversightSettings = func() (bool, string, bool) { return true, approverUID, true }
	t.Cleanup(func() { oversightSettings = prevOversight })

	const agentID = "br-isolation-agent"
	grants.set(agentID, GrantSpec{WriteScopes: []string{scopeBR}}, time.Now())
	t.Cleanup(func() { grants.revoke(agentID) })

	cs := connectTo(t, testAgent(agentID, "br-agent", map[string]bool{"bisonrelay": true}))

	t.Run("br_store_order_comment blocks oversight contact", func(t *testing.T) {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
			Name:      "br_store_order_comment",
			Arguments: map[string]any{"uid": approverUID, "id": 1, "comment": "hello"},
		})
		if err != nil {
			t.Fatalf("transport error: %v", err)
		}
		if !res.IsError {
			t.Fatalf("br_store_order_comment allowed oversight contact DM: %s", resultText(res))
		}
	})

	t.Run("br_store_order_comment blocks --tag[ payload", func(t *testing.T) {
		const peerUID = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
			Name:      "br_store_order_comment",
			Arguments: map[string]any{"uid": peerUID, "id": 1, "comment": "--msig[x]--"},
		})
		if err != nil {
			t.Fatalf("transport error: %v", err)
		}
		if !res.IsError || !strings.Contains(resultText(res), "--tag[") {
			t.Fatalf("br_store_order_comment allowed --tag[ payload: %s", resultText(res))
		}
	})

	t.Run("br_post_relay blocks oversight contact in toUid", func(t *testing.T) {
		const authorUID = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
			Name:      "br_post_relay",
			Arguments: map[string]any{"uid": authorUID, "pid": "1111", "toUid": approverUID},
		})
		if err != nil {
			t.Fatalf("transport error: %v", err)
		}
		if !res.IsError {
			t.Fatalf("br_post_relay allowed relaying to oversight contact: %s", resultText(res))
		}
	})

	t.Run("br_store_save_product rejects template-injecting SKU", func(t *testing.T) {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
			Name: "br_store_save_product",
			Arguments: map[string]any{
				"sku":   `bad" }}{{ . }}{{ if eq "" "`,
				"title": "item",
				"price": 0.1,
			},
		})
		if err != nil {
			t.Fatalf("transport error: %v", err)
		}
		if !res.IsError || !strings.Contains(resultText(res), "invalid sku") {
			t.Fatalf("br_store_save_product accepted unsafe sku: %s", resultText(res))
		}
	})
}

func TestDexAssetsWalletAndAccountTools(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID    uint64 `json:"id"`
			Route string `json:"route"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		var result json.RawMessage
		switch req.Route {
		case "wallets":
			result = json.RawMessage(`[{"assetID":42,"symbol":"dcr","running":true},{"assetID":0,"symbol":"btc","running":true}]`)
		case "exchanges":
			result = json.RawMessage(`{"dex.one:7232":{"host":"dex.one:7232"},"dex.two:7232":{"host":"dex.two:7232"}}`)
		default:
			http.Error(w, "unknown", http.StatusBadRequest)
			return
		}
		payload, _ := json.Marshal(map[string]any{"result": result})
		resp, _ := json.Marshal(map[string]any{"type": 2, "id": req.ID, "payload": json.RawMessage(payload)})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(resp)
	}))
	t.Cleanup(srv.Close)

	certPath := filepath.Join(t.TempDir(), "rpc.cert")
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if err := os.WriteFile(certPath, certPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	host, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	prevCfg := rpc.DcrdexCfg
	rpc.InitDcrdexConfig(rpc.DcrdexConfig{Host: host, Port: port, User: "u", Pass: "p", CertPath: certPath})
	t.Cleanup(func() { rpc.InitDcrdexConfig(prevCfg) })

	cs := connectTo(t, testAgent("dex-tools-agent", "dex", map[string]bool{"dex": true}))

	t.Run("dex_assets returns JSON array not base64 string", func(t *testing.T) {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "dex_assets"})
		if err != nil || res.IsError {
			t.Fatalf("dex_assets failed: %v / %s", err, resultText(res))
		}
		txt := resultText(res)
		var envelope struct {
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal([]byte(txt), &envelope); err != nil {
			t.Fatalf("decode dex_assets envelope: %v", err)
		}
		trimmed := strings.TrimSpace(string(envelope.Data))
		if !strings.HasPrefix(trimmed, "[") {
			t.Fatalf("dex_assets data must be a JSON array, got prefix %q", trimmed[:min(len(trimmed), 20)])
		}
	})

	t.Run("dex_wallet returns only the requested asset", func(t *testing.T) {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
			Name:      "dex_wallet",
			Arguments: map[string]any{"assetId": 42},
		})
		if err != nil || res.IsError {
			t.Fatalf("dex_wallet failed: %v / %s", err, resultText(res))
		}
		txt := resultText(res)
		if !strings.Contains(txt, `"dcr"`) || strings.Contains(txt, `"btc"`) {
			t.Fatalf("dex_wallet returned unexpected wallets: %s", txt)
		}
	})

	t.Run("dex_account filters by host", func(t *testing.T) {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
			Name:      "dex_account",
			Arguments: map[string]any{"host": "dex.one:7232"},
		})
		if err != nil || res.IsError {
			t.Fatalf("dex_account failed: %v / %s", err, resultText(res))
		}
		txt := resultText(res)
		if !strings.Contains(txt, "dex.one:7232") || strings.Contains(txt, "dex.two:7232") {
			t.Fatalf("dex_account did not filter by host: %s", txt)
		}
	})
}

func TestSetSpendGrantActiveRejectsRevokedOrBlockedAgent(t *testing.T) {
	if err := SetSpendGrantActive("nonexistent-agent", GrantSpec{WriteScopes: []string{scopeBR}}); err != ErrAgentNotFound {
		t.Fatalf("missing agent err = %v, want ErrAgentNotFound", err)
	}
	id, _, err := reg.create("blocked-grant-test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		grants.revoke(id)
		reg.remove(id)
	})
	reg.block(id)
	if err := SetSpendGrantActive(id, GrantSpec{WriteScopes: []string{scopeBR}}); err != ErrAgentBlocked {
		t.Fatalf("blocked agent err = %v, want ErrAgentBlocked", err)
	}
}

func TestGrantDocGenRecheckRejectsEditDuringApproval(t *testing.T) {
	s := newGrantStore()
	now := time.Now()
	s.set("a1", GrantSpec{Accounts: []uint32{0}, PerTxAtoms: 1e8, DailyAtoms: 2e8}, now)
	_, docGen, walletGen, err := s.reserveSpendScoped("a1", scopeDex, 0, 0, now)
	_ = err
	s.mu.Lock()
	docGen = s.byAgent["a1"].docGen
	walletGen = s.byAgent["a1"].walletGen
	s.mu.Unlock()

	// Editing the grant preserves the spend window gen but bumps docGen.
	s.set("a1", GrantSpec{Accounts: []uint32{1}, PerTxAtoms: 1e8, DailyAtoms: 2e8}, now)
	if err := s.verifyStillAuthorized("a1", docGen, walletGen, now); err == nil {
		t.Fatal("verifyStillAuthorized accepted stale docGen after concurrent grant edit")
	}
}
