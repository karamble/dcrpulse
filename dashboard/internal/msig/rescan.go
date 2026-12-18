// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package msig

import (
	"context"
	"fmt"
	"time"

	"dcrpulse/internal/services"
)

// Rescan seams: whether a covering pass ran to its end, whether one runs
// now, and which addresses the wallet ever saw paid.
var (
	rescanCoveredSeam     = services.RescanCoveredSince
	rescanBusySeam        = services.RescanBusy
	addressesReceivedSeam = services.AddressesReceived
)

// rescanRetryAfter is how long an owed rescan waits for its pass before it
// is asked for again, once no rescan runs.
const rescanRetryAfter = time.Minute

// requestRescan records that a shared wallet needs a wallet rescan from
// height from, then asks for it. The record stays until a pass that started
// after this request ran to its end, so a lost pass is asked for again.
func requestRescan(store *Store, tempID string, from int64) {
	from = max(from, 0)
	now := time.Now().UnixNano()
	if err := store.UpdateWallet(tempID, func(r *WalletRecord) error {
		if r.PendingRescan != nil {
			from = min(from, r.PendingRescan.From)
		}
		r.PendingRescan = &RescanRequest{From: from, RequestedAt: now}
		return nil
	}); err != nil {
		msigLog.Warnf("record the rescan for %s: %v", tempID, err)
	}
	rescanSeam(from)
}

// settleRescans follows the rescans the active wallet's shared wallets are
// owed. Once a covering pass ran, it marks the addresses the wallet saw paid
// as used and, when that widened a window, asks for the next pass; a pass
// that never came is asked for again once no rescan runs.
func settleRescans(ctx context.Context, store *Store, now time.Time) {
	if store.WalletName() != activeWalletSeam() {
		return
	}
	for _, rec := range store.Wallets() {
		req := rec.PendingRescan
		if req == nil {
			continue
		}
		asked := time.Unix(0, req.RequestedAt)
		if !rescanCoveredSeam(req.From, asked) {
			if !rescanBusySeam() && now.Sub(asked) > rescanRetryAfter {
				requestRescan(store, rec.TempID, req.From)
			}
			continue
		}
		grown, err := discoverUsage(ctx, store, rec)
		if err != nil {
			msigLog.Warnf("find the addresses %q used: %v", rec.Label, err)
			continue
		}
		if grown {
			msigLog.Infof("%q used addresses beyond its window; rescanning from %d", rec.Label, req.From)
			requestRescan(store, rec.TempID, req.From)
			continue
		}
		if err := store.UpdateWallet(rec.TempID, func(r *WalletRecord) error {
			if r.PendingRescan == nil || r.PendingRescan.RequestedAt != req.RequestedAt {
				return fmt.Errorf("the rescan request changed")
			}
			r.PendingRescan = nil
			return nil
		}); err != nil {
			continue
		}
		msigLog.Infof("rescan for %q complete", rec.Label)
	}
}

// discoverUsage marks every ladder address the wallet ever saw paid, spent
// or not, as used and widens the windows a gap past the last one. It reports
// whether that imported new addresses, whose history needs a rescan.
func discoverUsage(ctx context.Context, store *Store, rec *WalletRecord) (bool, error) {
	if !rec.HD || rec.Status != StatusActive {
		return false, nil
	}
	view, err := ladderFor(rec)
	if err != nil {
		return false, err
	}
	addrs, err := windowAddresses(rec)
	if err != nil {
		return false, err
	}
	used, err := addressesReceivedSeam(ctx, addrs)
	if err != nil {
		return false, err
	}
	extUsed := cursorValue(rec.Ext).LastUsed
	intUsed := cursorValue(rec.Int).LastUsed
	for a := range used {
		e, ok := view.byAddr[a]
		if !ok {
			continue
		}
		switch e.Branch {
		case BranchExternal:
			extUsed = max(extUsed, e.Index+1)
		case BranchInternal:
			intUsed = max(intUsed, e.Index+1)
		}
	}
	if extUsed == cursorValue(rec.Ext).LastUsed && intUsed == cursorValue(rec.Int).LastUsed {
		return false, nil
	}
	if err := markUsed(store, rec.TempID, extUsed, intUsed); err != nil {
		return false, err
	}
	return ensureWindowImported(ctx, store, rec.TempID)
}

// markUsed raises the branch cursors past the given used indices.
func markUsed(store *Store, tempID string, extUsed, intUsed uint32) error {
	return store.UpdateWallet(tempID, func(r *WalletRecord) error {
		ec := cursorFor(r, BranchExternal)
		ec.LastUsed = max(ec.LastUsed, extUsed)
		ec.Next = max(ec.Next, extUsed)
		ic := cursorFor(r, BranchInternal)
		ic.LastUsed = max(ic.LastUsed, intUsed)
		ic.Next = max(ic.Next, intUsed)
		return nil
	})
}
