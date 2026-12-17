// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package mcp

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// tlsListenerForTest points the listener at a free loopback port and a temp
// config, and restores the listener state afterwards.
func tlsListenerForTest(t *testing.T) (port, dir string) {
	t.Helper()
	dir = t.TempDir()
	pointCfgAt(t, filepath.Join(dir, "config.json"))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ = net.SplitHostPort(ln.Addr().String())
	ln.Close()
	srvMu.Lock()
	prevBind, prevPort, prevTLS, prevHosts := runBind, runPort, runTLS, runTLSHosts
	runBind, runPort, runTLS, runTLSHosts = "127.0.0.1", port, false, nil
	srvMu.Unlock()
	t.Cleanup(func() {
		_ = SetEnabled(false)
		srvMu.Lock()
		runBind, runPort, runTLS, runTLSHosts = prevBind, prevPort, prevTLS, prevHosts
		srvMu.Unlock()
	})
	return port, dir
}

func statusOver(t *testing.T, c *http.Client, url string) int {
	t.Helper()
	var resp *http.Response
	var err error
	// The listener binds synchronously; the retry only absorbs the serve
	// goroutine's start.
	for i := 0; i < 50; i++ {
		if resp, err = c.Post(url, "application/json", strings.NewReader("{}")); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

func trusting(t *testing.T, pemCert string) *http.Client {
	t.Helper()
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM([]byte(pemCert)) {
		t.Fatal("certificate PEM does not parse")
	}
	return &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}
}

func TestListenerServesTLSWhenSwitchedOn(t *testing.T) {
	port, _ := tlsListenerForTest(t)
	if err := SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	plain := "http://127.0.0.1:" + port + "/"
	if got := statusOver(t, http.DefaultClient, plain); got != http.StatusUnauthorized {
		t.Fatalf("plain listener without a token: %d, want 401", got)
	}

	// Switching TLS on restarts the running listener on the same port.
	if err := SetTLS(true, []string{" Pulse.Example "}, false); err != nil {
		t.Fatal(err)
	}
	info := TLSStatus()
	if !info.Enabled || info.Cert == nil {
		t.Fatalf("TLS status %+v, want on with a certificate", info)
	}
	if len(info.Hosts) != 1 || info.Hosts[0] != "pulse.example" {
		t.Fatalf("hosts %v, want [pulse.example]", info.Hosts)
	}
	if running, _, p := Status(); !running || p != port {
		t.Fatalf("listener running=%v port=%s after the switch, want %s", running, p, port)
	}
	secure := "https://127.0.0.1:" + port + "/"
	if got := statusOver(t, trusting(t, info.Cert.PEM), secure); got != http.StatusUnauthorized {
		t.Fatalf("TLS listener without a token: %d, want 401", got)
	}
	// The TLS server's own 400: the request never reached the agent gate.
	if got := statusOver(t, http.DefaultClient, plain); got != http.StatusBadRequest {
		t.Fatalf("plain HTTP to the TLS listener: %d, want 400", got)
	}

	// Persisted, and read back as the listener's state after a restart.
	srvMu.Lock()
	runTLS, runTLSHosts = false, nil
	srvMu.Unlock()
	on, hosts, err := persistedTLS()
	if err != nil || !on || len(hosts) != 1 || hosts[0] != "pulse.example" {
		t.Fatalf("persisted TLS = %v %v %v, want on [pulse.example]", on, hosts, err)
	}
	srvMu.Lock()
	runTLS, runTLSHosts = on, hosts
	srvMu.Unlock()

	// The same names keep the certificate; renew replaces it.
	if err := SetTLS(true, []string{"pulse.example"}, false); err != nil {
		t.Fatal(err)
	}
	if got := TLSStatus().Cert; got == nil || got.Fingerprint != info.Cert.Fingerprint {
		t.Fatal("a holding certificate was replaced")
	}
	if err := SetTLS(true, []string{"pulse.example"}, true); err != nil {
		t.Fatal(err)
	}
	renewed := TLSStatus().Cert
	if renewed == nil || renewed.Fingerprint == info.Cert.Fingerprint {
		t.Fatal("renew kept the certificate")
	}
	if got := statusOver(t, trusting(t, renewed.PEM), secure); got != http.StatusUnauthorized {
		t.Fatalf("TLS listener after the renewal: %d, want 401", got)
	}

	// Off again: plain HTTP reaches the gate and no certificate is reported.
	if err := SetTLS(false, []string{"pulse.example"}, false); err != nil {
		t.Fatal(err)
	}
	if TLSStatus().Cert != nil {
		t.Fatal("certificate reported with TLS off")
	}
	if got := statusOver(t, http.DefaultClient, plain); got != http.StatusUnauthorized {
		t.Fatalf("plain listener after TLS off: %d, want 401", got)
	}
}

func TestListenerStaysDownWithoutACertificate(t *testing.T) {
	port, dir := tlsListenerForTest(t)
	if err := SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	// A directory where the certificate goes makes the pair unwritable.
	if err := os.Mkdir(filepath.Join(dir, "mcp.cert"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := SetTLS(true, nil, false); err == nil {
		t.Fatal("TLS on without a certificate reported no error")
	}
	if running, _, _ := Status(); running {
		t.Fatal("listener still up without a certificate")
	}
	if _, err := net.DialTimeout("tcp", "127.0.0.1:"+port, time.Second); err == nil {
		t.Fatal("plain listener still accepting after TLS was asked for")
	}
	// Turning it on later fails the same way instead of serving plain HTTP.
	if err := SetEnabled(true); err == nil {
		t.Fatal("enabled without a certificate")
	}
	if running, _, _ := Status(); running {
		t.Fatal("listener up without a certificate")
	}
}

func TestSetTLSRefusesBadHosts(t *testing.T) {
	tlsListenerForTest(t)
	if err := SetTLS(true, []string{"https://pulse.example"}, false); !errors.Is(err, ErrInvalidTLSHosts) {
		t.Fatalf("err = %v, want ErrInvalidTLSHosts", err)
	}
	if on, _, err := persistedTLS(); err != nil || on {
		t.Fatalf("a refused host list was persisted: on=%v err=%v", on, err)
	}
}
