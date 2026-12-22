// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"dcrpulse/internal/auth"
	"dcrpulse/internal/middleware"

	"github.com/decred/slog"
	"github.com/gorilla/websocket"
)

// gorilla enforces a read limit only when one is set, so an upgrader without
// one buffers a frame of any size and a single oversized message can exhaust
// the process. Every browser socket is opened here so a new one cannot be added
// without a bound.
const (
	// wsBrowserMsgLimit bounds what the browser may send on a control or event
	// socket. The largest legitimate message is the Lightning payment request
	// read once by LightningSendPaymentHandler; uploads go over HTTP multipart
	// and are capped there.
	wsBrowserMsgLimit = 64 << 10

	// wsDexMsgLimit bounds the bisonw relay in both directions. Unlike the
	// Bison Relay limits this is a ceiling of our own choosing, not a protocol
	// maximum: DCRDEX defines none, and an order book snapshot is the largest
	// thing that legitimately crosses.
	wsDexMsgLimit = 4 << 20

	// wsWriteDeadlineRate extends the write budget for large frames (DCRDEX
	// order books, Bison Relay payloads) so legitimate traffic on a slow link
	// is not cut off just for being big. Matches mcp's writeDeadlineRate.
	wsWriteDeadlineRate = 128 << 10
)

// wsWriteTimeout bounds one browser WebSocket write, in nanoseconds. Without a
// write deadline, a stalled reader or half-open connection parks the writer
// goroutine forever once socket buffers fill, holding its subscription and one
// of the dashboard's connection slots. Atomic because tests shorten it while
// stream goroutines are live.
var wsWriteTimeout atomic.Int64

func init() { wsWriteTimeout.Store(int64(10 * time.Second)) }

func wsWriteDeadline(n int) time.Time {
	d := time.Duration(wsWriteTimeout.Load())
	return time.Now().Add(d + time.Duration(n/wsWriteDeadlineRate)*time.Second)
}

// wsWriteMessage sends one WebSocket frame with a size-scaled write deadline.
func wsWriteMessage(conn *websocket.Conn, messageType int, data []byte) error {
	if err := conn.SetWriteDeadline(wsWriteDeadline(len(data))); err != nil {
		return err
	}
	return conn.WriteMessage(messageType, data)
}

// wsWriteJSON encodes v and sends it as a text frame with a size-scaled write
// deadline. Marshaling first keeps serialization out of the socket budget and
// lets large payloads receive proportional time on slow links.
func wsWriteJSON(conn *websocket.Conn, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return wsWriteMessage(conn, websocket.TextMessage, data)
}

// wsWritePing sends a keep-alive ping with a bounded write deadline.
func wsWritePing(conn *websocket.Conn) error {
	return wsWriteMessage(conn, websocket.PingMessage, nil)
}

// upgradeWS turns an HTTP request into a browser WebSocket with an origin check
// and a read limit, logging and answering the request itself on failure. A
// false return means the caller should simply return.
func upgradeWS(w http.ResponseWriter, r *http.Request, log slog.Logger, label string, limit int64) (*websocket.Conn, bool) {
	upgrader := websocket.Upgrader{CheckOrigin: middleware.SameOriginWS}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Errorf("Failed to upgrade %s WebSocket: %v", label, err)
		return nil, false
	}
	conn.SetReadLimit(limit)
	openSockets.Store(conn, struct{}{})
	// The request context ends when the handler returns, hijacked or not.
	context.AfterFunc(r.Context(), func() { openSockets.Delete(conn) })
	// A socket that upgrades while CloseWebSockets sweeps may be missed by it.
	if socketsClosing.Load() {
		closeGoingAway(conn)
		return nil, false
	}
	// A socket whose upgrade raced logout, password change, or initial setup
	// may have passed RequireAuth before the secret rotated and missed
	// dropOpenWebSockets.
	if auth.Locked() || (auth.Enabled() && !auth.Authenticated(r)) {
		closeSocketWithReason(conn, "session revoked")
		return nil, false
	}
	return conn, true
}

// openSockets holds every browser socket still being served; net/http's
// Shutdown does not track hijacked connections.
var (
	openSockets    sync.Map
	socketsClosing atomic.Bool
)

// CloseWebSockets tells every open browser socket that the server is going
// away and closes it, so their handlers return. Registered with the server's
// RegisterOnShutdown.
func CloseWebSockets() {
	socketsClosing.Store(true)
	dropOpenWebSockets("dashboard shutting down")
}

// dropOpenWebSockets closes every open browser socket without entering shutdown
// mode, so sessions invalidated by logout, password change, or initial password
// setup terminate immediately while clients with a fresh cookie can reconnect.
func dropOpenWebSockets(reason string) {
	openSockets.Range(func(k, _ any) bool {
		closeSocketWithReason(k.(*websocket.Conn), reason)
		return true
	})
}

func closeGoingAway(conn *websocket.Conn) {
	closeSocketWithReason(conn, "dashboard shutting down")
}

func closeSocketWithReason(conn *websocket.Conn, reason string) {
	msg := websocket.FormatCloseMessage(websocket.CloseGoingAway, reason)
	_ = conn.WriteControl(websocket.CloseMessage, msg, time.Now().Add(time.Second))
	_ = conn.Close()
}
