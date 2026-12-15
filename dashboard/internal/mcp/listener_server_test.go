// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package mcp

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

// The listener is bound on every interface inside the container, so a sibling
// that parks tokenless keep-alive connections must have them reaped, the way
// the dashboard's own server reaps its own.
func TestListenerReapsIdleConnections(t *testing.T) {
	srv := newListenerServer(nil)
	if srv.IdleTimeout <= 0 {
		t.Fatal("the MCP listener never closes an idle keep-alive connection")
	}
	if srv.ReadHeaderTimeout <= 0 {
		t.Fatal("the MCP listener waits forever for request headers")
	}
	if srv.ErrorLog == nil {
		t.Fatal("the MCP listener's own log lines go to stderr instead of the daemon log")
	}
}

// serveTestListener runs the MCP listener's server on the capped listener with
// a handler that answers 204, and returns its address.
func serveTestListener(t *testing.T) string {
	t.Helper()
	ln, err := listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := newListenerServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return ln.Addr().String()
}

// sendRequest writes one GET with an optional padding header.
func sendRequest(t *testing.T, c net.Conn, pad int) {
	t.Helper()
	req := "GET / HTTP/1.1\r\nHost: t\r\n"
	if pad > 0 {
		req += "X-Pad: " + strings.Repeat("a", pad) + "\r\n"
	}
	if _, err := c.Write([]byte(req + "\r\n")); err != nil {
		t.Fatal(err)
	}
}

// readStatus reads one response status code within wait.
func readStatus(c net.Conn, wait time.Duration) (int, error) {
	_ = c.SetReadDeadline(time.Now().Add(wait))
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		return 0, err
	}
	resp.Body.Close()
	return resp.StatusCode, nil
}

func dialTest(t *testing.T, addr string) net.Conn {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

// An agent sends a token and a session id; a header block far past that is
// refused rather than buffered.
func TestListenerRefusesOversizedHeaders(t *testing.T) {
	addr := serveTestListener(t)

	small := dialTest(t, addr)
	sendRequest(t, small, 1<<10)
	if code, err := readStatus(small, 5*time.Second); err != nil || code != http.StatusNoContent {
		t.Fatalf("1 KB of headers: %d %v, want 204", code, err)
	}

	big := dialTest(t, addr)
	sendRequest(t, big, 40<<10)
	if code, err := readStatus(big, 5*time.Second); err != nil || code != http.StatusRequestHeaderFieldsTooLarge {
		t.Fatalf("40 KB of headers: %d %v, want 431", code, err)
	}
}

// Past the cap the listener stops accepting: a further connection is only
// served once one of the held ones closes.
func TestListenerHoldsAtMostMaxConns(t *testing.T) {
	prev := maxListenerConns
	maxListenerConns = 2
	t.Cleanup(func() { maxListenerConns = prev })
	addr := serveTestListener(t)

	var held []net.Conn
	for i := 0; i < 2; i++ {
		c := dialTest(t, addr)
		sendRequest(t, c, 0)
		if code, err := readStatus(c, 5*time.Second); err != nil || code != http.StatusNoContent {
			t.Fatalf("connection %d: %d %v, want 204", i, code, err)
		}
		held = append(held, c)
	}

	third := dialTest(t, addr)
	sendRequest(t, third, 0)
	if code, err := readStatus(third, 300*time.Millisecond); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("third connection answered (%d, %v) while two were held", code, err)
	}

	_ = held[0].Close()
	if code, err := readStatus(third, 5*time.Second); err != nil || code != http.StatusNoContent {
		t.Fatalf("third connection after a slot freed: %d %v, want 204", code, err)
	}
}
