// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package handlers

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dcrpulse/internal/auth"

	"github.com/decred/slog"
	"github.com/gorilla/websocket"
)

func authWSTestServer(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	srv := httptest.NewServer(auth.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, ok := upgradeWS(w, r, slog.Disabled, "test", wsBrowserMsgLimit)
		if !ok {
			return
		}
		defer conn.Close()
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	})))
	t.Cleanup(srv.Close)
	return srv, "ws" + strings.TrimPrefix(srv.URL, "http")
}

func dialAuthWS(t *testing.T, srv *httptest.Server, wsURL, sessionTok string) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	hdr := http.Header{"Origin": {srv.URL}}
	if sessionTok != "" {
		hdr.Set("Cookie", "dcrpulse_session="+sessionTok)
	}
	c, resp, err := websocket.DefaultDialer.Dial(wsURL, hdr)
	if c != nil {
		_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	}
	return c, resp, err
}

func requireWSClosed(t *testing.T, c *websocket.Conn) {
	t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, _, err := c.ReadMessage()
	if err == nil {
		t.Fatal("expected WebSocket to close, read succeeded")
	}
	var ce *websocket.CloseError
	if !errors.As(err, &ce) || ce.Code != websocket.CloseGoingAway {
		t.Fatalf("socket read error = %v, want 1001 going-away close", err)
	}
}

func TestAuthTransitionsCloseOpenWebSockets(t *testing.T) {
	t.Run("logout", func(t *testing.T) {
		withPassword(t, "hunter2")
		tok, err := auth.MintSession()
		if err != nil {
			t.Fatal(err)
		}
		srv, wsURL := authWSTestServer(t)
		c, _, err := dialAuthWS(t, srv, wsURL, tok)
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		defer c.Close()

		req := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
		req.AddCookie(&http.Cookie{Name: "dcrpulse_session", Value: tok})
		w := httptest.NewRecorder()
		auth.RequireAuth(http.HandlerFunc(AuthLogoutHandler)).ServeHTTP(w, req)
		if w.Code != http.StatusNoContent {
			t.Fatalf("logout = %d %s", w.Code, w.Body.String())
		}

		requireWSClosed(t, c)

		// Old cookie cannot reconnect; a fresh session can (not stuck in shutdown).
		if c2, resp, err := dialAuthWS(t, srv, wsURL, tok); err == nil {
			c2.Close()
			t.Fatal("revoked cookie reconnected after logout")
		} else if resp == nil || resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("revoked reconnect status = %v, want 401", resp)
		}
		freshTok, err := auth.MintSession()
		if err != nil {
			t.Fatal(err)
		}
		c3, _, err := dialAuthWS(t, srv, wsURL, freshTok)
		if err != nil {
			t.Fatalf("fresh session dial after logout failed: %v", err)
		}
		c3.Close()
	})

	t.Run("password-change", func(t *testing.T) {
		withPassword(t, "old-pass")
		tok, err := auth.MintSession()
		if err != nil {
			t.Fatal(err)
		}
		srv, wsURL := authWSTestServer(t)
		c, _, err := dialAuthWS(t, srv, wsURL, tok)
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		defer c.Close()

		req := httptest.NewRequest(http.MethodPost, "/api/auth/change",
			strings.NewReader(`{"current":"old-pass","new":"new-pass"}`))
		req.AddCookie(&http.Cookie{Name: "dcrpulse_session", Value: tok})
		w := httptest.NewRecorder()
		auth.RequireAuth(http.HandlerFunc(AuthChangeHandler)).ServeHTTP(w, req)
		if w.Code != http.StatusNoContent {
			t.Fatalf("change = %d %s", w.Code, w.Body.String())
		}

		requireWSClosed(t, c)
	})

	t.Run("initial-setup", func(t *testing.T) {
		restore := auth.PointAtForTest(filepath.Join(t.TempDir(), "config.json"))
		t.Cleanup(restore)

		srv, wsURL := authWSTestServer(t)
		c, _, err := dialAuthWS(t, srv, wsURL, "")
		if err != nil {
			t.Fatalf("pre-auth dial: %v", err)
		}
		defer c.Close()

		req := httptest.NewRequest(http.MethodPost, "/api/auth/setup",
			strings.NewReader(`{"password":"first-pass"}`))
		w := httptest.NewRecorder()
		AuthSetupHandler(w, req)
		if w.Code != http.StatusNoContent {
			t.Fatalf("setup = %d %s", w.Code, w.Body.String())
		}

		requireWSClosed(t, c)

		if c2, resp, err := dialAuthWS(t, srv, wsURL, ""); err == nil {
			c2.Close()
			t.Fatal("unauthenticated client reconnected after setup")
		} else if resp == nil || resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("unauthenticated reconnect status = %v, want 401", resp)
		}
	})

	t.Run("upgrade-races-revocation", func(t *testing.T) {
		withPassword(t, "hunter2")
		tok, err := auth.MintSession()
		if err != nil {
			t.Fatal(err)
		}
		if err := auth.Revoke(); err != nil {
			t.Fatal(err)
		}
		// Simulate a request that passed RequireAuth just before auth.Revoke()
		// by calling upgradeWS directly without RequireAuth in front.
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			conn, ok := upgradeWS(w, r, slog.Disabled, "test", wsBrowserMsgLimit)
			if !ok {
				return
			}
			defer conn.Close()
			for {
				if _, _, err := conn.ReadMessage(); err != nil {
					return
				}
			}
		}))
		t.Cleanup(srv.Close)
		wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")

		c, _, err := dialAuthWS(t, srv, wsURL, tok)
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		defer c.Close()
		requireWSClosed(t, c)
	})
}
