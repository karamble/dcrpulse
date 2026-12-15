// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package main

import (
	"net"
	"net/http"
	"time"

	"golang.org/x/net/netutil"

	dcrlog "dcrpulse/internal/log"
)

// dashboardMaxConns bounds the connections the dashboard holds at once. Past it
// the listener stops accepting and further connections wait in the kernel's
// backlog rather than in the dashboard. A browser tab uses about six HTTP
// connections plus a few WebSockets, so normal use stays far below it. A var so
// tests can lower it.
var dashboardMaxConns = 512

// newDashboardServer is the dashboard's http.Server. ReadHeaderTimeout bounds
// the header-read phase to defeat Slowloris. Read and Write timeouts are left
// unset so long-lived streams (WebSocket rescan/events, SSE progress) and large
// BR file uploads are not cut off mid-transfer. Headers are held to 64 KB
// rather than the 1 MB default; a browser sends every cookie for the hostname,
// so the limit leaves room for a host shared with other apps. ErrorLog gets its
// own subsystem: an exposed deployment collects a steady drip of scanner
// handshake failures that should be silenceable on their own.
func newDashboardServer(addr string, h http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    64 << 10,
		ErrorLog:          dcrlog.StdErrorLogger(dcrlog.HTTP),
	}
}

// listenDashboard binds the dashboard's port with the connection cap.
func listenDashboard(addr string) (net.Listener, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	return netutil.LimitListener(ln, dashboardMaxConns), nil
}
