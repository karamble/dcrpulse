// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"

	"dcrpulse/internal/rpc"
)

// ErrSwitchWhileTrading refuses a switch that restarts bisonw while it holds
// active orders: it comes back locked, and a matched trade stalls until the
// DEX is unlocked again.
var ErrSwitchWhileTrading = errors.New("cancel your DCRDEX orders, stop its bots and let matched trades settle before switching wallets")

// dexGuardTimeout bounds the order check.
const dexGuardTimeout = 10 * time.Second

// dexOrderCount is a var so tests can stand in for bisonw.
var dexOrderCount = countDexOrders

// dexTradeGuard reports why bisonw must not restart right now, or nil. A DEX
// that cannot be asked refuses the switch.
func dexTradeGuard(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, dexGuardTimeout)
	defer cancel()
	n, err := dexOrderCount(ctx)
	if err != nil {
		return fmt.Errorf("check DCRDEX for active orders: %w", err)
	}
	if n > 0 {
		return ErrSwitchWhileTrading
	}
	return nil
}

// countDexOrders counts bisonw's active and in-flight orders, the set it
// refuses to lock with. No DEX for the active wallet counts as none.
func countDexOrders(ctx context.Context) (int, error) {
	if ActiveWalletIsWatchOnly(ctx) {
		return 0, nil
	}
	c, err := rpc.DcrdexClient()
	switch {
	// No RPC cert yet: bisonw has never run for this wallet.
	case errors.Is(err, rpc.ErrDcrdexNotConfigured), errors.Is(err, os.ErrNotExist):
		return 0, nil
	case err != nil:
		return 0, err
	}
	raw, err := c.MyOrders(ctx, "")
	switch {
	// Nothing listening: bisonw is not running, so nothing trades.
	case errors.Is(err, syscall.ECONNREFUSED):
		return 0, nil
	case err != nil:
		return 0, err
	}
	var orders []json.RawMessage
	if err := json.Unmarshal(raw, &orders); err != nil {
		return 0, fmt.Errorf("parse myorders: %w", err)
	}
	return len(orders), nil
}
