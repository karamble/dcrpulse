// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	lpclient "github.com/decred/dcrlnlpd/client"
)

// With Tor on, a liquidity provider is reached through the Tor proxy and its
// name is not looked up here.
func TestLiquidityGoesThroughTorWhenTorIsOn(t *testing.T) {
	settings := filepath.Join(t.TempDir(), "tor.json")
	if err := os.WriteFile(settings, []byte(`{"enabled":true,"isolation":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	prev := torSettingsPath
	torSettingsPath = func() string { return settings }
	t.Cleanup(func() { torSettingsPath = prev })

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	var proxied atomic.Int64
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			proxied.Add(1)
			c.Close()
		}
	}()
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	t.Setenv("TOR_PROXY_IP", host)
	t.Setenv("TOR_PROXY_PORT", port)

	// A name that resolves nowhere: with a lookup here the check would fail
	// before any connection is tried.
	server, err := checkLPServer(context.Background(), "https://lp.invalid:9130", "", "mainnet")
	if err != nil {
		t.Fatalf("address check with Tor on: %v", err)
	}
	c, err := lpclient.New(lpclient.Config{Address: server, Dialer: liquidityDialer("mainnet")})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.RequestChannel(context.Background(), 1e8); err == nil {
		t.Fatal("the request succeeded against a proxy that hangs up")
	}
	if proxied.Load() == 0 {
		t.Fatal("the Tor proxy saw no connection")
	}
}

// An unknown Tor setting must not read as off: off sends everything over
// clearnet. A missing pointer is the one case that means Tor was never on.
func TestAnUnreadableTorSettingReadsAsOn(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tor.json")

	if s := readTorSettings(path); s.Enabled {
		t.Fatal("a missing pointer reads as Tor on")
	}
	if err := os.WriteFile(path, []byte(`{"enabled":false,"isolation":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if s := readTorSettings(path); s.Enabled {
		t.Fatal("an explicit off reads as on")
	}
	if err := os.WriteFile(path, []byte(`{"enabled":tru`), 0o644); err != nil {
		t.Fatal(err)
	}
	if s := readTorSettings(path); !s.Enabled {
		t.Fatal("a torn pointer reads as Tor off")
	}
	if err := os.Chmod(path, 0); err == nil && os.Geteuid() != 0 {
		if s := readTorSettings(path); !s.Enabled {
			t.Fatal("an unreadable pointer reads as Tor off")
		}
	}
}
