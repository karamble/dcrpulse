// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package msig

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/decred/dcrd/chaincfg/v3"
)

// relayVia re-addresses every queued frame bound for via so it reaches to as
// if via had sent it itself: a contact forwarding payloads verbatim.
func relayVia(hd *hdHarness, via, to string) int {
	v, dst := hd.nodeByNick(via), hd.nodeByNick(to)
	n := 0
	for i := range hd.queue {
		if hd.queue[i].to == v.uid {
			hd.queue[i].from = v
			hd.queue[i].to = dst.uid
			n++
		}
	}
	return n
}

// An invitee who holds no key (carol) forwards the initiator's invite to a
// third party (bob) and relays every reply back. The proofs name who sent
// them, so the relayed round never goes active on either side.
func TestHDRelayedRoundNeverActivates(t *testing.T) {
	hd := newHDHarness(t, "alice", "bob", "carol")
	tempID := hd.createHD(t, 2, "alice", "carol")
	if relayVia(hd, "carol", "bob") != 1 {
		t.Fatal("expected one invite to carol")
	}
	hd.pumpTo("bob")
	if _, ok := hd.store("bob").Wallet(tempID); ok {
		t.Fatalf("bob took an invite carol passed on from alice")
	}

	// Even an invite carol passes on as her own cannot be answered into
	// alice's round: bob's proof names carol as the initiator it answers.
	hd.as("bob")
	if err := hd.store("bob").PutWallet(&WalletRecord{
		TempID: tempID, Label: "hd drill", M: 2, N: 2, Network: "simnet", HD: true,
		Role: RoleCosigner, Status: StatusInvited, InitiatorUID: hd.nodeByNick("carol").uid,
		Peers: []*Peer{{UID: hd.nodeByNick("carol").uid, Nick: "carol",
			Xpub: hd.record("alice", tempID).OwnHD.Xpub, State: PeerAccepted}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := AcceptInviteHD(hd.ctx, tempID, []byte("wallet-pass")); err != nil {
		t.Fatalf("bob accept: %v", err)
	}
	if relayVia(hd, "carol", "alice") != 1 {
		t.Fatal("bob's accept was not addressed to carol")
	}
	hd.pumpTo("alice")
	alice := hd.record("alice", tempID)
	if alice.Status != StatusFailed || !strings.Contains(alice.FailReason, "did not prove") {
		t.Fatalf("alice took a relayed accept: %s %q", alice.Status, alice.FailReason)
	}
	if alice.Address != "" {
		t.Fatalf("alice derived a wallet from a relayed key: %s", alice.Address)
	}
}

// A co-invitee who forwards its own copy of the invite to another invitee
// first cannot become that invitee's initiator: the copy is dropped unjournaled
// and the initiator's own invite still lands.
func TestHDForwardedInviteIsDropped(t *testing.T) {
	hd := newHDHarness(t, "alice", "bob", "carol")
	tempID := hd.createHD(t, 3, "alice", "bob", "carol")
	var toCarol hsFrame
	for _, f := range hd.queue {
		if f.to == hd.nodeByNick("carol").uid {
			toCarol = f
		}
	}
	hd.queue = append([]hsFrame{{from: hd.nodeByNick("carol"), to: hd.nodeByNick("bob").uid, body: toCarol.body}}, hd.queue...)
	hd.pump()
	rec, ok := hd.store("bob").Wallet(tempID)
	if !ok {
		t.Fatalf("alice's own invite did not land at bob")
	}
	if rec.InitiatorUID != hd.nodeByNick("alice").uid {
		t.Fatalf("bob's initiator is %s, want alice", rec.InitiatorUID)
	}
	fr, err := Parse(toCarol.body, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if hd.store("bob").SeenMid(fr.MID) {
		t.Fatalf("the forwarded copy was journaled at bob")
	}
}

// A frame from someone outside the round is dropped before it is journaled,
// so it cannot use up an id.
func TestHDFramesFromOutsideTheRoundAreNotJournaled(t *testing.T) {
	hd := newHDHarness(t, "alice", "bob", "dave")
	tempID := hd.createHD(t, 2, "alice", "bob")
	hd.queue = nil
	payload, err := EncodeMessage(&Message{Type: TypeDecline, TempID: tempID, Reason: "no"})
	if err != nil {
		t.Fatal(err)
	}
	mid, _ := NewID()
	body, _ := Encode(payload, mid, time.Now().Add(time.Hour))
	dave := hd.nodeByNick("dave")
	hd.current = hd.nodeByNick("alice")
	handleInbound(dave.uid, dave.nick, body, time.Now())
	if hd.store("alice").SeenMid(mid) {
		t.Fatalf("a frame from outside the round was journaled")
	}
	if rec := hd.record("alice", tempID); rec.Status != StatusInviting {
		t.Fatalf("an outsider's decline moved alice's round to %s", rec.Status)
	}
}

// Every invitee gets an invite of its own, so knowing one invite's id says
// nothing about another's.
func TestHDInvitesCarryDistinctIDs(t *testing.T) {
	hd := newHDHarness(t, "alice", "bob", "carol")
	tempID := hd.createHD(t, 3, "alice", "bob", "carol")
	mids := map[string]bool{}
	for _, f := range hd.queue {
		fr, err := Parse(f.body, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if fr.MID == tempID || mids[fr.MID] {
			t.Fatalf("invite id %s is the round id or shared", fr.MID)
		}
		mids[fr.MID] = true
	}
	if len(mids) != 2 {
		t.Fatalf("%d invites, want 2", len(mids))
	}
}

// A roster pairs every key with its holder. Each pairing a cosigner cannot
// stand behind fails its round before it signs anything.
func TestHDRosterIdentityChecks(t *testing.T) {
	cases := []struct {
		name   string
		adjust func(hd *hdHarness, peers []RosterPeer) []RosterPeer
		want   string
	}{
		{"honest", nil, ""},
		{"own key under another identity", func(hd *hdHarness, peers []RosterPeer) []RosterPeer {
			bob, carol := hd.nodeByNick("bob").uid, hd.nodeByNick("carol").uid
			for i := range peers {
				switch peers[i].UID {
				case bob:
					peers[i].UID = carol
				case carol:
					peers[i].UID = bob
				}
			}
			return peers
		}, "someone else as the holder"},
		{"a holder missing", func(hd *hdHarness, peers []RosterPeer) []RosterPeer {
			return peers[:1]
		}, "exactly one holder"},
		{"one identity twice", func(hd *hdHarness, peers []RosterPeer) []RosterPeer {
			peers[1].UID = peers[0].UID
			return peers
		}, "names one twice"},
		{"the initiator as a cosigner", func(hd *hdHarness, peers []RosterPeer) []RosterPeer {
			for i := range peers {
				if peers[i].UID == hd.nodeByNick("carol").uid {
					peers[i].UID = hd.nodeByNick("alice").uid
				}
			}
			return peers
		}, "names one twice"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			hd := newHDHarness(t, "alice", "bob", "carol")
			tempID := hd.createHD(t, 2, "alice", "bob", "carol")
			hd.acceptAll(t, tempID, "bob", "carol")
			xpubs := hd.record("alice", tempID).Xpubs
			var adjust func([]RosterPeer) []RosterPeer
			if c.adjust != nil {
				adjust = func(p []RosterPeer) []RosterPeer { return c.adjust(hd, p) }
			}
			hd.deliverRosterWith(t, tempID, "alice", "bob", 2, 3, xpubs, adjust)
			bob := hd.record("bob", tempID)
			if c.want == "" {
				if bob.Status != StatusConfirming {
					t.Fatalf("an honest roster left bob %s %q", bob.Status, bob.FailReason)
				}
				return
			}
			if bob.Status != StatusFailed || !strings.Contains(bob.FailReason, c.want) {
				t.Fatalf("bob is %s %q, want failed mentioning %q", bob.Status, bob.FailReason, c.want)
			}
		})
	}
}

// A compact signature flagged for an uncompressed key does not verify, as it
// does not in dcrwallet's verifymessage.
func TestVerifyAttestRefusesUncompressedFlag(t *testing.T) {
	hd := newHDHarness(t, "alice", "bob")
	tempID := hd.createHD(t, 2, "alice", "bob")
	rec := hd.record("alice", tempID)
	params := chaincfg.SimNetParams()
	msg := AttestPoPMessage("simnet", tempID, "", "", rec.OwnHD.Xpub)
	hd.as("alice")
	sigB64, err := signMessageSeam(hd.ctx, rec.OwnHD.Account, "", msg, []byte("wallet-pass"))
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyAttest(rec.OwnHD.Xpub, msg, sigB64, params); err != nil {
		t.Fatalf("original refused: %v", err)
	}
	sig, err := base64.StdEncoding.DecodeString(sigB64)
	if err != nil {
		t.Fatal(err)
	}
	sig[0] -= 4
	err = VerifyAttest(rec.OwnHD.Xpub, msg, base64.StdEncoding.EncodeToString(sig), params)
	if err == nil || !strings.Contains(err.Error(), "compressed") {
		t.Fatalf("flag-flipped signature: got %v", err)
	}
}

// The fingerprint is 16 words, 128 bits. The audit forged the old 32-bit one
// by grinding 2^17 rosters per side; the same number of rosters here must not
// produce a single repeat, while their old 4-byte prefixes do.
func TestKeySetFingerprintResistsGrinding(t *testing.T) {
	const rosters = 1 << 17
	words := map[string]bool{}
	short := map[string]bool{}
	shortRepeat := false
	for i := range rosters {
		digest := AttestRosterMessage("mainnet", "00aabbccddeeff00", 2, 3, "DcAddr", []RosterMember{
			{Xpub: "dpubInitiator", UID: "aa"}, {Xpub: "dpubVictim", UID: "bb"},
			{Xpub: fmt.Sprintf("dpubGround%08x", i), UID: "cc"},
		})
		fp := KeySetFingerprint(digest)
		if len(fp) != 16 {
			t.Fatalf("fingerprint has %d words, want 16", len(fp))
		}
		key := strings.Join(fp, " ")
		if words[key] {
			t.Fatalf("two rosters share the fingerprint %q", key)
		}
		words[key] = true
		sum := sha256.Sum256([]byte(digest))
		s := hex.EncodeToString(sum[:4])
		if short[s] {
			shortRepeat = true
		}
		short[s] = true
	}
	if !shortRepeat {
		t.Fatalf("no repeat among the old 4-byte fingerprints; the grind is too small to show anything")
	}
}

func TestUnknownTypeFramesRequireMembershipAndBoundProcessedMids(t *testing.T) {
	hd := newHDHarness(t, "alice", "bob", "dave")
	tempID := hd.createHD(t, 2, "alice", "bob")
	hd.queue = nil

	now := time.Now()
	exp := now.Add(time.Hour)
	rawPayload := []byte(fmt.Sprintf(`{"type":"future_v2_op","tempId":%q}`, tempID))

	// 1. Non-member dave must not be able to pre-burn MIDs via journalUnknownType.
	midOutsider, _ := NewID()
	bodyOutsider, err := Encode(rawPayload, midOutsider, exp)
	if err != nil {
		t.Fatal(err)
	}
	dave := hd.nodeByNick("dave")
	hd.current = hd.nodeByNick("alice")
	handleInbound(dave.uid, dave.nick, bodyOutsider, now)
	if hd.store("alice").SeenMid(midOutsider) {
		t.Fatalf("outsider unknown-type frame was journaled into ProcessedMids")
	}

	// 2. Round member bob's live unknown-type frame is journaled once.
	midMember, _ := NewID()
	bodyMember, err := Encode(rawPayload, midMember, exp)
	if err != nil {
		t.Fatal(err)
	}
	bob := hd.nodeByNick("bob")
	handleInbound(bob.uid, bob.nick, bodyMember, now)
	if !hd.store("alice").SeenMid(midMember) {
		t.Fatalf("member unknown-type frame was not journaled")
	}

	// 3. Imported unknown-type frames are not journaled.
	midImported, _ := NewID()
	bodyImported, err := Encode(rawPayload, midImported, exp)
	if err != nil {
		t.Fatal(err)
	}
	handleImportedFrame(bob.uid, bob.nick, bodyImported, now)
	if hd.store("alice").SeenMid(midImported) {
		t.Fatalf("imported unknown-type frame was journaled")
	}

	// 4. Fresh ProcessedMids entries cannot grow unboundedly beyond 8192.
	st := hd.store("alice")
	st.mu.Lock()
	for i := 0; i < 9000; i++ {
		st.markProcessedLocked(fmt.Sprintf("fresh-mid-%06d", i), now.Add(time.Duration(i)*time.Second))
	}
	count := len(st.data.ProcessedMids)
	_, oldestPresent := st.data.ProcessedMids["fresh-mid-000000"]
	_, newestPresent := st.data.ProcessedMids["fresh-mid-008999"]
	st.mu.Unlock()
	if count > 8192 {
		t.Fatalf("ProcessedMids grew to %d entries, want <= 8192", count)
	}
	if oldestPresent || !newestPresent {
		t.Fatalf("ProcessedMids eviction broken: oldestPresent=%v newestPresent=%v", oldestPresent, newestPresent)
	}
}
