// Copyright (c) 2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package msig

import "testing"

func TestManualMisattributionDoesNotBurnMIDOrFailActivatingWallet(t *testing.T) {
	hd := newHDHarness(t, "alice", "bob", "carol")
	rec := createManual(t, hd, "alice", 2, "bobby", "carly")
	tempID := rec.TempID

	invite := exportAll(t, hd, "alice", tempID, TypeInvite)[0]
	for _, nick := range []string{"bob", "carol"} {
		importAs(t, hd, nick, invite.Body, "", "", "alice-label")
		hd.as(nick)
		if err := AcceptInviteHD(hd.ctx, tempID, []byte("wallet-pass")); err != nil {
			t.Fatalf("%s accept: %v", nick, err)
		}
	}

	initRec := hd.record("alice", tempID)
	var bobbyUID, carlyUID string
	for _, p := range initRec.Peers {
		switch p.Nick {
		case "bobby":
			bobbyUID = p.UID
		case "carly":
			carlyUID = p.UID
		}
	}

	bobAccept := exportAll(t, hd, "bob", tempID, TypeAccept)[0]
	if res := importAs(t, hd, "alice", bobAccept.Body, tempID, bobbyUID, ""); res.Outcome != "processed" {
		t.Fatalf("bob accept import: %s, want processed", res.Outcome)
	}

	// 1. Pasting Carol's accept while Bobby is selected must report "ignored"
	// and must not burn Carol's MID so re-importing under Carly succeeds.
	carolAccept := exportAll(t, hd, "carol", tempID, TypeAccept)[0]
	if res := importAs(t, hd, "alice", carolAccept.Body, tempID, bobbyUID, ""); res.Outcome != "ignored" {
		t.Fatalf("misattributed carol accept outcome = %q, want \"ignored\"", res.Outcome)
	}
	if res := importAs(t, hd, "alice", carolAccept.Body, tempID, carlyUID, ""); res.Outcome != "processed" {
		t.Fatalf("carol accept re-import under carly outcome = %q, want \"processed\"", res.Outcome)
	}

	// Advance round to StatusActivating and confirm roster on Carol.
	hd.as("alice")
	if err := ActivateRound(hd.ctx, tempID, []byte("wallet-pass")); err != nil {
		t.Fatalf("alice activate: %v", err)
	}
	roster := exportAll(t, hd, "alice", tempID, TypeRoster)[0]
	for _, nick := range []string{"bob", "carol"} {
		co := hd.record(nick, tempID)
		if res := importAs(t, hd, nick, roster.Body, tempID, co.InitiatorUID, ""); res.Outcome != "processed" {
			t.Fatalf("%s roster import: %s", nick, res.Outcome)
		}
		hd.as(nick)
		if err := ConfirmRoster(hd.ctx, tempID, []byte("wallet-pass")); err != nil {
			t.Fatalf("%s confirm: %v", nick, err)
		}
	}

	// 2. Pasting Carol's valid TypeReady while Bobby is selected must NOT destroy
	// Alice's StatusActivating wallet and must leave Carol's TypeReady importable under Carly.
	carolReady := exportAll(t, hd, "carol", tempID, TypeReady)[0]
	hd.as("alice")
	_, _ = ImportFrame(hd.ctx, carolReady.Body, tempID, bobbyUID, "")
	if got := hd.record("alice", tempID); got.Status != StatusActivating {
		t.Fatalf("misattributed TypeReady moved wallet to %s (%s), want %s", got.Status, got.FailReason, StatusActivating)
	}
	if res := importAs(t, hd, "alice", carolReady.Body, tempID, carlyUID, ""); res.Outcome != "processed" {
		t.Fatalf("carol ready re-import under carly outcome = %q, want \"processed\"", res.Outcome)
	}
	bobReady := exportAll(t, hd, "bob", tempID, TypeReady)[0]
	if res := importAs(t, hd, "alice", bobReady.Body, tempID, bobbyUID, ""); res.Outcome != "processed" {
		t.Fatalf("bob ready import outcome = %q, want \"processed\"", res.Outcome)
	}
	if got := hd.record("alice", tempID); got.Status != StatusActive {
		t.Fatalf("wallet status after both ready imports = %s, want %s", got.Status, StatusActive)
	}
}
