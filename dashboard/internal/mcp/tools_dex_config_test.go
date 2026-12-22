// Copyright (c) 2026 The Decred developers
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
	"sync"
	"testing"

	"dcrpulse/internal/rpc"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestDEXConfigProbeIsConstrainedToConfiguredExchanges(t *testing.T) {
	var (
		mu                sync.Mutex
		getDEXConfigCalls []string
	)

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID      uint64 `json:"id"`
			Route   string `json:"route"`
			Payload struct {
				Args []string `json:"args"`
			} `json:"payload"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		var result json.RawMessage
		switch req.Route {
		case "exchanges":
			result = json.RawMessage(`{"dex.decred.org:7232":{"host":"dex.decred.org:7232","markets":{}}}`)
		case "getdexconfig":
			mu.Lock()
			if len(req.Payload.Args) > 0 {
				getDEXConfigCalls = append(getDEXConfigCalls, req.Payload.Args[0])
			} else {
				getDEXConfigCalls = append(getDEXConfigCalls, "")
			}
			mu.Unlock()
			result = json.RawMessage(`{"host":"probed","markets":{}}`)
		default:
			http.Error(w, "unknown route", http.StatusBadRequest)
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
	rpc.InitDcrdexConfig(rpc.DcrdexConfig{
		Host:     host,
		Port:     port,
		User:     "u",
		Pass:     "p",
		CertPath: certPath,
	})
	t.Cleanup(func() { rpc.InitDcrdexConfig(prevCfg) })

	cs := connectTo(t, testAgent("dex-probe-agent", "reader", map[string]bool{"dex": true}))

	// 1. Arbitrary internal/unregistered endpoint must be rejected without dialing getdexconfig.
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "dex_config",
		Arguments: map[string]any{"host": "127.0.0.1:9109"},
	})
	if err == nil && !res.IsError {
		t.Fatalf("dex_config accepted arbitrary unregistered host 127.0.0.1:9109")
	}
	mu.Lock()
	calls := append([]string(nil), getDEXConfigCalls...)
	mu.Unlock()
	if len(calls) != 0 {
		t.Fatalf("dex_config invoked bisonw getdexconfig with %v, want no outbound dials", calls)
	}

	// 2. Configured exchange (with or without explicit default :7232 port) succeeds from Exchanges().
	for _, okHost := range []string{"dex.decred.org:7232", "DEX.DECRED.ORG", "dex.decred.org"} {
		okRes, okErr := cs.CallTool(context.Background(), &mcp.CallToolParams{
			Name:      "dex_config",
			Arguments: map[string]any{"host": okHost},
		})
		if okErr != nil || okRes.IsError {
			t.Fatalf("dex_config(%q) failed: %v / %s", okHost, okErr, resultText(okRes))
		}
		if got := resultText(okRes); !strings.Contains(got, "dex.decred.org:7232") {
			t.Fatalf("dex_config(%q) = %q, want configured exchange config", okHost, got)
		}
	}
	mu.Lock()
	afterCalls := len(getDEXConfigCalls)
	mu.Unlock()
	if afterCalls != 0 {
		t.Fatalf("dex_config invoked getdexconfig %d times for configured exchange", afterCalls)
	}
}
