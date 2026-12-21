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
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestSlowPostCannotBypassRevocationIPBanOrDisable(t *testing.T) {
	runCase := func(t *testing.T, name string, mutate func(r *registry, id string), wantStatus int) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			surfaceUpForTest(t)
			r := newRegistry()
			const id, tok = "slow-agent", "slow-test-token"
			r.addToken(id, "slow", tok)
			r.setDomains(id, []string{"node", domainAudit})
			t.Cleanup(func() { invalidateAgentServer(id) })

			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			srv := newListenerServer(surfaceGate(agentHandler(r)))
			go func() { _ = srv.Serve(ln) }()
			t.Cleanup(func() { _ = srv.Close() })

			conn, err := net.Dial("tcp", ln.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()

			body := `{"jsonrpc":"2.0","id":1,"method":"resources/read","params":{"uri":"` + resAudit + `"}}`
			hdr := fmt.Sprintf(
				"POST / HTTP/1.1\r\nHost: %s\r\nAuthorization: Bearer %s\r\nContent-Type: application/json\r\nAccept: application/json, text/event-stream\r\nContent-Length: %d\r\n\r\n",
				ln.Addr().String(), tok, len(body),
			)
			// Send headers + first byte so authMiddleware runs before body completes.
			if _, err := conn.Write([]byte(hdr + body[:1])); err != nil {
				t.Fatal(err)
			}
			time.Sleep(100 * time.Millisecond)

			// Revoke / ban / disable while the body is parked mid-flight.
			mutate(r, id)

			// Complete the request body.
			if _, err := conn.Write([]byte(body[1:])); err != nil {
				t.Fatal(err)
			}
			_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
			resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
			if err != nil {
				t.Fatalf("read response: %v", err)
			}
			defer resp.Body.Close()
			raw, _ := io.ReadAll(resp.Body)
			if resp.StatusCode != wantStatus {
				t.Fatalf("status = %d, want %d (body: %s)", resp.StatusCode, wantStatus, string(raw))
			}
		})
	}

	runCase(t, "revoked-agent", func(r *registry, id string) {
		r.remove(id)
	}, http.StatusUnauthorized)

	runCase(t, "blocked-agent", func(r *registry, id string) {
		r.block(id)
	}, http.StatusForbidden)

	runCase(t, "ip-banned-agent", func(r *registry, id string) {
		a := r.agent(id)
		a.setIPAllowlist([]string{"198.51.100.1/32"})
	}, http.StatusUnauthorized)

	runCase(t, "surface-disabled", func(_ *registry, _ string) {
		surface.setDown()
	}, http.StatusServiceUnavailable)
}

func TestResourceReadEnforcesCurrentDomainAfterRevocation(t *testing.T) {
	a := testAgent("res-revoke-agent", "res-revoke", map[string]bool{domainAudit: true})
	cs := connectTo(t, a)

	// Revoke the audit domain on the live agent after server construction.
	a.setDomainMap(map[string]bool{"node": true})

	_, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: resAudit})
	if err == nil {
		t.Fatal("ReadResource succeeded after audit domain was revoked; want error")
	}
	if !strings.Contains(err.Error(), "domain") {
		t.Fatalf("err = %v, want domain denial error", err)
	}
}

func TestSlowPostBodyReadTimesOut(t *testing.T) {
	prev := listenReadTimeout.Swap(int64(150 * time.Millisecond))
	t.Cleanup(func() { listenReadTimeout.Store(prev) })

	r := newRegistry()
	const id, tok = "timeout-agent", "timeout-token"
	r.addToken(id, "timeout", tok)
	t.Cleanup(func() { invalidateAgentServer(id) })

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := newListenerServer(agentHandler(r))
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })

	conn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	hdr := fmt.Sprintf(
		"POST / HTTP/1.1\r\nHost: %s\r\nAuthorization: Bearer %s\r\nContent-Type: application/json\r\nContent-Length: 100\r\n\r\n{",
		ln.Addr().String(), tok,
	)
	if _, err := conn.Write([]byte(hdr)); err != nil {
		t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("expected 408 timeout response, got read error: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusRequestTimeout {
		t.Fatalf("status = %d, want 408", resp.StatusCode)
	}
}
