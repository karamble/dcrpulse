// Copyright (c) 2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package log

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/decred/slog"
)

func TestRepeatsWarnsOncePerDistinctFailure(t *testing.T) {
	var buf bytes.Buffer
	l := slog.NewBackend(&buf).Logger("TEST")
	l.SetLevel(slog.LevelDebug)
	levels := func() string {
		var got []string
		for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
			for _, lvl := range []string{"[WRN]", "[DBG]", "[INF]"} {
				if strings.Contains(line, lvl) {
					got = append(got, lvl)
				}
			}
		}
		buf.Reset()
		return strings.Join(got, " ")
	}

	var r Repeats
	refused := errors.New("connect: connection refused")
	r.Failed(l, refused, "dial: %v (reconnect in 1s)", refused)
	r.Failed(l, refused, "dial: %v (reconnect in 2s)", refused)
	if got := levels(); got != "[WRN] [DBG]" {
		t.Fatalf("same failure twice logged %q", got)
	}

	missing := errors.New("open rpc.cert: no such file or directory")
	r.Failed(l, missing, "dial: %v", missing)
	if got := levels(); got != "[WRN]" {
		t.Fatalf("a changed failure logged %q", got)
	}

	if !r.Recovered() {
		t.Fatal("Recovered after a failure reported none")
	}
	if r.Recovered() {
		t.Fatal("Recovered twice reported a failure the second time")
	}
	r.Failed(l, missing, "dial: %v", missing)
	if got := levels(); got != "[WRN]" {
		t.Fatalf("the same failure after a recovery logged %q", got)
	}
}
