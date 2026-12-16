// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package handlers

import (
	"context"
	"errors"
	"net/http"

	"dcrpulse/internal/services"
	"dcrpulse/internal/types"
)

// setChainMode is a seam so the handler can be tested without a stack.
var setChainMode = services.SetChainMode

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
			errors.Is(err, services.ErrModeWhilePurchasing):
			http.Error(w, err.Error(), http.StatusConflict)
		default:
			wlltLog.Errorf("Sync mode change to %q: %v", req.Mode, err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}
	writeJSON(w, services.ChainModeStatus())
}
