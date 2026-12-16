// Copyright (c) 2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"sync"
	"time"

	"dcrpulse/internal/rpc"
	"dcrpulse/internal/types"

	"github.com/decred/dcrd/chaincfg/v3"
	"github.com/decred/dcrd/dcrutil/v4"
	"github.com/decred/dcrd/rpcclient/v8"
)

// ScanKind names what a treasury scan collects.
type ScanKind string

const (
	// ScanPayments reads the TVI blocks, the only ones dcrd accepts a treasury
	// spend in, for the treasury spends.
	ScanPayments ScanKind = "payments"
	// ScanFlows brings the payments up to the tip, then reads every block for
	// the block reward and the contributions.
	ScanFlows ScanKind = "flows"
)

var (
	// ErrInvalidScanHeight identifies a start beyond the captured chain tip.
	ErrInvalidScanHeight = errors.New("invalid treasury scan start height")
	// ErrUnknownScanKind identifies a scan kind other than payments or flows.
	ErrUnknownScanKind = errors.New("unknown treasury scan kind")
	// ErrScanUpToDate reports that every requested pass already reaches the tip.
	ErrScanUpToDate = errors.New("the treasury records already reach the chain tip")
)

// treasuryScan is the one treasury scan that runs at a time, and what the last
// one read.
type treasuryScan struct {
	running            bool
	kind, phase        ScanKind
	from, current, tip int64 // Of the pass running or last run
	failed             int   // Blocks the scan could not read
	tspendFound        int
	taddFound          int
	payments           *types.TreasuryPaymentsResults
	flows              *types.TreasuryFlowsResults
}

var (
	scanMutex sync.RWMutex
	scan      treasuryScan
)

// TriggerTreasuryScan starts a scan of kind that continues the payments from
// paymentsFrom and, for a flows scan, the flows from flowsFrom. A pass whose
// start is one above the tip is current and skipped. Once admitted, the scan
// outlives the requesting HTTP/MCP call.
func TriggerTreasuryScan(ctx context.Context, kind ScanKind, paymentsFrom, flowsFrom int64) error {
	if kind != ScanPayments && kind != ScanFlows {
		return fmt.Errorf("%w: %q", ErrUnknownScanKind, kind)
	}
	scanMutex.RLock()
	running := scan.running
	scanMutex.RUnlock()
	if running {
		return fmt.Errorf("scan already in progress")
	}
	client := rpc.DcrdClient
	if client == nil {
		return fmt.Errorf("dcrd client not available")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	tip, err := client.GetBlockCount(ctx)
	if err != nil {
		return fmt.Errorf("get block count for scan: %w", err)
	}
	if tip < TreasuryActivationHeight {
		return fmt.Errorf("%w: chain tip %d is below the treasury activation", ErrInvalidScanHeight, tip)
	}
	paymentsFrom = max(paymentsFrom, TreasuryActivationHeight)
	flowsFrom = max(flowsFrom, TreasuryActivationHeight)
	if paymentsFrom > tip+1 {
		return fmt.Errorf("%w: payments start %d exceeds current chain tip %d", ErrInvalidScanHeight, paymentsFrom, tip)
	}
	if kind == ScanFlows && flowsFrom > tip+1 {
		return fmt.Errorf("%w: flows start %d exceeds current chain tip %d", ErrInvalidScanHeight, flowsFrom, tip)
	}
	runPayments := paymentsFrom <= tip
	runFlows := kind == ScanFlows && flowsFrom <= tip
	if !runPayments && !runFlows {
		return ErrScanUpToDate
	}

	scanMutex.Lock()
	defer scanMutex.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if scan.running {
		return fmt.Errorf("scan already in progress")
	}
	scan = treasuryScan{running: true, kind: kind}
	go runTreasuryScan(client, tip, paymentsFrom, flowsFrom, runPayments, runFlows)
	return nil
}

// runTreasuryScan runs the admitted passes up to tip. A pass stops at the first
// block it cannot read, and a stopped payments pass ends the scan, so the
// payments never trail the flows.
func runTreasuryScan(client *rpcclient.Client, tip, paymentsFrom, flowsFrom int64, runPayments, runFlows bool) {
	ctx := context.Background()
	defer func() {
		scanMutex.Lock()
		scan.running = false
		scanMutex.Unlock()
	}()
	params, err := chainParams(ctx)
	if err != nil {
		govnLog.Errorf("Treasury scan cannot start: %v", err)
		scanMutex.Lock()
		scan.failed = 1
		scanMutex.Unlock()
		return
	}
	if runPayments && !scanPayments(ctx, client, params, paymentsFrom, tip) {
		return
	}
	if runFlows {
		scanFlows(ctx, client, params, flowsFrom, tip)
	}
}

// scanPayments reads the TVI blocks from from through tip for the treasury
// spends, and reports whether it reached the tip.
func scanPayments(ctx context.Context, client *rpcclient.Client, params *chaincfg.Params, from, tip int64) bool {
	res := &types.TreasuryPaymentsResults{FromHeight: from, ToHeight: from - 1, TSpends: []types.TSpendHistory{}}
	scanMutex.Lock()
	scan.phase, scan.from, scan.current, scan.tip, scan.payments = ScanPayments, from, from, tip, res
	scanMutex.Unlock()
	govnLog.Infof("Starting treasury payments scan from block %d to %d", from, tip)

	tvi := int64(params.TreasuryVoteInterval)
	for h := (from + tvi - 1) / tvi * tvi; h <= tip; h += tvi {
		scanMutex.Lock()
		scan.current = h
		scanMutex.Unlock()
		spends, err := readBlockRetry(ctx, h, func(ctx context.Context, h int64) ([]types.TSpendHistory, error) {
			return readTreasurySpends(ctx, client, h, params)
		})
		if err != nil {
			govnLog.Errorf("Treasury payments scan stops at block %d after %d attempts: %v", h, scanBlockAttempts, err)
			scanMutex.Lock()
			res.ToHeight = h - 1
			scan.failed = 1
			scanMutex.Unlock()
			return false
		}
		scanMutex.Lock()
		res.TSpends = append(res.TSpends, spends...)
		res.ToHeight = h
		scan.tspendFound += len(spends)
		scanMutex.Unlock()
		for _, t := range spends {
			govnLog.Infof("TSpend found at height %d: %s (%v)", h, t.TxHash, dcrutil.Amount(t.AmountAtoms))
		}
	}

	scanMutex.Lock()
	res.ToHeight = tip
	scan.current = tip
	found := scan.tspendFound
	scanMutex.Unlock()
	govnLog.Infof("Treasury payments scan complete. Found %d TSpends", found)
	return true
}

// scanFlows reads every block from from through tip for the block reward per
// UTC month and the contributions.
func scanFlows(ctx context.Context, client *rpcclient.Client, params *chaincfg.Params, from, tip int64) {
	res := &types.TreasuryFlowsResults{FromHeight: from, ToHeight: from - 1,
		TAdds: []types.TreasuryTAdd{}, TBaseByMonth: map[string]int64{}}
	scanMutex.Lock()
	scan.phase, scan.from, scan.current, scan.tip, scan.flows = ScanFlows, from, from, tip, res
	scanMutex.Unlock()
	govnLog.Infof("Starting treasury flows scan from block %d to %d", from, tip)

	for h := from; h <= tip; h++ {
		scanMutex.Lock()
		scan.current = h
		scanMutex.Unlock()
		f, err := readBlockRetry(ctx, h, func(ctx context.Context, h int64) (*treasuryFlows, error) {
			return readTreasuryFlows(ctx, client, h, params)
		})
		if err != nil {
			govnLog.Errorf("Treasury flows scan stops at block %d after %d attempts: %v", h, scanBlockAttempts, err)
			scanMutex.Lock()
			scan.failed = 1
			scanMutex.Unlock()
			return
		}
		scanMutex.Lock()
		res.TBaseByMonth[flowMonth(f.time)] += f.tbase
		res.TAdds = append(res.TAdds, f.tadds...)
		res.ToHeight = h
		scan.taddFound += len(f.tadds)
		scanMutex.Unlock()
	}

	scanMutex.RLock()
	found := scan.taddFound
	scanMutex.RUnlock()
	govnLog.Infof("Treasury flows scan complete. Found %d contributions", found)
}

// GetScanProgress returns where the running or last treasury scan stands.
func GetScanProgress() (*types.TreasuryScanProgress, error) {
	scanMutex.RLock()
	defer scanMutex.RUnlock()

	p := &types.TreasuryScanProgress{
		IsScanning:    scan.running,
		Kind:          string(scan.kind),
		Phase:         string(scan.phase),
		FromHeight:    scan.from,
		CurrentHeight: scan.current,
		TotalHeight:   scan.tip,
		TSpendFound:   scan.tspendFound,
		TAddFound:     scan.taddFound,
		FailedBlocks:  scan.failed,
	}
	if scan.phase != "" && scan.tip >= scan.from {
		p.Progress = float64(scan.current-scan.from+1) / float64(scan.tip-scan.from+1) * 100
	}
	switch {
	case scan.running && scan.phase == ScanFlows:
		p.Message = "Reading every block for the block reward and contributions"
	case scan.running:
		p.Message = "Reading the treasury vote blocks for payments"
	case scan.failed > 0:
		p.Message = "Stopped at a block that could not be read; refresh again to continue from it"
	case scan.kind == ScanFlows:
		p.Message = fmt.Sprintf("Found %d treasury spends and %d contributions", scan.tspendFound, scan.taddFound)
	case scan.kind == ScanPayments:
		p.Message = fmt.Sprintf("Found %d treasury spends", scan.tspendFound)
	default:
		p.Message = "No scan in progress"
	}
	return p, nil
}

// GetScanResults returns what the last scan recorded, one part per pass it ran.
func GetScanResults() types.TreasuryScanResults {
	scanMutex.RLock()
	defer scanMutex.RUnlock()

	r := types.TreasuryScanResults{Kind: string(scan.kind)}
	if p := scan.payments; p != nil {
		r.Payments = &types.TreasuryPaymentsResults{
			FromHeight: p.FromHeight,
			ToHeight:   p.ToHeight,
			TSpends:    append([]types.TSpendHistory{}, p.TSpends...),
		}
	}
	if f := scan.flows; f != nil {
		r.Flows = &types.TreasuryFlowsResults{
			FromHeight:   f.FromHeight,
			ToHeight:     f.ToHeight,
			TAdds:        append([]types.TreasuryTAdd{}, f.TAdds...),
			TBaseByMonth: maps.Clone(f.TBaseByMonth),
		}
	}
	return r
}
