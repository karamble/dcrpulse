// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package rpc

import (
	"net"
	"testing"
)

// closedPort returns a local port nothing listens on.
func closedPort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(l.Addr().String())
	l.Close()
	return port
}

// A daemon that is down when the dashboard starts must leave a usable client
// behind, so the dashboard reaches the daemon once it runs.
func TestInitClientsKeepClientWhenDaemonIsDown(t *testing.T) {
	prevDcrd, prevWallet := DcrdClient, WalletClient
	t.Cleanup(func() { DcrdClient, WalletClient = prevDcrd, prevWallet })
	cfg := Config{RPCHost: "127.0.0.1", RPCPort: closedPort(t), RPCUser: "u", RPCPassword: "p"}

	DcrdClient = nil
	if err := InitDcrdClient(cfg); err == nil {
		t.Fatal("expected the start probe to fail against a closed port")
	}
	if DcrdClient == nil {
		t.Fatal("dcrd client was dropped after a failed start probe")
	}

	WalletClient = nil
	if err := InitWalletClient(cfg); err != nil {
		t.Fatalf("wallet client init failed with the daemon down: %v", err)
	}
	if WalletClient == nil {
		t.Fatal("wallet client is missing after a start with the daemon down")
	}
}
