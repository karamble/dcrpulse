// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	dcrlog "dcrpulse/internal/log"
)

// BrclientdWSClient maintains a persistent JSON-RPC 2.0 over WebSocket
// connection to brclientd's clientrpc /ws endpoint. Unary call responses
// are demultiplexed by request ID; stream notifications carry no ID and
// are routed by the suffixed method name ("<method>[<streamID>]") that
// BR's clientrpc echoes back. Subscriptions are re-established on every
// reconnect so callers do not handle disconnects themselves.
type BrclientdWSClient struct {
	mu      sync.Mutex
	conn    *websocket.Conn
	writeMu sync.Mutex

	pending         map[string]chan inboundMsg
	streamsByMethod map[string]*subscription
	subscribers     []*subscription
	subMu           sync.RWMutex

	nextID       atomic.Int64
	nextStreamID atomic.Uint32
	closed       chan struct{}
	failures     dcrlog.Repeats
}

type subscription struct {
	method         string
	suffixedMethod string
	params         any
	onEvent        func(json.RawMessage)
	cancelled      atomic.Bool
}

type inboundMsg struct {
	JSONRPC string          `json:"jsonrpc,omitempty"`
	ID      any             `json:"id,omitempty"`
	Method  *string         `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

type outboundMsg struct {
	JSONRPC string `json:"jsonrpc"`
	ID      string `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

var (
	wsClient *BrclientdWSClient
	wsOnce   sync.Once
)

// SkipBrclientdWS, when non-nil and returning true, makes Run idle instead of
// dialing brclientd - used for a watch-only wallet that has no Bison Relay
// daemon. Set by the services layer (which owns the watch-only flag) to avoid an
// import cycle.
var SkipBrclientdWS func() bool

// BrclientdWS returns the process-wide WebSocket client. Lazily constructs
// on first call.
func BrclientdWS() *BrclientdWSClient {
	wsOnce.Do(func() {
		wsClient = &BrclientdWSClient{
			pending:         make(map[string]chan inboundMsg),
			streamsByMethod: make(map[string]*subscription),
			closed:          make(chan struct{}),
		}
	})
	return wsClient
}

// Reconnect drops the current connection so Run redials and rebuilds its TLS
// config from the (updated) BrclientdCfg. Used after a wallet switch repoints
// the brclientd certs; a no-op when not currently connected.
func (c *BrclientdWSClient) Reconnect() {
	c.mu.Lock()
	conn := c.conn
	c.mu.Unlock()
	if conn != nil {
		_ = conn.Close()
	}
}

// Run dials brclientd and keeps the connection alive with reconnect
// backoff. Blocks until ctx is done. Re-subscribes registered streams on
// every successful reconnect.
const (
	wsMinBackoff = time.Second
	wsMaxBackoff = 30 * time.Second
	// A connection that lasted this long counts as healthy, so the next drop
	// starts over from wsMinBackoff rather than inheriting the delay earned by
	// whatever went wrong at startup.
	wsHealthyFor = 30 * time.Second
)

// nextBackoff returns the delay to wait after a connection that lasted
// connectedFor, given the delay currently in force. A healthy connection resets
// the sequence; otherwise it doubles, clamped after doubling so the ceiling is
// not overshot.
func nextBackoff(current, connectedFor time.Duration) time.Duration {
	if connectedFor >= wsHealthyFor {
		return wsMinBackoff
	}
	next := current * 2
	if next > wsMaxBackoff {
		next = wsMaxBackoff
	}
	return next
}

func (c *BrclientdWSClient) Run(ctx context.Context) error {
	backoff := wsMinBackoff
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if SkipBrclientdWS != nil && SkipBrclientdWS() {
			// Watch-only wallet: no Bison Relay daemon to dial. Idle and re-check
			// instead of spamming cert-not-found reconnects.
			select {
			case <-time.After(time.Second):
				continue
			case <-ctx.Done():
				return ctx.Err()
			}
		}

		started := time.Now()
		err := c.dialAndServe(ctx)
		connectedFor := time.Since(started)
		if err != nil && !errors.Is(err, context.Canceled) {
			c.failures.Failed(rpccLog, err, "brclientd-ws: %v (reconnect in %s)", err, backoff)
		}
		if connectedFor >= wsHealthyFor {
			backoff = wsMinBackoff
		}

		select {
		case <-time.After(backoff):
			backoff = nextBackoff(backoff, connectedFor)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (c *BrclientdWSClient) dialAndServe(ctx context.Context) error {
	// One snapshot, so the host dialled and the certs pinned come from the same
	// read even if a wallet switch lands mid-redial.
	endpoint, err := brclientdWSEndpoint(setupPort, "/ws")
	if err != nil {
		return err
	}
	tlsCfg, err := loadBrclientdTLS(brclientdConfig())
	if err != nil {
		return err
	}
	dialer := &websocket.Dialer{
		TLSClientConfig:  tlsCfg,
		HandshakeTimeout: 10 * time.Second,
	}
	conn, _, err := dialer.DialContext(ctx, endpoint, nil)
	if err != nil {
		return fmt.Errorf("dial: %w", err)
	}

	const (
		pingInterval = 20 * time.Second
		readDeadline = 60 * time.Second
	)
	// brclientd relays Bison Relay payloads, so upstream's payload maximum is
	// the bound; without one gorilla buffers a frame of any size.
	conn.SetReadLimit(BRMaxPayloadBytes)
	_ = conn.SetReadDeadline(time.Now().Add(readDeadline))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(readDeadline))
	})

	c.mu.Lock()
	c.conn = conn
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.conn = nil
		c.mu.Unlock()
		conn.Close()
		c.failAllPending()
	}()

	pingStop := make(chan struct{})
	defer close(pingStop)
	go func() {
		t := time.NewTicker(pingInterval)
		defer t.Stop()
		for {
			select {
			case <-pingStop:
				return
			case <-t.C:
				if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)); err != nil {
					return
				}
			}
		}
	}()

	rpccLog.Infof("brclientd-ws: connected to %s", endpoint)
	c.failures.Recovered()

	c.subMu.RLock()
	subs := make([]*subscription, 0, len(c.subscribers))
	subs = append(subs, c.subscribers...)
	c.subMu.RUnlock()
	for _, s := range subs {
		if !s.cancelled.Load() {
			if err := c.openStream(s); err != nil {
				rpccLog.Warnf("brclientd-ws: re-subscribe %s: %v", s.method, err)
			}
		}
	}

	readErr := make(chan error, 1)
	go func() { readErr <- c.readLoop(conn) }()

	select {
	case err := <-readErr:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *BrclientdWSClient) readLoop(conn *websocket.Conn) error {
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			return err
		}
		var msg inboundMsg
		if err := json.Unmarshal(data, &msg); err != nil {
			rpccLog.Warnf("brclientd-ws: decode: %v", err)
			continue
		}
		id := idAsString(msg.ID)
		if id != "" {
			// Look up and remove in one critical section. Split across two,
			// failAllPending can close the channel in between and the send
			// below then panics on a closed channel.
			c.mu.Lock()
			pendingCh, hasPending := c.pending[id]
			if hasPending {
				delete(c.pending, id)
			}
			c.mu.Unlock()
			if hasPending {
				select {
				case pendingCh <- msg:
				default:
				}
			}
			continue
		}
		if msg.Method == nil {
			continue
		}
		c.mu.Lock()
		sub, ok := c.streamsByMethod[*msg.Method]
		c.mu.Unlock()
		if !ok || sub.cancelled.Load() {
			continue
		}
		if msg.Error != nil {
			rpccLog.Warnf("brclientd-ws stream %s: code %d: %s", sub.method, msg.Error.Code, msg.Error.Message)
			continue
		}
		payload := msg.Params
		if len(payload) == 0 {
			continue
		}
		// Called on the read goroutine, so a callback MUST NOT call back into
		// this client. Call blocks for a response that only this loop can
		// demultiplex, so re-entering here deadlocks the socket permanently:
		// no read is in flight for the read deadline to fire, the ping loop
		// keeps the peer happy, and Reconnect cannot wake a loop that is not
		// sitting in ReadMessage. Do slow or client-calling work elsewhere.
		sub.onEvent(payload)
	}
}

func (c *BrclientdWSClient) failAllPending() {
	c.mu.Lock()
	for id, ch := range c.pending {
		close(ch)
		delete(c.pending, id)
	}
	c.streamsByMethod = make(map[string]*subscription)
	c.mu.Unlock()
}

// Call performs a unary JSON-RPC over the WS connection.
func (c *BrclientdWSClient) Call(ctx context.Context, method string, params, result any) error {
	id := strconv.FormatInt(c.nextID.Add(1), 10)
	respCh := make(chan inboundMsg, 1)
	c.mu.Lock()
	c.pending[id] = respCh
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}()

	if err := c.send(outboundMsg{JSONRPC: "2.0", ID: id, Method: method, Params: params}); err != nil {
		return err
	}
	select {
	case resp, ok := <-respCh:
		if !ok {
			return errors.New("connection closed")
		}
		if resp.Error != nil {
			return fmt.Errorf("brclientd-ws %s: code %d: %s", method, resp.Error.Code, resp.Error.Message)
		}
		if result != nil && len(resp.Result) > 0 {
			if err := json.Unmarshal(resp.Result, result); err != nil {
				return fmt.Errorf("decode %s: %w", method, err)
			}
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Subscribe registers a streaming subscription. onEvent fires for every
// event delivered on the stream; cancellation runs the returned func.
// The subscription is replayed automatically on every reconnect, and
// queued for the next reconnect if the WS is not connected yet.
func (c *BrclientdWSClient) Subscribe(method string, params any, onEvent func(json.RawMessage)) (cancel func()) {
	s := &subscription{method: method, params: params, onEvent: onEvent}
	c.subMu.Lock()
	c.subscribers = append(c.subscribers, s)
	c.subMu.Unlock()

	c.mu.Lock()
	connected := c.conn != nil
	c.mu.Unlock()
	if connected {
		if err := c.openStream(s); err != nil {
			rpccLog.Warnf("brclientd-ws: open stream %s: %v (will retry on reconnect)", method, err)
		}
	}

	return func() {
		s.cancelled.Store(true)
		c.subMu.Lock()
		for i, x := range c.subscribers {
			if x == s {
				c.subscribers = append(c.subscribers[:i], c.subscribers[i+1:]...)
				break
			}
		}
		c.subMu.Unlock()
		c.mu.Lock()
		if s.suffixedMethod != "" {
			delete(c.streamsByMethod, s.suffixedMethod)
		}
		c.mu.Unlock()
	}
}

func (c *BrclientdWSClient) openStream(s *subscription) error {
	streamID := c.nextStreamID.Add(1)
	suffixed := fmt.Sprintf("%s[%.8x]", s.method, streamID)

	// Name and map entry under one lock: the reconnect loop writes them while a
	// cancelling caller reads them, and cancel sets its flag before it locks.
	c.mu.Lock()
	if s.cancelled.Load() {
		c.mu.Unlock()
		return nil
	}
	s.suffixedMethod = suffixed
	c.streamsByMethod[suffixed] = s
	c.mu.Unlock()

	id := strconv.FormatInt(c.nextID.Add(1), 10)
	if err := c.send(outboundMsg{JSONRPC: "2.0", ID: id, Method: suffixed, Params: s.params}); err != nil {
		c.mu.Lock()
		delete(c.streamsByMethod, suffixed)
		c.mu.Unlock()
		return err
	}
	return nil
}

func (c *BrclientdWSClient) send(msg outboundMsg) error {
	c.mu.Lock()
	conn := c.conn
	c.mu.Unlock()
	if conn == nil {
		return errors.New("not connected")
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return conn.WriteJSON(msg)
}

func idAsString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		return strconv.Itoa(x)
	case json.Number:
		return string(x)
	case nil:
		return ""
	default:
		return fmt.Sprint(v)
	}
}
