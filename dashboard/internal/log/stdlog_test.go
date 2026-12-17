// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package log

import (
	"bytes"
	"strings"
	"testing"

	"github.com/decred/slog"
)

func TestErrorLoggerWarnsOncePerFailingTLSClient(t *testing.T) {
	var buf bytes.Buffer
	l := slog.NewBackend(&buf).Logger("TEST")
	l.SetLevel(slog.LevelDebug)
	std := StdErrorLogger(l)
	level := func() string {
		defer buf.Reset()
		for _, lvl := range []string{"[ERR]", "[WRN]", "[DBG]"} {
			if strings.Contains(buf.String(), lvl) {
				return lvl
			}
		}
		return "none"
	}

	plain := "client sent an HTTP request to an HTTPS server"
	steps := []struct {
		line, want string
	}{
		{"http: TLS handshake error from 192.0.2.4:50111: " + plain, "[WRN]"},
		// Same client and reason from a new source port: a repeat.
		{"http: TLS handshake error from 192.0.2.4:50112: " + plain, "[DBG]"},
		{"http: TLS handshake error from [2001:db8::4]:50113: " + plain, "[WRN]"},
		{"http: TLS handshake error from [2001:db8::4]:50114: " + plain, "[DBG]"},
		{"http: TLS handshake error from [2001:db8::4]:50115: remote error: tls: unknown certificate authority", "[WRN]"},
		// Anything else the server reports stays an error.
		{"http: Accept error: too many open files", "[ERR]"},
	}
	for _, s := range steps {
		std.Print(s.line)
		if got := level(); got != s.want {
			t.Fatalf("%q logged at %s, want %s", s.line, got, s.want)
		}
	}
}
