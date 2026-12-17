// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package mcp

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/decred/dcrd/certgen"
)

func pairPaths(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	return filepath.Join(dir, "mcp.cert"), filepath.Join(dir, "mcp.key")
}

func writePair(t *testing.T, certPath, keyPath string, curve elliptic.Curve, validUntil time.Time, hosts []string) {
	t.Helper()
	c, k, err := certgen.NewTLSCertPair(curve, "test", validUntil, hosts)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(certPath, c, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, k, 0o600); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestEnsureCertIssuesP521ForTenYears(t *testing.T) {
	certPath, keyPath := pairPaths(t)
	now := time.Now()
	hosts := []string{"umbrel.local", "192.0.2.7"}
	_, issued, err := ensureCert(certPath, keyPath, hosts, false, now)
	if err != nil {
		t.Fatal(err)
	}
	if !issued {
		t.Fatal("no pair on disk, but none was issued")
	}
	_, leaf, err := loadCert(certPath, keyPath)
	if err != nil {
		t.Fatal(err)
	}
	if pub, ok := leaf.PublicKey.(*ecdsa.PublicKey); !ok || pub.Curve != elliptic.P521() {
		t.Fatalf("key is %T, want P-521", leaf.PublicKey)
	}
	// dcrd's ten years: 3650 days.
	if d := leaf.NotAfter.Sub(now.Add(3650 * 24 * time.Hour)); d < -time.Minute || d > time.Minute {
		t.Fatalf("NotAfter %v, want 3650 days from now", leaf.NotAfter)
	}
	for _, h := range []string{"localhost", "127.0.0.1", "umbrel.local", "192.0.2.7"} {
		if err := leaf.VerifyHostname(h); err != nil {
			t.Errorf("certificate does not cover %s: %v", h, err)
		}
	}
	for path, want := range map[string]os.FileMode{keyPath: 0o600, certPath: 0o644} {
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != want {
			t.Errorf("%s mode %v, want %v", filepath.Base(path), fi.Mode().Perm(), want)
		}
	}
}

func TestEnsureCertKeepsAPairThatHolds(t *testing.T) {
	certPath, keyPath := pairPaths(t)
	now := time.Now()
	if _, _, err := ensureCert(certPath, keyPath, []string{"umbrel.local", "198.51.100.4"}, false, now); err != nil {
		t.Fatal(err)
	}
	certBefore, keyBefore := readFile(t, certPath), readFile(t, keyPath)
	// The same names, or fewer, are still covered.
	for _, hosts := range [][]string{{"umbrel.local", "198.51.100.4"}, {"198.51.100.4"}, nil} {
		_, issued, err := ensureCert(certPath, keyPath, hosts, false, now)
		if err != nil {
			t.Fatal(err)
		}
		if issued {
			t.Fatalf("hosts %v: a holding pair was replaced", hosts)
		}
	}
	if !bytes.Equal(readFile(t, certPath), certBefore) || !bytes.Equal(readFile(t, keyPath), keyBefore) {
		t.Fatal("a holding pair was rewritten")
	}
}

func TestEnsureCertReplacesAPairThatNoLongerHolds(t *testing.T) {
	now := time.Now()
	hosts := []string{"pulse.example"}
	tests := []struct {
		name  string
		setup func(t *testing.T, certPath, keyPath string)
		renew bool
	}{{
		name: "name not covered",
		setup: func(t *testing.T, c, k string) {
			writePair(t, c, k, elliptic.P521(), now.AddDate(10, 0, 0), nil)
		},
	}, {
		name: "under a year left",
		setup: func(t *testing.T, c, k string) {
			writePair(t, c, k, elliptic.P521(), now.AddDate(0, 7, 0), hosts)
		},
	}, {
		name: "not P-521",
		setup: func(t *testing.T, c, k string) {
			writePair(t, c, k, elliptic.P256(), now.AddDate(10, 0, 0), hosts)
		},
	}, {
		name: "unparsable",
		setup: func(t *testing.T, c, k string) {
			for _, p := range []string{c, k} {
				if err := os.WriteFile(p, []byte("not a pem block"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
		},
	}, {
		name: "renew asked",
		setup: func(t *testing.T, c, k string) {
			writePair(t, c, k, elliptic.P521(), now.AddDate(10, 0, 0), hosts)
		},
		renew: true,
	}}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			certPath, keyPath := pairPaths(t)
			tc.setup(t, certPath, keyPath)
			before := readFile(t, certPath)
			_, issued, err := ensureCert(certPath, keyPath, hosts, tc.renew, now)
			if err != nil {
				t.Fatal(err)
			}
			if !issued || bytes.Equal(readFile(t, certPath), before) {
				t.Fatal("the pair was kept")
			}
			_, leaf, err := loadCert(certPath, keyPath)
			if err != nil {
				t.Fatalf("new pair does not load: %v", err)
			}
			if pub, ok := leaf.PublicKey.(*ecdsa.PublicKey); !ok || pub.Curve != elliptic.P521() {
				t.Fatalf("new key is %T, want P-521", leaf.PublicKey)
			}
			if err := leaf.VerifyHostname("pulse.example"); err != nil {
				t.Fatalf("new pair does not cover the host: %v", err)
			}
		})
	}
}

func TestParseTLSHosts(t *testing.T) {
	got, err := parseTLSHosts([]string{" Umbrel.Local ", "192.0.2.9", "", "umbrel.local", "::ffff:192.0.2.10", "2001:db8::5"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"umbrel.local", "192.0.2.9", "192.0.2.10", "2001:db8::5"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	for _, bad := range []string{"https://pulse.example", "pulse example", "pulse.example/mcp", "fe80::1%eth0", "-pulse.example", "pulse.example:8090"} {
		if _, err := parseTLSHosts([]string{bad}); !errors.Is(err, ErrInvalidTLSHosts) {
			t.Errorf("%q: err = %v, want ErrInvalidTLSHosts", bad, err)
		}
	}
	many := make([]string, maxTLSHosts+1)
	for i := range many {
		many[i] = "h" + string(rune('a'+i)) + ".example"
	}
	if _, err := parseTLSHosts(many); !errors.Is(err, ErrInvalidTLSHosts) {
		t.Errorf("%d hosts accepted", len(many))
	}
	if _, err := parseTLSHosts(many[:maxTLSHosts]); err != nil {
		t.Errorf("%d hosts refused: %v", maxTLSHosts, err)
	}
}
