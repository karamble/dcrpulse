// Copyright (c) 2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package msig

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestInboundRosterTransientTipErrorDoesNotBurnMID(t *testing.T) {
	hd := newHDHarness(t, "alice", "bob")
	bob := hd.nodeByNick("bob")
	hd.as("alice")
	rec, err := CreateSharedWalletHD(hd.ctx, "roster tip drill", 2, []InviteePeer{{UID: bob.uid, Nick: bob.nick}}, "", []byte("wallet-pass"))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	hd.pump()

	hd.as("bob")
	if err := AcceptInviteHD(hd.ctx, rec.TempID, []byte("wallet-pass")); err != nil {
		t.Fatalf("bob accept: %v", err)
	}
	hd.pump()

	hd.as("alice")
	if err := ActivateRound(hd.ctx, rec.TempID, []byte("wallet-pass")); err != nil {
		t.Fatalf("alice activate: %v", err)
	}
	if len(hd.queue) == 0 {
		t.Fatal("expected queued TypeRoster frame from alice")
	}
	rosterFrame := hd.queue[0]

	// Fail tipHeightSeam once when the roster first arrives at Bob.
	origTip := tipHeightSeam
	tipHeightSeam = func(context.Context) (int64, error) {
		return 0, fmt.Errorf("dcrwallet RPC temporarily unavailable")
	}
	hd.pump()
	tipHeightSeam = origTip

	if got := hd.record("bob", rec.TempID).Status; got != StatusAccepted {
		t.Fatalf("bob status during tip error = %s, want %s", got, StatusAccepted)
	}

	// Re-deliver the same roster frame (as catch-up or manual re-import does).
	hd.as("bob")
	handleInbound(rosterFrame.from.uid, rosterFrame.from.nick, rosterFrame.body, time.Now())

	if got := hd.record("bob", rec.TempID).Status; got != StatusConfirming {
		t.Fatalf("bob status after roster redelivery = %s, want %s (MID was burned on transient tip failure)", got, StatusConfirming)
	}
}
