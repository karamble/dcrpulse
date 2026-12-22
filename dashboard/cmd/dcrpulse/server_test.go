// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package main

import (
	"bufio"
	"errors"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// serveTestDashboard runs the dashboard's server on the capped listener with a
// handler that answers 204, and returns its address.
func serveTestDashboard(t *testing.T) string {
	t.Helper()
	ln, err := listenDashboard("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := newDashboardServer("", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return ln.Addr().String()
}

func dialDashboard(t *testing.T, addr string) net.Conn {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

// requestStatus writes one GET with an optional padding header and reads the
// status code within wait.
func requestStatus(t *testing.T, c net.Conn, pad int, wait time.Duration) (int, error) {
	t.Helper()
	req := "GET / HTTP/1.1\r\nHost: t\r\n"
	if pad > 0 {
		req += "X-Pad: " + strings.Repeat("a", pad) + "\r\n"
	}
	if _, err := c.Write([]byte(req + "\r\n")); err != nil {
		t.Fatal(err)
	}
	return readDashboardStatus(c, wait)
}

func readDashboardStatus(c net.Conn, wait time.Duration) (int, error) {
	_ = c.SetReadDeadline(time.Now().Add(wait))
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		return 0, err
	}
	resp.Body.Close()
	return resp.StatusCode, nil
}

// Slowloris and idle keep-alives are still bounded, and the server's own log
// lines go to the daemon log.
func TestDashboardServerTimeouts(t *testing.T) {
	srv := newDashboardServer(":0", nil)
	if srv.ReadHeaderTimeout <= 0 || srv.IdleTimeout <= 0 {
		t.Fatalf("header timeout %v, idle timeout %v: both must be set", srv.ReadHeaderTimeout, srv.IdleTimeout)
	}
	if srv.ErrorLog == nil {
		t.Fatal("the server's own log lines go to stderr instead of the daemon log")
	}
}

// A browser sends every cookie for the hostname, so a sizeable header block
// still passes, while one far past any real request is refused.
func TestDashboardRefusesOversizedHeaders(t *testing.T) {
	addr := serveTestDashboard(t)
	if code, err := requestStatus(t, dialDashboard(t, addr), 20<<10, 5*time.Second); err != nil || code != http.StatusNoContent {
		t.Fatalf("20 KB of headers: %d %v, want 204", code, err)
	}
	if code, err := requestStatus(t, dialDashboard(t, addr), 200<<10, 5*time.Second); err != nil || code != http.StatusRequestHeaderFieldsTooLarge {
		t.Fatalf("200 KB of headers: %d %v, want 431", code, err)
	}
}

// Past the cap the dashboard stops accepting: a further connection is only
// served once one of the held ones closes.
func TestDashboardHoldsAtMostMaxConns(t *testing.T) {
	prev := dashboardMaxConns
	dashboardMaxConns = 2
	t.Cleanup(func() { dashboardMaxConns = prev })
	addr := serveTestDashboard(t)

	var held []net.Conn
	for i := 0; i < 2; i++ {
		c := dialDashboard(t, addr)
		if code, err := requestStatus(t, c, 0, 5*time.Second); err != nil || code != http.StatusNoContent {
			t.Fatalf("connection %d: %d %v, want 204", i, code, err)
		}
		held = append(held, c)
	}

	third := dialDashboard(t, addr)
	if code, err := requestStatus(t, third, 0, 300*time.Millisecond); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("third connection answered (%d, %v) while two were held", code, err)
	}

	_ = held[0].Close()
	if code, err := readDashboardStatus(third, 5*time.Second); err != nil || code != http.StatusNoContent {
		t.Fatalf("third connection after a slot freed: %d %v, want 204", code, err)
	}
}

func TestDashboardHostBindConfig(t *testing.T) {
	zima, err := os.ReadFile("../../../dcrpulse-zimaos/docker-compose.yml")
	if err != nil {
		t.Fatalf("read zimaos compose: %v", err)
	}
	if !strings.Contains(string(zima), "DASHBOARD_HOST_BIND:") {
		t.Fatalf("dcrpulse-zimaos/docker-compose.yml publishes dashboard port without setting DASHBOARD_HOST_BIND")
	}

	truenas, err := os.ReadFile("../../../dcrpulse-truenas/templates/docker-compose.yaml")
	if err != nil {
		t.Fatalf("read truenas compose template: %v", err)
	}
	if !strings.Contains(string(truenas), `"DASHBOARD_HOST_BIND"`) {
		t.Fatalf("dcrpulse-truenas/templates/docker-compose.yaml publishes web_port without setting DASHBOARD_HOST_BIND")
	}

	envEx, err := os.ReadFile("../../../env.example")
	if err != nil {
		t.Fatalf("read env.example: %v", err)
	}
	if strings.Contains(string(envEx), "CasaOS build\n# publishes on loopback") ||
		strings.Contains(string(envEx), "CasaOS build publishes on loopback") {
		t.Fatalf("env.example still claims CasaOS/ZimaOS publishes on loopback")
	}

	cases := []struct {
		bind string
		want bool
	}{
		{"", false},
		{"127.0.0.1", false},
		{"localhost", false},
		{"::1", false},
		{"127.0.0.1,::1", false},
		{"0.0.0.0", true},
		{"192.168.1.50", true},
		{"127.0.0.1,192.168.1.50", true},
	}
	for _, tc := range cases {
		if got := isNonLoopbackHostBind(tc.bind); got != tc.want {
			t.Fatalf("isNonLoopbackHostBind(%q) = %v, want %v", tc.bind, got, tc.want)
		}
	}
}
