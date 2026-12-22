// Copyright (c) 2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package msig

import (
	"strings"
	"testing"
)

func TestCreateSharedWalletHDValidatesBeforeCreatingAccount(t *testing.T) {
	hd := newHDHarness(t, "alice", "bob")
	alice := hd.nodeByNick("alice")
	bob := hd.nodeByNick("bob")
	hd.as("alice")

	// 1. Self-invite and malformed UIDs must be refused before allocating a dedicated account.
	for _, bad := range []InviteePeer{
		{UID: alice.uid, Nick: "alice"},
		{UID: "AABB" + bob.uid[4:], Nick: "bob"},
		{UID: "short", Nick: "bob"},
	} {
		if _, err := CreateSharedWalletHD(hd.ctx, "bad invite", 2, []InviteePeer{bad}, "", []byte("wallet-pass")); err == nil {
			t.Fatalf("CreateSharedWalletHD accepted invalid invitee %+v", bad)
		}
		if got := len(hd.accounts[alice.uid]); got != 0 {
			t.Fatalf("CreateSharedWalletHD allocated %d dedicated account(s) before rejecting %+v", got, bad)
		}
	}

	// 2. A Bison Relay contact whose profile nick exceeds MaxLabelLen must be clamped
	// so EncodeMessage succeeds and delivers the invite rather than stranding the round.
	longNick := strings.Repeat("b", MaxLabelLen+10)
	rec, err := CreateSharedWalletHD(hd.ctx, "long nick round", 2, []InviteePeer{{UID: bob.uid, Nick: longNick}}, "", []byte("wallet-pass"))
	if err != nil {
		t.Fatalf("CreateSharedWalletHD with long BR nick failed: %v", err)
	}
	hd.pump()
	if _, ok := hd.store("bob").Wallet(rec.TempID); !ok {
		t.Fatalf("bob never received TypeInvite when his BR contact nick exceeded MaxLabelLen")
	}
}
