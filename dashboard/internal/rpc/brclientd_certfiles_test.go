// Copyright (c) 2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package rpc

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestBrclientdClientsFollowRenewedCerts checks the dashboard drops its cached
// clients once brclientd writes new certificates to the same files, the server
// certificate or the client pair alike.
func TestBrclientdClientsFollowRenewedCerts(t *testing.T) {
	writeThrowawayCerts(t)
	cfg := brclientdConfig()
	cfg.ServerCertPath = filepath.Join(t.TempDir(), "server.pem")
	writeThrowawayPair(t, cfg.ServerCertPath, filepath.Join(t.TempDir(), "server.key"))
	InitBrclientdConfig(cfg)

	client := func() *http.Client {
		t.Helper()
		c, err := brclientdClient()
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	// touch moves the files' times on, as a fresh write does.
	touch := func(paths ...string) {
		t.Helper()
		later := time.Now().Add(time.Second)
		for _, p := range paths {
			if err := os.Chtimes(p, later, later); err != nil {
				t.Fatal(err)
			}
		}
	}

	first := client()
	if client() != first {
		t.Fatal("rebuilt the client without a change")
	}

	writeThrowawayPair(t, cfg.ServerCertPath, filepath.Join(t.TempDir(), "server.key"))
	touch(cfg.ServerCertPath)
	second := client()
	if second == first {
		t.Fatal("kept the client after a new server certificate")
	}
	if client() != second {
		t.Fatal("rebuilt the renewed client again")
	}

	writeThrowawayPair(t, cfg.ClientCertPath, cfg.ClientKeyPath)
	touch(cfg.ClientCertPath, cfg.ClientKeyPath)
	if client() == second {
		t.Fatal("kept the client after a new client certificate")
	}
}
