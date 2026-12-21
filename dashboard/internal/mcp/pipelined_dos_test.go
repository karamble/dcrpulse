// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package mcp

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/netutil"
)

// TestUnauthenticatedUnreadResponsesReapedUnderLimitListener reproduces the
// unauthenticated connection-slot exhaustion DoS: clients that send requests
// without credentials and stop reading must hit listenWriteTimeout even when
// rejected by authMiddleware or surfaceGate, freeing LimitListener slots for
// legitimate agents.
func TestUnauthenticatedUnreadResponsesReapedUnderLimitListener(t *testing.T) {
	shortWriteTimeout(t, 150*time.Millisecond)
	surfaceUpForTest(t)

	const id, tok = "pipelined-legit-agent", "pipelined-legit-token"
	reg.addToken(id, "legit", tok)
	t.Cleanup(func() {
		reg.remove(id)
		invalidateAgentServer(id)
	})

	pl := newPipeListener()
	ln := netutil.LimitListener(pl, 2)
	srv := newListenerServer(listenerHandler())
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() {
		pl.Close()
		_ = srv.Close()
	})

	// Occupy both LimitListener slots with unauthenticated peers that send a
	// request and never read the 401 response. On an unbuffered net.Pipe,
	// net/http blocks inside finishRequest until the socket write deadline
	// expires or the peer reads.
	for i := 0; i < 2; i++ {
		c := pl.dial(t)
		req := "GET / HTTP/1.1\r\nHost: mcp\r\n\r\n"
		if err := c.SetWriteDeadline(time.Now().Add(time.Second)); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Write([]byte(req)); err != nil {
			t.Fatalf("attacker %d write: %v", i, err)
		}
	}

	// Now connect a legitimate authenticated agent. Once the two stalled
	// unauthenticated connections are reaped by listenWriteTimeout (~150ms),
	// LimitListener must admit and answer this request promptly.
	client, server := net.Pipe()
	t.Cleanup(func() { _ = client.Close() })

	accepted := make(chan struct{})
	go func() {
		select {
		case pl.conns <- server:
			close(accepted)
		case <-time.After(1500 * time.Millisecond):
			_ = server.Close()
		}
	}()

	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"capabilities","arguments":{}}}`
	reqStr := fmt.Sprintf(
		"POST / HTTP/1.1\r\nHost: mcp\r\nAuthorization: Bearer %s\r\nContent-Type: application/json\r\nAccept: application/json, text/event-stream\r\nContent-Length: %d\r\n\r\n%s",
		tok, len(body), body,
	)
	_ = client.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := client.Write([]byte(reqStr)); err != nil {
		t.Fatalf("legitimate client blocked writing request (stalled unauthenticated peers still hold LimitListener slots): %v", err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(client), nil)
	if err != nil {
		t.Fatalf("legitimate client got no response within 2s (stalled unauthenticated peers exhausted listener): %v", err)
	}
	raw, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatalf("legitimate client body read: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("legitimate client status = %d, want 200 (body: %s)", resp.StatusCode, string(raw))
	}
	<-accepted
	_ = client.Close()

	// Also verify graceful Shutdown does not hang on the stalled unauthenticated sockets.
	shutCtx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := srv.Shutdown(shutCtx); err != nil {
		t.Fatalf("srv.Shutdown timed out: %v", err)
	}
}

// TestGateRejectionsClosePipelinedConnections verifies that 401/403/503 gate
// rejections set Connection: close so pipelined HTTP/1.1 requests cannot keep
// writing unbounded responses on one socket, and that boundedWriter arms a
// write deadline on WriteHeader even for empty-body responses.
func TestGateRejectionsClosePipelinedConnections(t *testing.T) {
	t.Run("pipelined unauthenticated requests stop after first 401", func(t *testing.T) {
		surfaceUpForTest(t)
		const id, tok = "pipelined-close-agent", "pipelined-close-tok"
		reg.addToken(id, "a1", tok)
		t.Cleanup(func() {
			reg.remove(id)
			invalidateAgentServer(id)
		})

		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		srv := newListenerServer(listenerHandler())
		go func() { _ = srv.Serve(ln) }()
		t.Cleanup(func() { _ = srv.Close() })

		c, err := net.Dial("tcp", ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()

		// Send two pipelined unauthenticated requests on the same socket.
		pipelined := "GET / HTTP/1.1\r\nHost: x\r\n\r\nGET / HTTP/1.1\r\nHost: x\r\n\r\n"
		if _, err := c.Write([]byte(pipelined)); err != nil {
			t.Fatal(err)
		}

		_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
		br := bufio.NewReader(c)
		resp1, err := http.ReadResponse(br, nil)
		if err != nil {
			t.Fatalf("first response: %v", err)
		}
		_, _ = io.Copy(io.Discard, resp1.Body)
		resp1.Body.Close()
		if resp1.StatusCode != http.StatusUnauthorized {
			t.Fatalf("first status = %d, want 401", resp1.StatusCode)
		}
		if !resp1.Close {
			t.Fatalf("first 401 response did not close connection: Close=%v", resp1.Close)
		}

		// The server must have closed the connection rather than serving the
		// second pipelined request.
		if resp2, err := http.ReadResponse(br, nil); err == nil {
			resp2.Body.Close()
			t.Fatalf("server answered a second pipelined unauthenticated request (status %d) instead of closing", resp2.StatusCode)
		}
	})

	t.Run("surfaceGate and blocked rejections set Connection close", func(t *testing.T) {
		const id, tok = "pipelined-blk-agent", "pipelined-blk-tok"
		reg.addToken(id, "blk", tok)
		reg.block(id)
		t.Cleanup(func() {
			reg.remove(id)
			invalidateAgentServer(id)
		})

		h := listenerHandler()

		surface.setDown()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", nil))
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("surface down status = %d, want 503", rec.Code)
		}
		if !strings.EqualFold(rec.Header().Get("Connection"), "close") {
			t.Fatalf("surface down 503 missing Connection: close (got %q)", rec.Header().Get("Connection"))
		}

		surfaceUpForTest(t)
		rec = httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("blocked status = %d, want 403", rec.Code)
		}
		if !strings.EqualFold(rec.Header().Get("Connection"), "close") {
			t.Fatalf("blocked 403 missing Connection: close (got %q)", rec.Header().Get("Connection"))
		}
	})

	t.Run("boundedWriter arms write deadline on WriteHeader", func(t *testing.T) {
		f := &fakeConnWriter{}
		b := wrapFake(f)
		b.WriteHeader(http.StatusAccepted)
		if len(f.deadlines) != 1 || f.deadlines[0].IsZero() {
			t.Fatalf("WriteHeader deadlines = %v, want 1 non-zero deadline", f.deadlines)
		}
	})
}
