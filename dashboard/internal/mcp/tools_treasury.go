// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package mcp

import (
	"context"
	"errors"
	"fmt"

	"dcrpulse/internal/middleware"
	"dcrpulse/internal/services"
)

// scanStartInput parameterizes treasury_scan_start.
type scanStartInput struct {
	Kind        string `json:"kind" jsonschema:"payments: read the treasury vote blocks for treasury spends (seconds); flows: the payments, then every block for the block reward per month and contributions (minutes)"`
	StartHeight int64  `json:"startHeight,omitempty" jsonschema:"block height both passes start from; defaults to and is clamped to the treasury activation height; at most one above the current chain tip"`
}

// treasuryTools are the read-only "treasury" domain tools plus the local
// blockchain treasury scan (no funds, no scope).
var treasuryTools = []toolDef{
	readTool("treasury", "treasury_info",
		"Get the Decred treasury overview (balance and recent treasury activity).",
		func(ctx context.Context, _ emptyInput) (any, error) { return services.FetchTreasuryInfo(ctx) }),
	readTool("treasury", "treasury_balance_history",
		"Get the treasury balance-over-time series (the first block of every UTC month plus the tip, cached).",
		func(ctx context.Context, _ emptyInput) (any, error) { return services.TreasuryBalanceHistory(ctx) }),
	readTool("treasury", "treasury_scan_progress",
		"Get where the running or last treasury scan stands: its kind, the pass running, and the blocks read.",
		func(ctx context.Context, _ emptyInput) (any, error) { return services.GetScanProgress() }),
	readTool("treasury", "treasury_scan_results",
		"Get what the last treasury scan recorded, one part per pass: the treasury spends (payments), and the block reward per UTC month and contributions (flows), in atoms, each with the block range it covers.",
		func(ctx context.Context, _ emptyInput) (any, error) { return services.GetScanResults(), nil }),
	readTool("treasury", "treasury_scan_start",
		"Start a local blockchain scan for the treasury. kind payments reads the treasury vote blocks for treasury spends; kind flows also reads every block for the block reward and contributions. This reads the chain only; it spends no funds. Allowance shared with the dashboard: payments once per 5 seconds, flows once per minute.",
		func(ctx context.Context, in scanStartInput) (any, error) {
			a, ok := middleware.TreasuryScanFor(in.Kind)
			if !ok {
				return nil, fmt.Errorf(`kind must be "payments" or "flows"`)
			}
			if err := allow(a); err != nil {
				return nil, err
			}
			err := services.TriggerTreasuryScan(ctx, services.ScanKind(in.Kind), in.StartHeight, in.StartHeight)
			if errors.Is(err, services.ErrScanUpToDate) {
				return map[string]any{"started": false, "upToDate": true}, nil
			}
			if err != nil {
				return nil, err
			}
			return map[string]any{"started": true, "kind": in.Kind}, nil
		}),
}
