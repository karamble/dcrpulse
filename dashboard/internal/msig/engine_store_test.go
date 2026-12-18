// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package msig

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

// pumpDropping delivers queued frames like pump, dropping those drop selects.
func (hd *hdHarness) pumpDropping(drop func(f hsFrame, msg *Message) bool) {
	for len(hd.queue) > 0 {
		f := hd.queue[0]
		hd.queue = hd.queue[1:]
		if fr, err := Parse(f.body, time.Now()); err == nil {
			if msg, err := DecodeMessage(fr.Payload); err == nil && drop(f, msg) {
				continue
			}
		}
		prev := hd.current
		hd.current = hd.nodes[f.to]
		handleInbound(f.from.uid, f.from.nick, f.body, time.Now())
		hd.current = prev
	}
}

// A member who confirmed never fails by clock: its ready may already have
// made the wallet live for the others, and the attestation set completes it.
func TestAttestedMemberNeverExpires(t *testing.T) {
	hd := newHDHarness(t, "alice", "bob")
	tempID := hd.createHD(t, 2, "alice", "bob")
	hd.acceptAll(t, tempID, "bob")
	hd.as("alice")
	if err := ActivateRound(hd.ctx, tempID, []byte("wallet-pass")); err != nil {
		t.Fatal(err)
	}
	hd.pump()
	hd.as("bob")
	if err := ConfirmRoster(hd.ctx, tempID, []byte("wallet-pass")); err != nil {
		t.Fatal(err)
	}
	bs := hd.store("bob")
	if err := bs.UpdateWallet(tempID, func(r *WalletRecord) error {
		r.CreatedAt = time.Now().Add(-roundExpiry - time.Minute).Unix()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	expireStaleRounds(bs)
	if rec := hd.record("bob", tempID); rec.Status != StatusAttested {
		t.Fatalf("bob is %s after the round horizon, want attested", rec.Status)
	}
	hd.pump()
	if a, b := hd.record("alice", tempID), hd.record("bob", tempID); a.Status != StatusActive || b.Status != StatusActive {
		t.Fatalf("alice %s, bob %s; want both active", a.Status, b.Status)
	}
}

// An initiator that withholds the attestation set from one member cannot
// strand it: another member passes the set on.
func TestWithheldAttestSetReachesAMemberThroughAnother(t *testing.T) {
	hd := newHDHarness(t, "alice", "bob", "carol")
	tempID := hd.createHD(t, 2, "alice", "bob", "carol")
	hd.acceptAll(t, tempID, "bob", "carol")
	hd.as("alice")
	if err := ActivateRound(hd.ctx, tempID, []byte("wallet-pass")); err != nil {
		t.Fatal(err)
	}
	hd.pump()
	for _, nick := range []string{"bob", "carol"} {
		hd.as(nick)
		if err := ConfirmRoster(hd.ctx, tempID, []byte("wallet-pass")); err != nil {
			t.Fatalf("%s confirm: %v", nick, err)
		}
	}
	alice, bob := hd.nodeByNick("alice"), hd.nodeByNick("bob")
	hd.pumpDropping(func(f hsFrame, msg *Message) bool {
		return msg.Type == TypeAttestSet && f.from == alice && f.to == bob.uid
	})
	for _, nick := range []string{"alice", "bob", "carol"} {
		if rec := hd.record(nick, tempID); rec.Status != StatusActive {
			t.Fatalf("%s is %s, want active", nick, rec.Status)
		}
	}
}

// A cancel after the roster arrived is ignored: the member may have signed.
func TestLateCancelIsIgnored(t *testing.T) {
	hd := newHDHarness(t, "alice", "bob")
	tempID := hd.createHD(t, 2, "alice", "bob")
	hd.acceptAll(t, tempID, "bob")
	hd.as("alice")
	if err := ActivateRound(hd.ctx, tempID, []byte("wallet-pass")); err != nil {
		t.Fatal(err)
	}
	hd.pump()
	hd.as("bob")
	if err := ConfirmRoster(hd.ctx, tempID, []byte("wallet-pass")); err != nil {
		t.Fatal(err)
	}
	hd.queue = nil
	payload, err := EncodeMessage(&Message{Type: TypeInviteCancel, TempID: tempID})
	if err != nil {
		t.Fatal(err)
	}
	mid, _ := NewID()
	body, _ := Encode(payload, mid, time.Now().Add(time.Hour))
	alice := hd.nodeByNick("alice")
	hd.current = hd.nodeByNick("bob")
	handleInbound(alice.uid, alice.nick, body, time.Now())
	if rec := hd.record("bob", tempID); rec.Status != StatusAttested {
		t.Fatalf("a late cancel moved bob to %s", rec.Status)
	}
}

// Frames of a wallet that is not active wait in its outbox and never go out
// under the active wallet's identity.
func TestInactiveWalletFramesWait(t *testing.T) {
	hd := newHDHarness(t, "alice", "bob", "dave")
	origSend := sendPMSeam
	sendPMSeam = func(ctx context.Context, uid, body string) error { return fmt.Errorf("relay offline") }
	tempID := hd.createHD(t, 2, "alice", "bob")
	sendPMSeam = origSend
	if n := len(hd.store("alice").PendingOutbox()); n != 1 {
		t.Fatalf("%d invites pending, want 1", n)
	}

	hd.as("dave")
	runSweep(hd.ctx)
	if n := len(hd.store("alice").PendingOutbox()); n != 1 {
		t.Fatalf("alice's invite left her outbox while dave was active: %d pending", n)
	}
	if len(hd.queue) != 0 {
		t.Fatalf("frames went out under dave's identity: %+v", hd.queue)
	}

	// A frame alice's wallet sends while dave's is active waits too.
	if err := sendFrame(hd.store("alice"), hd.nodeByNick("bob").uid, &Message{Type: TypeInviteCancel, TempID: tempID}, ""); err != nil {
		t.Fatal(err)
	}
	if n := len(hd.store("alice").PendingOutbox()); n != 2 || len(hd.queue) != 0 {
		t.Fatalf("a frame from alice's wallet went out under dave's identity: %d pending, %d sent", n, len(hd.queue))
	}
	hd.queue = nil
	if err := hd.store("alice").MarkOutboxSent(hd.store("alice").PendingOutbox()[1].MID, hd.nodeByNick("bob").uid); err != nil {
		t.Fatal(err)
	}

	hd.as("alice")
	runSweep(hd.ctx)
	if n := len(hd.store("alice").PendingOutbox()); n != 0 {
		t.Fatalf("alice's invite still pending once she is active: %d", n)
	}
	hd.pumpTo("bob")
	if rec := hd.record("bob", tempID); rec.InitiatorUID != hd.nodeByNick("alice").uid {
		t.Fatalf("bob's initiator is %s, want alice", rec.InitiatorUID)
	}
}

// A payment's signing deadline does not run out while its wallet is not
// active; it moves on once the wallet is active again.
func TestInactiveWalletHopsDoNotTimeOut(t *testing.T) {
	sh, tempID := newSpendHarness(t, 2, "alice", "bob", "carol")
	rec := sh.record("alice", tempID)
	sh.fund(rec.Address, 500_000_000, 0)
	sh.as("alice")
	p, err := ProposeSpend(sh.ctx, tempID, []Recipient{{Address: rec.Address, Atoms: 100_000_000}},
		false, []string{sh.nodeByNick("bob").uid, sh.nodeByNick("carol").uid}, "", 0, []byte("pass"))
	if err != nil {
		t.Fatal(err)
	}
	sh.queue = nil
	if err := sh.store("alice").UpdateProposal(tempID, p.TxID, false, func(_ *WalletRecord, q *Proposal) error {
		for _, h := range q.Queue {
			if h.State == HopSent {
				h.Deadline = time.Now().Add(-time.Minute).Unix()
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	hopState := func() string {
		return sh.proposal(t, "alice", tempID, p.TxID).Queue[0].State
	}

	sh.as("bob")
	sweepProposals(sh.ctx, sh.store("alice"))
	if s := hopState(); s != HopSent {
		t.Fatalf("bob's hop is %s while alice's wallet is not active, want sent", s)
	}
	sh.as("alice")
	sweepProposals(sh.ctx, sh.store("alice"))
	if s := hopState(); s != HopTimeout {
		t.Fatalf("bob's hop is %s once alice is active, want timed out", s)
	}
}

// sendSignedInvite delivers one invite from sender to to, signed the way a
// real initiator signs it.
func (hd *hdHarness) sendSignedInvite(t *testing.T, sender, to string) string {
	t.Helper()
	from := hd.nodeByNick(sender)
	hd.as(sender)
	xpub, err := accountXpubSeam(hd.ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := NewID()
	sig, err := signMessageSeam(hd.ctx, 1, "", AttestInviteMessage("simnet", id, from.uid, xpub), []byte("wallet-pass"))
	if err != nil {
		t.Fatal(err)
	}
	payload, err := EncodeMessage(&Message{Type: TypeInvite, Ver: ProtoHD, TempID: id,
		Label: "spam", M: 2, N: 2, Network: "simnet", Xpub: xpub, Attest: sig})
	if err != nil {
		t.Fatal(err)
	}
	mid, _ := NewID()
	body, _ := Encode(payload, mid, time.Now().Add(time.Hour))
	hd.current = hd.nodeByNick(to)
	handleInbound(from.uid, from.nick, body, time.Now())
	return id
}

func openInvites(s *Store) int {
	n := 0
	for _, r := range s.Wallets() {
		if r.Role == RoleCosigner && r.Status == StatusInvited {
			n++
		}
	}
	return n
}

// One contact keeps at most 3 open invites here, and all contacts together
// at most 20.
func TestInviteCaps(t *testing.T) {
	hd := newHDHarness(t, "victim", "mallory", "trent")
	for range 300 {
		hd.sendSignedInvite(t, "mallory", "victim")
	}
	s := hd.store("victim")
	if n := openInvites(s); n != maxOpenInvitesPerSender {
		t.Fatalf("%d open invites from one contact, want %d", n, maxOpenInvitesPerSender)
	}

	// Fill up to the total with invites from other contacts.
	for i := openInvites(s); i < maxOpenInvites; i++ {
		id, _ := NewID()
		if err := s.PutWallet(&WalletRecord{
			TempID: id, Label: "other", M: 2, N: 2, Network: "simnet", HD: true,
			Role: RoleCosigner, Status: StatusInvited, InitiatorUID: fmt.Sprintf("%064x", i+1),
		}); err != nil {
			t.Fatal(err)
		}
	}
	hd.sendSignedInvite(t, "trent", "victim")
	if n := openInvites(s); n != maxOpenInvites {
		t.Fatalf("%d open invites in total, want %d", n, maxOpenInvites)
	}
}

// Invites never accepted are deleted a while after they ended; anything
// accepted, or still open, stays.
func TestDeadInvitesArePruned(t *testing.T) {
	hd := newHDHarness(t, "victim", "mallory")
	declined := hd.sendSignedInvite(t, "mallory", "victim")
	open := hd.sendSignedInvite(t, "mallory", "victim")
	s := hd.store("victim")
	if err := s.UpdateWallet(declined, func(r *WalletRecord) error {
		r.Status = StatusDeclined
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	accepted, _ := NewID()
	if err := s.PutWallet(&WalletRecord{
		TempID: accepted, Label: "kept", M: 2, N: 2, Network: "simnet", HD: true,
		Role: RoleCosigner, Status: StatusFailed, OwnHD: &OwnHDKey{Xpub: "x", Account: 3},
	}); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	pruneDeadInvites(s, now.Add(time.Hour))
	if _, ok := s.Wallet(declined); !ok {
		t.Fatalf("a freshly declined invite was deleted")
	}
	pruneDeadInvites(s, now.Add(deadInviteAge+time.Hour))
	if _, ok := s.Wallet(declined); ok {
		t.Fatalf("an ended invite outlived its horizon")
	}
	for _, id := range []string{open, accepted} {
		if _, ok := s.Wallet(id); !ok {
			t.Fatalf("record %s was deleted", id)
		}
	}
}

// The journal forgets ids past the replay horizon, and only those.
func TestJournalPruned(t *testing.T) {
	hd := newHDHarness(t, "alice")
	s := hd.store("alice")
	now := time.Now()
	if _, err := s.MarkProcessed("aa", now.Add(-journalHorizon-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MarkProcessed("bb", now); err != nil {
		t.Fatal(err)
	}
	if err := s.PruneJournal(now); err != nil {
		t.Fatal(err)
	}
	if s.SeenMid("aa") || !s.SeenMid("bb") {
		t.Fatalf("after pruning: old seen %v, fresh seen %v", s.SeenMid("aa"), s.SeenMid("bb"))
	}
}

// A write that fails to persist leaves memory as the file has it, and a
// callback that fails leaves nothing behind.
func TestFailedWritesLeaveNothingBehind(t *testing.T) {
	hd := newHDHarness(t, "alice", "bob")
	tempID := hd.createHD(t, 2, "alice", "bob")
	s := hd.store("alice")
	orig := writeStoreSeam
	t.Cleanup(func() { writeStoreSeam = orig })
	failing := func(string, any) error { return errors.New("disk full") }

	writeStoreSeam = failing
	if err := s.UpdateWallet(tempID, func(r *WalletRecord) error {
		r.Label = "changed"
		return nil
	}); err == nil {
		t.Fatal("a failed save reported success")
	}
	if err := s.UpdateProposal(tempID, "ab", true, func(_ *WalletRecord, p *Proposal) error {
		p.Status = ProposalCollecting
		return nil
	}); err == nil {
		t.Fatal("a failed proposal save reported success")
	}
	if err := s.PutWallet(&WalletRecord{TempID: "00ff", Label: "new", Role: RoleCosigner}); err == nil {
		t.Fatal("a failed insert reported success")
	}
	writeStoreSeam = orig

	if err := s.UpdateWallet(tempID, func(r *WalletRecord) error {
		r.Label = "half"
		return errors.New("changed my mind")
	}); err == nil {
		t.Fatal("the callback error was lost")
	}
	if err := s.UpdateProposal(tempID, "cd", true, func(_ *WalletRecord, p *Proposal) error {
		p.Status = ProposalCollecting
		return errors.New("changed my mind")
	}); err == nil {
		t.Fatal("the proposal callback error was lost")
	}
	// The next successful save must not carry anything above.
	if err := s.UpdateWallet(tempID, func(*WalletRecord) error { return nil }); err != nil {
		t.Fatal(err)
	}
	for _, view := range []*Store{s, mustOpen(t, s.path, s.walletName)} {
		rec, ok := view.Wallet(tempID)
		if !ok || rec.Label != "hd drill" {
			t.Fatalf("label is %q, want the original", rec.Label)
		}
		if _, _, ok := view.Proposal(tempID, "ab"); ok {
			t.Fatal("a proposal whose save failed survived")
		}
		if _, _, ok := view.Proposal(tempID, "cd"); ok {
			t.Fatal("a proposal whose callback failed survived")
		}
		if _, ok := view.Wallet("00ff"); ok {
			t.Fatal("a record whose insert failed survived")
		}
	}
}

func mustOpen(t *testing.T, path, walletName string) *Store {
	t.Helper()
	s, err := openStore(path, walletName)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
