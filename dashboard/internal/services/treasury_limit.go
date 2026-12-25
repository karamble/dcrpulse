// Copyright (c) 2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"context"
	"fmt"
	"sync"

	"dcrpulse/internal/rpc"
	"dcrpulse/internal/types"

	"github.com/decred/dcrd/chaincfg/v3"
	"github.com/decred/dcrd/rpcclient/v8"
)

var treasuryLimitCache struct {
	mu     sync.Mutex
	client *rpcclient.Client
	net    string
	height int64
	limit  *types.TreasurySpendLimit
}

// The treasury spend limit mirrors dcrd's internal/blockchain
// maxTreasuryExpenditureDCP0013, calculateTreasuryBalance and
// sumPastTreasuryChanges, which no RPC exposes. Keep it identical to them.
// dcrd accepts treasury spends only in TVI blocks, so only those carry debits.

// maxTreasuryExpenditureDCP0013 is dcrd's rule for what the treasury may spend
// in the block after a pre-TVI block, given the treasury balance as of that
// next block and what the policy window already spent.
func maxTreasuryExpenditureDCP0013(treasuryBalance, spentRecent, floor int64) (maxSpendable, allowed int64) {
	maxSpendable = (treasuryBalance + spentRecent) * 4 / 100
	if maxSpendable < floor {
		maxSpendable = floor
	}
	if maxSpendable > spentRecent {
		allowed = maxSpendable - spentRecent
	}
	if allowed > treasuryBalance {
		allowed = treasuryBalance
	}
	return maxSpendable, allowed
}

// treasurySpendLimitFloor is dcrd's treasurySpendLimitFloor.
func treasurySpendLimitFloor(p *chaincfg.Params) int64 {
	return (p.BaseSubsidy / 10) * int64(p.TreasuryVoteInterval*p.TreasuryVoteIntervalMultiplier)
}

// treasuryPolicyWindow is the number of blocks dcrd sums spends over.
func treasuryPolicyWindow(p *chaincfg.Params) uint64 {
	return p.TreasuryVoteInterval * p.TreasuryVoteIntervalMultiplier * p.TreasuryExpenditureWindow
}

// treasuryUpdatesAt returns the treasury updates dcrd recorded for a block.
type treasuryUpdatesAt func(ctx context.Context, height int64) ([]int64, error)

// treasurySpendLimitAt computes the DCP-0013 limit for the block after height n,
// whose own treasury balance is balance.
func treasurySpendLimitAt(ctx context.Context, p *chaincfg.Params, n, balance int64, updatesAt treasuryUpdatesAt) (*types.TreasurySpendLimit, error) {
	window := treasuryPolicyWindow(p)
	tvi := int64(p.TreasuryVoteInterval)

	// sumPastTreasuryChanges: every debit over the window ending at n, back to
	// where the treasury records end. Debits sit only in its TVI blocks.
	var spent int64
	oldest := n - int64(window) + 1
	for h := n - n%tvi; h >= oldest && h >= TreasuryActivationHeight; h -= tvi {
		updates, err := updatesAt(ctx, h)
		if err != nil {
			return nil, fmt.Errorf("treasury updates at %d: %w", h, err)
		}
		for _, u := range updates {
			if u < 0 {
				spent += -u
			}
		}
	}

	// calculateTreasuryBalance: the balance at n plus everything maturing in
	// the next block, which was recorded CoinbaseMaturity-1 blocks back.
	var treasuryBalance int64
	if want := n - int64(p.CoinbaseMaturity-1); want >= TreasuryActivationHeight {
		updates, err := updatesAt(ctx, want)
		if err != nil {
			return nil, fmt.Errorf("treasury updates at %d: %w", want, err)
		}
		var net int64
		for _, u := range updates {
			net += u
		}
		treasuryBalance = balance + net
	}

	floor := treasurySpendLimitFloor(p)
	maxSpendable, allowed := maxTreasuryExpenditureDCP0013(treasuryBalance, spent, floor)
	return &types.TreasurySpendLimit{
		Active:             true,
		Height:             n,
		NextTVI:            (n/tvi + 1) * tvi,
		AtTVI:              (n+1)%tvi == 0,
		PolicyWindowBlocks: int64(window),
		SpentInWindowAtoms: spent,
		BalanceAtoms:       treasuryBalance,
		MaxSpendableAtoms:  maxSpendable,
		FloorAtoms:         floor,
		AllowedAtoms:       allowed,
	}, nil
}

// TreasurySpendLimit returns what dcrd's DCP-0013 rule would let the treasury
// spend if the block after the current tip were a TVI block.
func TreasurySpendLimit(ctx context.Context) (*types.TreasurySpendLimit, error) {
	if rpc.DcrdClient == nil {
		return nil, fmt.Errorf("dcrd client not available")
	}
	p, err := chainParams(ctx)
	if err != nil {
		return nil, err
	}
	info, err := rpc.DcrdClient.GetBlockChainInfo(ctx)
	if err != nil {
		return nil, fmt.Errorf("get blockchain info: %w", err)
	}
	if info.Deployments[chaincfg.VoteIDMaxTreasurySpend].Status != "active" {
		return &types.TreasurySpendLimit{}, nil
	}
	client := rpc.DcrdClient
	treasuryLimitCache.mu.Lock()
	if treasuryLimitCache.limit != nil &&
		treasuryLimitCache.client == client &&
		treasuryLimitCache.net == p.Name &&
		treasuryLimitCache.height == info.Blocks {
		cp := *treasuryLimitCache.limit
		treasuryLimitCache.mu.Unlock()
		return &cp, nil
	}
	treasuryLimitCache.mu.Unlock()

	tipHash, err := client.GetBlockHash(ctx, info.Blocks)
	if err != nil {
		return nil, fmt.Errorf("get block hash: %w", err)
	}
	bal, err := client.GetTreasuryBalance(ctx, tipHash, false)
	if err != nil {
		return nil, fmt.Errorf("gettreasurybalance: %w", err)
	}
	res, err := treasurySpendLimitAt(ctx, p, info.Blocks, int64(bal.Balance),
		func(ctx context.Context, h int64) ([]int64, error) {
			hash, err := client.GetBlockHash(ctx, h)
			if err != nil {
				return nil, fmt.Errorf("get block hash: %w", err)
			}
			b, err := client.GetTreasuryBalance(ctx, hash, true)
			if err != nil {
				return nil, fmt.Errorf("gettreasurybalance: %w", err)
			}
			return b.Updates, nil
		})
	if err != nil {
		return nil, err
	}
	cp := *res
	treasuryLimitCache.mu.Lock()
	treasuryLimitCache.client = client
	treasuryLimitCache.net = p.Name
	treasuryLimitCache.height = info.Blocks
	treasuryLimitCache.limit = &cp
	treasuryLimitCache.mu.Unlock()
	return res, nil
}
