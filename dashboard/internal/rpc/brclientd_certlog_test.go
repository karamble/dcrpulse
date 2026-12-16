// Copyright (c) 2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package rpc

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/decred/slog"
)

// TestMissingBrclientdCertsWarnOnce checks a box without Bison Relay set up
// logs the missing certs once, and says when they appear.
func TestMissingBrclientdCertsWarnOnce(t *testing.T) {
	var buf bytes.Buffer
	old := rpccLog
	rpccLog = slog.NewBackend(&buf).Logger("RPCC")
	t.Cleanup(func() { rpccLog = old })
	brclientdCertRepeats.Recovered()

	saved := BrclientdCfg
	t.Cleanup(func() { InitBrclientdConfig(saved) })
	dir := t.TempDir()
	InitBrclientdConfig(BrclientdConfig{
		Host:           "brclientd",
		Port:           "7676",
		StatusPort:     "7677",
		ServerCertPath: filepath.Join(dir, "rpc.cert"),
		ClientCertPath: filepath.Join(dir, "rpc-client.cert"),
		ClientKeyPath:  filepath.Join(dir, "rpc-client.key"),
	})
	for i := 0; i < 2; i++ {
		if _, err := brclientdClient(); err == nil {
			t.Fatal("built a client without certs")
		}
	}
	if n := strings.Count(buf.String(), "brclientd certs not yet available"); n != 1 {
		t.Fatalf("logged the missing certs %d times:\n%s", n, buf.String())
	}

	buf.Reset()
	writeThrowawayCerts(t)
	if _, err := brclientdClient(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "brclientd certs found") {
		t.Fatalf("no line once the certs appeared:\n%s", buf.String())
	}
}
