// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package handlers

import (
	"crypto/elliptic"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/decred/dcrd/certgen"

	"dcrpulse/internal/auth"
	"dcrpulse/internal/rpc"
)

// The agent surface refuses to START without an app password, in two places.
// The same rule has to hold when the password goes away: a listener left
// serving keeps agents holding wallet passphrases, while every route that could
// revoke them answers 401. The ordering is the delicate half - stopping before
// the password is verified would hand anyone who can POST a wrong guess a way
// to switch the agent surface off.

// withPassword points auth at a scratch config and sets a password on it.
func withPassword(t *testing.T, password string) {
	t.Helper()
	restore := auth.PointAtForTest(filepath.Join(t.TempDir(), "config.json"))
	t.Cleanup(restore)
	if err := auth.Setup(password); err != nil {
		t.Fatalf("auth.Setup() = %v, want nil", err)
	}
}

// watchAgentSurface swaps the stop seam for a recorder.
func watchAgentSurface(t *testing.T, err error) *int {
	t.Helper()
	calls := 0
	prev := stopAgentSurface
	stopAgentSurface = func() error {
		calls++
		return err
	}
	t.Cleanup(func() { stopAgentSurface = prev })
	return &calls
}

func disableRequest(t *testing.T, password string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/api/auth/disable",
		strings.NewReader(`{"current":"`+password+`"}`))
	w := httptest.NewRecorder()
	AuthDisableHandler(w, r)
	return w
}

func TestDisablePasswordStopsTheAgentSurface(t *testing.T) {
	withPassword(t, "correct horse")
	calls := watchAgentSurface(t, nil)

	if got := disableRequest(t, "correct horse").Code; got != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", got, http.StatusNoContent)
	}
	if auth.Enabled() {
		t.Fatal("the password is still enabled")
	}
	if *calls != 1 {
		t.Fatalf("the agent surface was stopped %d times, want once", *calls)
	}
}

// The ordering trap: a wrong guess must not reach the stop.
func TestFailedDisableLeavesTheAgentSurfaceAlone(t *testing.T) {
	withPassword(t, "correct horse")
	calls := watchAgentSurface(t, nil)

	if got := disableRequest(t, "wrong guess").Code; got != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", got, http.StatusBadRequest)
	}
	if !auth.Enabled() {
		t.Fatal("a wrong password disabled the gate")
	}
	if *calls != 0 {
		t.Fatalf("a failed attempt stopped the agent surface %d times, want none", *calls)
	}
}

// The password is already gone by the time the surface is stopped, so a failure
// there is reported in the log, not to the caller: the listener is down in this
// process either way, and it refuses to start again without a password.
func TestDisableSucceedsEvenIfTheSurfaceCannotPersist(t *testing.T) {
	withPassword(t, "correct horse")
	watchAgentSurface(t, errors.New("disk full"))

	if got := disableRequest(t, "correct horse").Code; got != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", got, http.StatusNoContent)
	}
	if auth.Enabled() {
		t.Fatal("the password is still enabled")
	}
}

func TestDisablePasswordDisablesAndRotatesBRMCPBridge(t *testing.T) {
	withPassword(t, "correct horse")

	var mu sync.Mutex
	posts := 0
	lastBody := map[string]any{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/settings/mcpclient" {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case http.MethodGet:
			_, _ = w.Write([]byte(`{"enabled":true,"token_set":true,"mode":"auto","per_call_cap_atoms":100000000,"per_day_cap_atoms":500000000,"allowed_bots":[],"allowed_ips":[],"per_week_cap_atoms":777,"last_denied":{"ip":"9.9.9.9","at":"then"}}`))
		case http.MethodPost:
			posts++
			_ = json.NewDecoder(r.Body).Decode(&lastBody)
			_, _ = w.Write([]byte(`{"enabled":false,"token":"discarded-secret","token_set":true,"mode":"auto"}`))
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(srv.Close)

	dir := t.TempDir()
	serverCertPath := filepath.Join(dir, "rpc.cert")
	serverPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if err := os.WriteFile(serverCertPath, serverPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	clientCertPEM, clientKeyPEM, err := certgen.NewTLSCertPair(elliptic.P256(), "test", time.Now().Add(time.Hour), nil)
	if err != nil {
		t.Fatal(err)
	}
	clientCertPath := filepath.Join(dir, "rpc-client.cert")
	clientKeyPath := filepath.Join(dir, "rpc-client.key")
	if err := os.WriteFile(clientCertPath, clientCertPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(clientKeyPath, clientKeyPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	host, port, err := net.SplitHostPort(strings.TrimPrefix(srv.URL, "https://"))
	if err != nil {
		t.Fatal(err)
	}
	savedCfg := rpc.BrclientdCfg
	rpc.InitBrclientdConfig(rpc.BrclientdConfig{
		Host:           host,
		Port:           port,
		StatusPort:     port,
		ServerCertPath: serverCertPath,
		ClientCertPath: clientCertPath,
		ClientKeyPath:  clientKeyPath,
	})
	t.Cleanup(func() { rpc.InitBrclientdConfig(savedCfg) })

	res := disableRequest(t, "correct horse")
	if res.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", res.Code, http.StatusNoContent)
	}

	mu.Lock()
	defer mu.Unlock()
	if posts != 1 {
		t.Fatalf("brclientd /settings/mcpclient received %d POSTs, want 1 to disable BR-MCP bridge", posts)
	}
	if enabled, ok := lastBody["enabled"].(bool); !ok || enabled {
		t.Fatalf("enabled = %v, want false", lastBody["enabled"])
	}
	if recycle, ok := lastBody["recycle_token"].(bool); !ok || !recycle {
		t.Fatalf("recycle_token = %v, want true", lastBody["recycle_token"])
	}
	if _, leaked := lastBody["last_denied"]; leaked {
		t.Fatal("reply-only last_denied field was posted back")
	}
}

