// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package mcp

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"dcrpulse/internal/services"
)

// A call that is still running when the shutdown grace ends is not cut: it may
// be a spend, and it answers once it is done.
func TestRunningCallFinishesAfterShutdown(t *testing.T) {
	prev := shutdownGrace
	shutdownGrace = 50 * time.Millisecond
	t.Cleanup(func() { shutdownGrace = prev })

	entered, release := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(entered)
		<-release
		io.WriteString(w, "done")
	}))
	t.Cleanup(srv.Close)

	type answer struct {
		body string
		err  error
	}
	got := make(chan answer, 1)
	go func() {
		resp, err := http.Get(srv.URL)
		if err != nil {
			got <- answer{err: err}
			return
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		got <- answer{body: string(b), err: err}
	}()
	<-entered

	shutdownServer(srv.Config)
	select {
	case a := <-got:
		t.Fatalf("the running call ended at shutdown: %q %v", a.body, a.err)
	default:
	}
	close(release)
	select {
	case a := <-got:
		if a.err != nil || a.body != "done" {
			t.Fatalf("the running call answered %q %v, want done", a.body, a.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the running call never answered")
	}
}

// The read deadline keeps its base for a small body and grows by a second per
// writeDeadlineRate bytes, so the largest upload has the time the write side
// would give it.
func TestBodyReadDeadlineGrowsWithTheBody(t *testing.T) {
	base := time.Duration(listenReadTimeout.Load())
	for _, tc := range []struct {
		n    int64
		want time.Duration
	}{
		{0, base},
		{writeDeadlineRate - 1, base},
		{defaultMCPRequestBodyBytes, base + time.Duration(defaultMCPRequestBodyBytes/writeDeadlineRate)*time.Second},
		{maxMCPRequestBodyBytes, base + time.Duration(maxMCPRequestBodyBytes/writeDeadlineRate)*time.Second},
	} {
		before := time.Now()
		got := bodyReadDeadline(tc.n)
		after := time.Now()
		if got.Before(before.Add(tc.want)) || got.After(after.Add(tc.want)) {
			t.Errorf("%d bytes: deadline in %v, want %v", tc.n, got.Sub(before), tc.want)
		}
	}
	if extra := time.Duration(maxMCPRequestBodyBytes/writeDeadlineRate) * time.Second; extra < 2*time.Minute {
		t.Errorf("the largest upload gets only %v on top of the base", extra)
	}
}

// The default cap holds the bulkiest form of the largest transaction the
// wallet tools accept: a text export with an unsigned and a signed hex section.
func TestDefaultBodyCapHoldsATwoSectionTxExport(t *testing.T) {
	r := newRegistry()
	const id, tok = "cap-export-agent", "cap-export-tok"
	r.addToken(id, "node", tok)
	t.Cleanup(func() { invalidateAgentServer(id) })
	srv := httptest.NewServer(agentHandler(r))
	t.Cleanup(srv.Close)

	section := strings.Repeat("ab", services.MaxSignedTxBytes)
	export := "=== unsigned tx hex ===\\n" + section + "\\n=== signed tx hex ===\\n" + section + "\\n"
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"wallet_broadcast_signed_transaction","arguments":{"signedTxHex":"` + export + `"}}}`
	if len(body) > defaultMCPRequestBodyBytes {
		t.Fatalf("the export request is %d bytes, over the %d byte cap", len(body), defaultMCPRequestBodyBytes)
	}
	resp, text := postMCP(t, srv.URL, tok, body)
	if resp.StatusCode == http.StatusRequestEntityTooLarge {
		t.Fatalf("a two-section export of the largest transaction was refused for size: %s", text)
	}
}
