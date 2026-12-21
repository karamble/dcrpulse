// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package msig

import (
	"sync"
	"testing"

	"github.com/decred/dcrd/chaincfg/v3"
)

// TestLadderForConcurrentReadAndExtend verifies that reading or iterating a
// returned *ladderView never races with a concurrent ladderFor call that
// extends the derived window for the same wallet.
func TestLadderForConcurrentReadAndExtend(t *testing.T) {
	params := chaincfg.MainNetParams()
	xpubs := SortXpubs([]string{
		testXpub(t, "race-alice", 1, params),
		testXpub(t, "race-bob", 1, params),
	})
	baseRec := func(nextExt uint32) *WalletRecord {
		return &WalletRecord{
			TempID: "tid-race", Label: "race", M: 2, N: 2, Network: "mainnet",
			HD: true, Xpubs: xpubs,
			Ext: &CursorState{Next: nextExt},
			Int: &CursorState{},
		}
	}

	view, err := ladderFor(baseRec(0))
	if err != nil {
		t.Fatalf("initial ladderFor: %v", err)
	}

	start := make(chan struct{})
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)

	// Reader holds the previously returned *ladderView and ranges over byAddr
	// while the writer extends the ladder, mirroring windowAddresses / History.
	go func() {
		defer wg.Done()
		<-start
		for {
			select {
			case <-done:
				return
			default:
			}
			for addr, e := range view.byAddr {
				if e.Address != addr {
					t.Errorf("corrupted entry: key %s != %s", addr, e.Address)
					return
				}
			}
		}
	}()

	// Writer extends the wallet's cursor concurrently via ladderFor.
	go func() {
		defer wg.Done()
		defer close(done)
		<-start
		for i := uint32(1); i <= 15; i++ {
			if _, err := ladderFor(baseRec(i)); err != nil {
				t.Errorf("extend ladderFor(%d): %v", i, err)
				return
			}
		}
	}()

	close(start)
	wg.Wait()
}
