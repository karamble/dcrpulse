// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package msig

import (
	"strings"
	"testing"
	"time"
)

func TestCosignerWindowRunsFrom15MinutesTo6Hours(t *testing.T) {
	sh, tempID := newSpendHarness(t, 2, "alice", "bob", "carol")
	rec := sh.record("alice", tempID)
	sh.fund(rec.Address, 500_000_000, 0)
	sh.as("alice")
	queue := []string{sh.nodeByNick("bob").uid, sh.nodeByNick("carol").uid}
	propose := func(ttl time.Duration) error {
		_, err := ProposeSpend(sh.ctx, tempID, []Recipient{{Address: rec.Address, Atoms: 100_000_000}}, false,
			queue, "", ttl, []byte("pass"))
		return err
	}
	for _, ttl := range []time.Duration{14 * time.Minute, 6*time.Hour + time.Minute, 24 * time.Hour} {
		if err := propose(ttl); err == nil || !strings.Contains(err.Error(), "between 15 minutes and 6 hours") {
			t.Fatalf("window %v: %v", ttl, err)
		}
	}
	if err := propose(15 * time.Minute); err != nil {
		t.Fatalf("15-minute window refused: %v", err)
	}
}

func TestClosedWindowMovesOnWithoutTheSweep(t *testing.T) {
	sh, tempID := newSpendHarness(t, 2, "alice", "bob", "carol")
	rec := sh.record("alice", tempID)
	sh.fund(rec.Address, 500_000_000, 0)
	sh.as("alice")
	prop, err := ProposeSpend(sh.ctx, tempID, []Recipient{{Address: rec.Address, Atoms: 100_000_000}}, false,
		[]string{sh.nodeByNick("bob").uid, sh.nodeByNick("carol").uid}, "", 15*time.Minute, []byte("pass"))
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	store := sh.store("alice")
	first := sh.proposal(t, "alice", tempID, prop.TxID).Queue[0]
	if first.State != HopSent || first.Deadline-time.Now().Unix() > int64((15*time.Minute)/time.Second) {
		t.Fatalf("first hop: %+v", first)
	}

	// Still open: nothing moves.
	timeoutHops(store)
	if q := sh.proposal(t, "alice", tempID, prop.TxID).Queue; q[0].State != HopSent || q[1].State != HopPending {
		t.Fatalf("an open window moved on: %+v %+v", q[0], q[1])
	}

	if err := store.UpdateProposal(tempID, prop.TxID, false, func(_ *WalletRecord, p *Proposal) error {
		p.Queue[0].Deadline = time.Now().Add(-time.Minute).Unix()
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Another wallet active: the next cosigner is not asked under its identity.
	sh.as("bob")
	timeoutHops(store)
	if q := sh.proposal(t, "alice", tempID, prop.TxID).Queue; q[0].State != HopSent {
		t.Fatalf("moved on while another wallet was active: %+v", q[0])
	}

	sh.as("alice")
	timeoutHops(store)
	q := sh.proposal(t, "alice", tempID, prop.TxID).Queue
	if q[0].State != HopTimeout || q[1].State != HopSent {
		t.Fatalf("after the window closed: %+v %+v", q[0], q[1])
	}
}
