// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dcrpulse/internal/rpc"
)

// useDcrdex points the bisonw RPC client at cfg for one test.
func useDcrdex(t *testing.T, cfg rpc.DcrdexConfig) {
	t.Helper()
	prev := rpc.DcrdexCfg
	rpc.InitDcrdexConfig(cfg)
	t.Cleanup(func() { rpc.InitDcrdexConfig(prev) })
}

// fakeBisonw serves the bisonw RPC envelope from handle and returns a config
// pinned to its certificate.
func fakeBisonw(t *testing.T, handle http.HandlerFunc) rpc.DcrdexConfig {
	t.Helper()
	srv := httptest.NewTLSServer(handle)
	t.Cleanup(srv.Close)
	certPath := filepath.Join(t.TempDir(), "rpc.cert")
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if err := os.WriteFile(certPath, certPEM, 0o644); err != nil {
		t.Fatal(err)
	}
	host, port, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "https://"))
	return rpc.DcrdexConfig{Host: host, Port: port, User: "u", Pass: "p", CertPath: certPath}
}

func myOrdersReply(result string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"type":    2,
			"payload": map[string]any{"result": json.RawMessage(result)},
		})
	}
}

func TestCountDexOrdersCountsWhatBisonwReports(t *testing.T) {
	withHooks(t, "")
	for _, tc := range []struct {
		name, result string
		want         int
	}{
		{"one order", `[{"id":"0a"}]`, 1},
		{"an order and one in flight", `[{"id":"0a"},{"id":"0b"}]`, 2},
		{"none", `null`, 0},
		{"empty list", `[]`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			useDcrdex(t, fakeBisonw(t, myOrdersReply(tc.result)))
			got, err := countDexOrders(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("count = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestCountDexOrdersRefusesWhenBisonwFails(t *testing.T) {
	withHooks(t, "")
	useDcrdex(t, fakeBisonw(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	if _, err := countDexOrders(context.Background()); err == nil {
		t.Fatal("an HTTP 500 from bisonw counted as no orders")
	}

	useDcrdex(t, fakeBisonw(t, myOrdersReply(`{"not":"a list"}`)))
	if _, err := countDexOrders(context.Background()); err == nil {
		t.Fatal("a reply that is not a list counted as no orders")
	}
}

func TestCountDexOrdersRefusesWhenBisonwHangs(t *testing.T) {
	withHooks(t, "")
	release := make(chan struct{})
	cfg := fakeBisonw(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		<-release
	})
	// Registered after the server, so it runs first and lets Close return.
	t.Cleanup(func() { close(release) })
	useDcrdex(t, cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, err := countDexOrders(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want the deadline", err)
	}
}

// A stack or wallet without a running DEX has nothing trading.
func TestCountDexOrdersWithoutADex(t *testing.T) {
	withHooks(t, "")
	live := fakeBisonw(t, myOrdersReply(`[{"id":"0a"}]`))

	noCert := live
	noCert.CertPath = filepath.Join(t.TempDir(), "missing.cert")

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, closedPort, _ := net.SplitHostPort(ln.Addr().String())
	ln.Close()
	stopped := live
	stopped.Port = closedPort

	closed := live
	closed.CertPath = ""

	for _, tc := range []struct {
		name string
		cfg  rpc.DcrdexConfig
	}{
		{"not configured", rpc.DcrdexConfig{}},
		{"never ran for this wallet", noCert},
		{"not running", stopped},
		{"no wallet open", closed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			useDcrdex(t, tc.cfg)
			got, err := countDexOrders(context.Background())
			if err != nil || got != 0 {
				t.Fatalf("count = %d, %v; want 0, nil", got, err)
			}
		})
	}
}

func TestDexTradeGuard(t *testing.T) {
	withDexOrders(t, 0, nil)
	if err := dexTradeGuard(context.Background()); err != nil {
		t.Fatalf("no orders: %v", err)
	}
	withDexOrders(t, 1, nil)
	if err := dexTradeGuard(context.Background()); !errors.Is(err, ErrSwitchWhileTrading) {
		t.Fatalf("one order: %v, want ErrSwitchWhileTrading", err)
	}
	failed := errors.New("bisonw: myorders: http 500")
	withDexOrders(t, 0, failed)
	if err := dexTradeGuard(context.Background()); !errors.Is(err, failed) || errors.Is(err, ErrSwitchWhileTrading) {
		t.Fatalf("failed check: %v, want the wrapped failure", err)
	}
}
