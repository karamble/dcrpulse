// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package handlers

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"dcrpulse/internal/services"
	"dcrpulse/internal/types"
)

// setChainMode and dcrdOff are seams so the handlers can be tested without a
// stack.
var (
	setChainMode = services.SetChainMode
	dcrdOff      = services.DcrdOff
)

// GetChainModeHandler reports whether the stack runs a full node or SPV, and
// whether the wallet is still on SPV while a full node catches up.
func GetChainModeHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, services.ChainModeStatus())
}

// SetChainModeHandler switches between a full node and SPV.
func SetChainModeHandler(w http.ResponseWriter, r *http.Request) {
	var req types.SetChainModeRequest
	if !decodeRequest(w, r, &req) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), daemonSwitchTimeout)
	defer cancel()
	if err := setChainMode(ctx, req.Mode); err != nil {
		switch {
		case errors.Is(err, services.ErrUnknownChainMode):
			http.Error(w, err.Error(), http.StatusBadRequest)
		case errors.Is(err, services.ErrModeWhileMixing),
			errors.Is(err, services.ErrModeWhilePurchasing),
			errors.Is(err, services.ErrModeWhileTrading):
			http.Error(w, err.Error(), http.StatusConflict)
		default:
			wlltLog.Errorf("Sync mode change to %q: %v", req.Mode, err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}
	writeJSON(w, services.ChainModeStatus())
}

// fullNodeOnly reports whether a route reads from dcrd and so has nothing to
// answer while the box runs in SPV mode.
func fullNodeOnly(path string) bool {
	switch {
	case path == "/api/dashboard",
		strings.HasPrefix(path, "/api/explorer/"),
		strings.HasPrefix(path, "/api/treasury/"),
		strings.HasPrefix(path, "/api/wallet/privacy/mixpool"),
		strings.HasPrefix(path, "/api/wallet/governance/agendas/") && strings.HasSuffix(path, "/votes"):
		return true
	}
	return false
}

// RequireFullNode answers 409 for the routes that need dcrd while it is off in
// SPV mode, so a page can say so instead of showing a connection error.
func RequireFullNode(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fullNodeOnly(r.URL.Path) && dcrdOff() {
			writeJSONStatus(w, http.StatusConflict, map[string]any{
				"success":       false,
				"message":       "This needs the full node; the box runs in SPV mode.",
				"needsFullNode": true,
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}
