// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package msig

import (
	"dcrpulse/internal/utils"

	"context"
	"fmt"
	"strings"
	"time"
)

// HD rounds exchange dedicated-account xpubs instead of single keys.
// Creating or accepting therefore needs the wallet passphrase once, to
// create the dedicated account; declining never does.

// errDiscoveryRunning refuses to create a shared wallet's account while the
// wallet still discovers its accounts: a new account then would keep the
// wallet on a coin type its seed would not restore to.
var errDiscoveryRunning = fmt.Errorf("this wallet is still discovering its accounts; try again once discovery has finished")

// sanitizeAccountName builds the dedicated account's name from the
// wallet label and round id: unique per round, self-describing, and
// clear of the reserved names.
func sanitizeAccountName(label, tempID string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(label) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == ' ' || r == '-' || r == '_':
			b.WriteRune('-')
		}
	}
	clean := strings.Trim(b.String(), "-")
	if len(clean) > 24 {
		clean = clean[:24]
	}
	if clean == "" {
		clean = "wallet"
	}
	suffix := tempID
	if len(suffix) > 6 {
		suffix = suffix[:6]
	}
	return "shared-" + clean + "-" + suffix
}

// newDedicatedAccount creates the round's account and fetches its xpub.
// The passphrase is the wallet passphrase; the account comes back
// per-account-encrypted with it.
func newDedicatedAccount(ctx context.Context, label, tempID string, passphrase []byte) (*OwnHDKey, error) {
	name := sanitizeAccountName(label, tempID)
	number, err := createAccountSeam(ctx, name, passphrase)
	if err != nil {
		return nil, fmt.Errorf("create the dedicated account: %w", err)
	}
	xpub, err := accountXpubSeam(ctx, number)
	if err != nil {
		return nil, fmt.Errorf("read the dedicated account's extended public key: %v", err)
	}
	return &OwnHDKey{Xpub: xpub, Account: number}, nil
}

// CreateSharedWalletHD starts an HD round: it creates the dedicated
// account, records the round and invites every participant with this
// wallet's xpub. The invitees plus this wallet form the n keys. With the
// manual transport the invitees are just labels: pseudo peer ids are
// minted locally (the wire never carries identities, so each side keeps
// its own table) and the invite frames wait in the outbox for the user
// to hand over.
func CreateSharedWalletHD(ctx context.Context, label string, m int, invitees []InviteePeer, transport string, passphrase []byte) (*WalletRecord, error) {
	defer utils.Zero(passphrase)
	network, err := networkSeam(ctx)
	if err != nil {
		return nil, err
	}
	if transport != "" && transport != TransportManual {
		return nil, fmt.Errorf("unknown coordination transport %q", transport)
	}
	manual := transport == TransportManual
	n := len(invitees) + 1
	if label == "" || len(label) > MaxLabelLen {
		return nil, fmt.Errorf("label must be 1 to %d characters", MaxLabelLen)
	}
	if !validParams(m, n) {
		return nil, fmt.Errorf("invalid scheme: %d-of-%d", m, n)
	}
	// On Bison Relay the invite and the roster name this wallet's identity,
	// so it is read and validated against invitees before any account is created.
	var ownUID string
	if !manual {
		if ownUID, err = ownUIDSeam(ctx); err != nil {
			return nil, fmt.Errorf("read this wallet's Bison Relay identity: %v", err)
		}
	}
	seen := make(map[string]bool, len(invitees))
	for i := range invitees {
		p := &invitees[i]
		if manual {
			if p.Nick == "" || len(p.Nick) > MaxLabelLen {
				return nil, fmt.Errorf("every cosigner needs a name of 1 to %d characters", MaxLabelLen)
			}
			key := strings.ToLower(p.Nick)
			if seen[key] {
				return nil, fmt.Errorf("duplicate cosigner name %q", p.Nick)
			}
			seen[key] = true
			if p.UID, err = NewID(); err != nil {
				return nil, err
			}
			continue
		}
		if p.UID == "" || seen[p.UID] {
			return nil, fmt.Errorf("duplicate or empty invitee")
		}
		if (len(p.UID) != 32 && len(p.UID) != 64) || !isLowerHex(p.UID) {
			return nil, fmt.Errorf("invalid invitee Bison Relay identity")
		}
		if ownUID != "" && p.UID == ownUID {
			return nil, fmt.Errorf("cannot invite this wallet's own Bison Relay identity")
		}
		if len(p.Nick) > MaxLabelLen {
			p.Nick = strings.ToValidUTF8(p.Nick[:MaxLabelLen], "")
		}
		seen[p.UID] = true
	}
	store, err := manager(network).StoreFor(activeWalletSeam())
	if err != nil {
		return nil, err
	}
	tempID, err := NewID()
	if err != nil {
		return nil, err
	}
	if walletDiscoveringSeam() {
		return nil, errDiscoveryRunning
	}
	own, err := newDedicatedAccount(ctx, label, tempID, passphrase)
	if err != nil {
		return nil, err
	}
	peers := make([]*Peer, 0, len(invitees))
	for _, p := range invitees {
		peers = append(peers, &Peer{UID: p.UID, Nick: p.Nick, State: PeerInvited})
	}
	// Who this round is being offered to, so an invitee sees the membership
	// before it decides rather than only after the roster settles. On the
	// manual transport the ids are local pseudo-ids that mean nothing in the
	// recipient's namespace, so only the names travel.
	proposed := make([]RosterPeer, 0, len(invitees))
	for _, p := range invitees {
		t := RosterPeer{Nick: p.Nick}
		if !manual {
			t.UID = p.UID
		}
		proposed = append(proposed, t)
	}
	rec := &WalletRecord{
		TempID: tempID, Label: label, M: m, N: n, Network: network,
		HD: true, OwnHD: own, Transport: transport, OwnUID: ownUID,
		Role: RoleInitiator, Status: StatusInviting, Peers: peers,
		ProposedPeers: proposed,
	}
	// The invite proves this wallet holds the key it offers and names the
	// identity sending it, so a forwarded copy is refused.
	inviteSig, err := signOwnAttest(ctx, rec, own, AttestInviteMessage(network, tempID, ownUID, own.Xpub), passphrase)
	if err != nil {
		return nil, err
	}
	if err := store.PutWallet(rec); err != nil {
		return nil, err
	}
	msg := &Message{
		Type: TypeInvite, Ver: ProtoHD, TempID: tempID, Label: label,
		M: m, N: n, Network: network, Xpub: own.Xpub, Peers: proposed, Attest: inviteSig,
	}
	for _, p := range invitees {
		if err := sendFrame(store, p.UID, msg, ""); err != nil {
			msigLog.Warnf("invite to %s: %v", p.Nick, err)
		}
	}
	msigLog.Infof("HD round %q (%d-of-%d) started, %d invitations sent", label, m, n, len(invitees))
	rec, _ = store.Wallet(tempID)
	return rec, nil
}

// AcceptInviteHD contributes this wallet's xpub to an HD round. The
// dedicated account is created here, so declining stays free.
func AcceptInviteHD(ctx context.Context, id string, passphrase []byte) error {
	defer utils.Zero(passphrase)
	network, err := networkSeam(ctx)
	if err != nil {
		return err
	}
	store, rec := manager(network).Route(id, func(r *WalletRecord) bool {
		return r.Role == RoleCosigner
	})
	if rec == nil {
		return fmt.Errorf("unknown invite %s", id)
	}
	if !rec.HD {
		return fmt.Errorf("this invite predates HD wallets; accept it from the build that received it")
	}
	if store.WalletName() != activeWalletSeam() {
		return fmt.Errorf("this invite belongs to wallet %q; switch to it first", store.WalletName())
	}
	if rec.Status != StatusInvited {
		return fmt.Errorf("this invite can no longer be accepted")
	}
	if walletDiscoveringSeam() {
		return errDiscoveryRunning
	}
	var ownUID string
	if !rec.ManualTransport() {
		if ownUID, err = ownUIDSeam(ctx); err != nil {
			return fmt.Errorf("read this wallet's Bison Relay identity: %v", err)
		}
	}
	own, err := newDedicatedAccount(ctx, rec.Label, rec.TempID, passphrase)
	if err != nil {
		return err
	}
	// Prove the key is held before it can reach anyone's roster, so a round
	// can never settle on a key nobody has, and name both ends so the proof
	// counts only for the initiator it was meant for.
	popMsg := AttestPoPMessage(rec.Network, rec.TempID, wireUID(rec, rec.InitiatorUID), ownUID, own.Xpub)
	pop, err := signOwnAttest(ctx, rec, own, popMsg, passphrase)
	if err != nil {
		return err
	}
	err = store.UpdateWallet(rec.TempID, func(r *WalletRecord) error {
		if r.Status != StatusInvited {
			return fmt.Errorf("invite state changed underneath the accept")
		}
		r.OwnHD = own
		r.OwnUID = ownUID
		r.HD = true
		r.Status = StatusAccepted
		return nil
	})
	if err != nil {
		return err
	}
	return sendFrame(store, rec.InitiatorUID, &Message{
		Type: TypeAccept, Ver: ProtoHD, TempID: rec.TempID, Xpub: own.Xpub, Attest: pop,
	}, "")
}

// signOwnAttest signs one attestation with the round's dedicated account key.
// The signing address is child (0,0) of that account's xpub, the one key every
// other participant can derive from the roster alone.
func signOwnAttest(ctx context.Context, rec *WalletRecord, own *OwnHDKey, message string, passphrase []byte) (string, error) {
	if own == nil {
		return "", fmt.Errorf("this wallet has no key in the round yet")
	}
	params, err := paramsForNetwork(rec.Network)
	if err != nil {
		return "", err
	}
	addr, err := AttestAddress(own.Xpub, params)
	if err != nil {
		return "", err
	}
	// The wallet signs only for an address it has already derived. Look up the
	// live account name by number so a renamed account still resolves; fall
	// back to the initial label-derived name if the RPC seam is unavailable.
	name, err := accountNameByNumber(ctx, own.Account)
	if err != nil || name == "" {
		name = sanitizeAccountName(rec.Label, rec.TempID)
	}
	if err := syncBranchSeam(ctx, name, attestBranch, attestIndex); err != nil {
		return "", fmt.Errorf("prepare the signing address: %v", err)
	}
	// signMessageSeam wipes what it is given, and callers still need theirs.
	sig, err := signMessageSeam(ctx, own.Account, addr, message, append([]byte(nil), passphrase...))
	if err != nil {
		return "", fmt.Errorf("sign the attestation: %w", err)
	}
	return sig, nil
}

// inboundAcceptHD records a cosigner's xpub and activates once the
// roster is complete. Duplicate xpubs fail the round: two participants
// on the same extended key would collapse the scheme's threshold.
func inboundAcceptHD(ctx context.Context, store *Store, rec *WalletRecord, msg *Message, fromUID string, now time.Time) {
	if rec.Role != RoleInitiator || rec.Terminal() || rec.Status != StatusInviting {
		return
	}
	peer := rec.peerByUID(fromUID)
	if peer == nil {
		msigLog.Warnf("accept for %s from a non-invited uid", rec.TempID)
		return
	}
	if msg.Ver != ProtoHD || msg.Xpub == "" {
		msigLog.Warnf("%s answered an HD round with a v1 accept; peer must upgrade", peer.Nick)
		return
	}
	// The accept must prove the offered key is held. A build that cannot
	// produce one predates cosigner attestation, and there is deliberately no
	// unattested path to fall back to: the initiator picks the ceremony, so a
	// tolerated legacy path would just become the way to avoid attestation.
	params, err := paramsForNetwork(rec.Network)
	if err != nil {
		msigLog.Error(err)
		return
	}
	if msg.Attest == "" {
		failRound(store, rec.TempID, fmt.Sprintf("%s answered without proof that they hold their key; ask them to upgrade dcrpulse", peer.Nick))
		return
	}
	// The proof names this initiator and the identity that delivered it, so an
	// accept relayed by someone else, or meant for another initiator, fails.
	pop := AttestPoPMessage(rec.Network, rec.TempID, wireUID(rec, rec.OwnUID), wireUID(rec, fromUID), msg.Xpub)
	if err := VerifyAttest(msg.Xpub, pop, msg.Attest, params); err != nil {
		failRound(store, rec.TempID, fmt.Sprintf("%s did not prove they hold the key they offered: %v", peer.Nick, err))
		return
	}
	// A cosigner that already delivered a key never changes it. On the
	// manual transport this is the misattribution backstop: crediting a
	// second acceptance to the wrong person must not overwrite the key
	// they really delivered.
	if peer.Xpub != "" && peer.Xpub != msg.Xpub {
		msigLog.Warnf("%s already delivered a different key for %s; frame ignored", peer.Nick, rec.TempID)
		return
	}
	dup := rec.OwnHD != nil && msg.Xpub == rec.OwnHD.Xpub
	for _, p := range rec.Peers {
		if p.UID != fromUID && p.Xpub == msg.Xpub {
			dup = true
		}
	}
	if dup {
		failRound(store, rec.TempID, "duplicate extended key offered by "+peer.Nick)
		return
	}
	err = store.UpdateWallet(rec.TempID, func(r *WalletRecord) error {
		p := r.peerByUID(fromUID)
		if p == nil || r.Status != StatusInviting {
			return fmt.Errorf("round %s no longer accepting", r.TempID)
		}
		p.Xpub = msg.Xpub
		p.State = PeerAccepted
		p.LastSeenTs = now.Unix()
		return nil
	})
	if err != nil {
		msigLog.Error(err)
		return
	}
	maybeReviewInitiatorHD(ctx, store, rec.TempID)
}

// maybeReviewInitiatorHD derives the roster once every xpub is in and stops.
// It does not import or announce anything: the initiator signs off on the key
// set first, which needs the passphrase and therefore a human. Wallet-gated;
// the sweep resumes it after a switch.
func maybeReviewInitiatorHD(ctx context.Context, store *Store, tempID string) {
	rec, ok := store.Wallet(tempID)
	if !ok || !rec.HD || rec.Status != StatusInviting {
		return
	}
	for _, p := range rec.Peers {
		if p.State != PeerAccepted || p.Xpub == "" {
			return
		}
	}
	if store.WalletName() != activeWalletSeam() {
		msigLog.Infof("round %q complete; switch to wallet %q to activate it", rec.Label, store.WalletName())
		return
	}
	params, err := paramsForNetwork(rec.Network)
	if err != nil {
		msigLog.Error(err)
		return
	}
	xpubs := make([]string, 0, rec.N)
	xpubs = append(xpubs, rec.OwnHD.Xpub)
	for _, p := range rec.Peers {
		xpubs = append(xpubs, p.Xpub)
	}
	xpubs = SortXpubs(xpubs)
	walletID, err := WalletIDForRoster(rec.M, xpubs, params)
	if err != nil {
		msigLog.Errorf("derive wallet id: %v", err)
		return
	}
	if err := store.UpdateWallet(tempID, func(r *WalletRecord) error {
		if r.Status != StatusInviting {
			return fmt.Errorf("round %s left the inviting state", r.TempID)
		}
		r.Xpubs = xpubs
		r.Address = walletID
		members, err := rosterMembers(r)
		if err != nil {
			return err
		}
		r.RosterDigest = AttestRosterMessage(r.Network, r.TempID, r.M, r.N, walletID, members)
		r.Status = StatusReviewing
		return nil
	}); err != nil {
		msigLog.Error(err)
		return
	}
	msigLog.Infof("HD round %q has every key; review the cosigners and activate it", rec.Label)
	walletAlert(rec, alertActionNeeded, StatusReviewing,
		fmt.Sprintf("Everyone joined %s. Check the cosigners' keys and sign the key set to continue.", quoted(rec)))
}

// ActivateRound is the initiator's checkpoint. Every key is in and the address
// is derived, but nothing is imported or announced until the initiator signs
// the key set, which is also the moment it has to look at who is in it.
func ActivateRound(ctx context.Context, id string, passphrase []byte) error {
	defer utils.Zero(passphrase)
	network, err := networkSeam(ctx)
	if err != nil {
		return err
	}
	store, rec := manager(network).Route(id, func(r *WalletRecord) bool {
		return r.Role == RoleInitiator
	})
	if rec == nil {
		return fmt.Errorf("unknown shared wallet %s", id)
	}
	if store.WalletName() != activeWalletSeam() {
		return fmt.Errorf("this wallet belongs to %q; switch to it first", store.WalletName())
	}
	if rec.Status != StatusReviewing {
		return fmt.Errorf("this wallet is not waiting to be activated")
	}
	sig, err := signOwnAttest(ctx, rec, rec.OwnHD, rec.RosterDigest, passphrase)
	if err != nil {
		return err
	}
	if _, err := ensureWindowImported(ctx, store, rec.TempID); err != nil {
		return fmt.Errorf("import the ladder: %v", err)
	}
	tip, err := tipHeightSeam(ctx)
	if err != nil {
		return fmt.Errorf("read the chain tip: %v", err)
	}
	err = store.UpdateWallet(rec.TempID, func(r *WalletRecord) error {
		if r.Status != StatusReviewing {
			return fmt.Errorf("this wallet is not waiting to be activated")
		}
		r.OwnAttest = sig
		r.CreatedHeight = tip
		r.Status = StatusActivating
		for _, p := range r.Peers {
			p.State = PeerRosterSent
		}
		return nil
	})
	if err != nil {
		return err
	}
	rec, _ = store.Wallet(rec.TempID)
	msg := rosterMessage(rec)
	for _, p := range rec.Peers {
		if err := sendFrame(store, p.UID, msg, ""); err != nil {
			msigLog.Warnf("roster to %s: %v", p.Nick, err)
		}
	}
	msigLog.Infof("HD shared wallet %q activating at %s", rec.Label, rec.Address)
	return nil
}

// rosterMessage builds the roster frame from a settled record. The peer
// tuples name the invitees so every cosigner learns the full membership,
// not just the initiator it heard the invite from. The initiator's own
// attestation rides along so a cosigner can check the sender committed to the
// same key set before it commits to anything itself.
func rosterMessage(rec *WalletRecord) *Message {
	msg := &Message{
		Type: TypeRoster, Ver: ProtoHD, TempID: rec.TempID, Label: rec.Label,
		M: rec.M, N: rec.N, Network: rec.Network, Xpubs: rec.Xpubs, Address: rec.Address,
		Attest: rec.OwnAttest,
	}
	for _, p := range rec.Peers {
		msg.Peers = append(msg.Peers, RosterPeer{UID: p.UID, Nick: p.Nick, Xpub: p.Xpub})
	}
	return msg
}

// inboundRosterHD verifies the roster against everything this node
// already knows, then imports the ladder. Nothing in the frame is
// trusted: the roster must contain our xpub and the initiator's, and the
// wallet id must re-derive byte-identically from the xpub set. Reports true
// when a verified first roster was held back due to a transient chain-tip read
// failure so its frame mid can remain retryable.
func inboundRosterHD(ctx context.Context, store *Store, rec *WalletRecord, msg *Message, fromUID string) bool {
	if fromUID != rec.InitiatorUID {
		return false
	}
	fail := func(reason string) {
		failRound(store, rec.TempID, reason)
		msigLog.Warnf("roster for %q rejected: %s", rec.Label, reason)
	}
	switch rec.Status {
	case StatusAccepted:
		// The first roster of the round. Verified and stored below.
	case StatusConfirming, StatusAttested, StatusPendingImport, StatusActive:
		// The roster is write-once. A record that already holds one takes a
		// byte-identical roster again and nothing else: the repeat fills in
		// peer identities a pre-tuple build never delivered, and re-answers a
		// ready the initiator never heard, so an initiator stuck activating
		// recovers by re-announcing. Membership never changes.
		if !rosterMatchesRecord(rec, msg) {
			// A different key set from the one this node verified and may
			// already have signed, which is the split view the attestations
			// exist to close. Once this node has attested, started importing,
			// or gone active, other members may already hold a live wallet, so
			// no inbound frame may fail or destroy the record.
			if rec.Status == StatusAttested || rec.Status == StatusPendingImport || rec.Status == StatusActive {
				msigLog.Warnf("roster for %q ignored: it contradicts the settled key set", rec.Label)
				return false
			}
			fail("the initiator sent a second, different key set for this round")
			return false
		}
		if err := store.UpdateWallet(rec.TempID, func(r *WalletRecord) error {
			if r.Role != RoleCosigner || r.InitiatorUID != fromUID || r.Terminal() || !rosterMatchesRecord(r, msg) {
				return fmt.Errorf("stale repeated roster")
			}
			return mergeRosterPeers(r, msg)
		}); err != nil {
			msigLog.Error(err)
		}
		// The stored signature rides the repeat: a ready without one reads as
		// a cosigner that never confirmed, and would fail the very round this
		// re-announce exists to recover. A cosigner still confirming has not
		// signed yet, so it stays quiet until its holder does.
		if rec.OwnAttest != "" {
			if err := sendFrame(store, rec.InitiatorUID, &Message{
				Type: TypeReady, TempID: rec.TempID, WalletID: rec.Address, Attest: rec.OwnAttest,
			}, ""); err != nil {
				msigLog.Warnf("ready: %v", err)
			}
		}
		return false
	default:
		// No roster belongs in this state, and a terminal round stays terminal.
		return false
	}
	if msg.Ver != ProtoHD || len(msg.Xpubs) == 0 {
		fail("the initiator sent a non-HD roster for an HD round")
		return false
	}
	if msg.M != rec.M || msg.N != rec.N || msg.Network != rec.Network || msg.Label != rec.Label {
		fail("roster contradicts the invite")
		return false
	}
	params, err := paramsForNetwork(rec.Network)
	if err != nil {
		fail(err.Error())
		return false
	}
	for _, x := range msg.Xpubs {
		if _, err := ParseXpub(x, params); err != nil {
			fail("roster key does not belong to this network")
			return false
		}
	}
	ownIn, initiatorIn := false, false
	for _, x := range msg.Xpubs {
		if rec.OwnHD != nil && x == rec.OwnHD.Xpub {
			ownIn = true
		}
		if len(rec.Peers) > 0 && x == rec.Peers[0].Xpub {
			initiatorIn = true
		}
	}
	if !ownIn || !initiatorIn {
		fail("roster omits an expected key")
		return false
	}
	derived, err := WalletIDForRoster(msg.M, msg.Xpubs, params)
	if err != nil {
		fail(err.Error())
		return false
	}
	if derived != msg.Address {
		fail("roster address does not derive from its keys")
		return false
	}
	members, err := rosterMembersFromFrame(rec, msg)
	if err != nil {
		fail(err.Error())
		return false
	}
	// The initiator must have committed to this exact key set before this
	// node commits to anything. A roster whose sender will not sign it is one
	// the sender is not standing behind.
	digest := AttestRosterMessage(rec.Network, rec.TempID, msg.M, msg.N, msg.Address, members)
	if msg.Attest == "" {
		fail("the initiator did not sign this roster; ask them to upgrade dcrpulse")
		return false
	}
	if err := VerifyAttest(rec.Peers[0].Xpub, digest, msg.Attest, params); err != nil {
		fail(fmt.Sprintf("the initiator's signature over this roster is not valid: %v", err))
		return false
	}
	// The wallet's history starts here at the latest: no address can be
	// handed out before this member confirms, which comes after this.
	tip, err := tipHeightSeam(ctx)
	if err != nil {
		msigLog.Warnf("roster for %q held back: read the chain tip: %v", rec.Label, err)
		return true
	}
	if err := store.UpdateWallet(rec.TempID, func(r *WalletRecord) error {
		if r.Status != StatusAccepted || r.Role != RoleCosigner || r.InitiatorUID != fromUID {
			return fmt.Errorf("round no longer accepts a first roster")
		}
		r.CreatedHeight = tip
		// Attestations belong to a key set, so writing one clears them. The
		// switch above means this only ever runs on a record that has none;
		// keeping it here puts the invariant where the write is rather than
		// leaving it to be read out of the state machine.
		r.Attests = nil
		for _, p := range r.Peers {
			p.AttestSig = ""
		}
		r.Xpubs = append([]string(nil), msg.Xpubs...)
		r.Address = msg.Address
		r.RosterDigest = digest
		r.Status = StatusConfirming
		if p := r.peerByUID(fromUID); p != nil {
			p.AttestSig = msg.Attest
		}
		if err := mergeRosterPeers(r, msg); err != nil {
			return err
		}
		// What is stored must pair the same holders with the same keys as the
		// digest just checked, or later attestations would be checked against
		// something else.
		stored, err := rosterMembers(r)
		if err != nil {
			return err
		}
		if AttestRosterMessage(r.Network, r.TempID, r.M, r.N, r.Address, stored) != digest {
			return fmt.Errorf("the stored cosigners do not match the verified roster")
		}
		return nil
	}); err != nil {
		msigLog.Error(err)
		return false
	}
	msigLog.Infof("roster for %q verified; confirm the cosigners to finish joining", rec.Label)
	walletAlert(rec, alertActionNeeded, StatusConfirming,
		fmt.Sprintf("%s is ready for your check. Compare the 16-word fingerprint with your cosigners, then confirm.", quoted(rec)))
	return false
}

// rosterMembersFromFrame pairs the keys of a first roster with their holders
// before anything is stored: the initiator's key with the identity it sent
// from, this node's key with its own identity, every other key with the one
// identity the roster names for it. On Bison Relay a key without exactly one
// named holder, an identity named twice, or this node's key under any
// identity but its own fails the roster.
func rosterMembersFromFrame(rec *WalletRecord, msg *Message) ([]RosterMember, error) {
	manual := rec.ManualTransport()
	initiatorXpub := rec.Peers[0].Xpub
	uidOf := map[string]string{initiatorXpub: rec.InitiatorUID}
	if !manual {
		if rec.OwnHD == nil || rec.OwnUID == "" {
			return nil, fmt.Errorf("this wallet's identity in the round is unknown")
		}
		inRoster := make(map[string]bool, len(msg.Xpubs))
		for _, x := range msg.Xpubs {
			inRoster[x] = true
		}
		if len(msg.Peers) != len(msg.Xpubs)-1 {
			return nil, fmt.Errorf("the roster does not name exactly one holder for each cosigner key")
		}
		usedUID := map[string]bool{rec.InitiatorUID: true}
		for _, t := range msg.Peers {
			if !inRoster[t.Xpub] || t.Xpub == initiatorXpub {
				return nil, fmt.Errorf("the roster names a holder for a key it does not list as a cosigner key")
			}
			if _, dup := uidOf[t.Xpub]; dup {
				return nil, fmt.Errorf("the roster names two holders for one key")
			}
			if t.UID == "" || usedUID[t.UID] {
				return nil, fmt.Errorf("the roster leaves a holder unnamed or names one twice")
			}
			usedUID[t.UID] = true
			uidOf[t.Xpub] = t.UID
		}
		if uidOf[rec.OwnHD.Xpub] != rec.OwnUID {
			return nil, fmt.Errorf("the roster names someone else as the holder of this wallet's key")
		}
	}
	members := make([]RosterMember, 0, len(msg.Xpubs))
	for _, x := range msg.Xpubs {
		uid, ok := uidOf[x]
		if manual {
			uid, ok = "", true
		}
		if !ok {
			return nil, fmt.Errorf("the roster names no holder for one of its keys")
		}
		members = append(members, RosterMember{Xpub: x, UID: uid})
	}
	return members, nil
}

// ConfirmRoster is the cosigner's checkpoint. The roster verified, but a
// verified roster only proves the keys derive the address they claim - not who
// holds them. Signing it is the user saying they checked that, so it needs the
// passphrase and therefore a human. See attest.go for what this does and does
// not prove.
func ConfirmRoster(ctx context.Context, id string, passphrase []byte) error {
	defer utils.Zero(passphrase)
	network, err := networkSeam(ctx)
	if err != nil {
		return err
	}
	store, rec := manager(network).Route(id, func(r *WalletRecord) bool {
		return r.Role == RoleCosigner
	})
	if rec == nil {
		return fmt.Errorf("unknown shared wallet %s", id)
	}
	if store.WalletName() != activeWalletSeam() {
		return fmt.Errorf("this wallet belongs to %q; switch to it first", store.WalletName())
	}
	if rec.Status != StatusConfirming {
		return fmt.Errorf("this wallet is not waiting to be confirmed")
	}
	sig, err := signOwnAttest(ctx, rec, rec.OwnHD, rec.RosterDigest, passphrase)
	if err != nil {
		return err
	}
	if err := store.UpdateWallet(rec.TempID, func(r *WalletRecord) error {
		if r.Status != StatusConfirming {
			return fmt.Errorf("this wallet is not waiting to be confirmed")
		}
		// The signature covers the digest read above, so it may only be stored
		// against that same digest.
		if r.RosterDigest != rec.RosterDigest {
			return fmt.Errorf("the key set changed while it was being confirmed")
		}
		r.OwnAttest = sig
		r.Status = StatusAttested
		return nil
	}); err != nil {
		return err
	}
	if err := sendFrame(store, rec.InitiatorUID, &Message{
		Type: TypeReady, TempID: rec.TempID, WalletID: rec.Address, Attest: sig,
	}, ""); err != nil {
		return err
	}
	msigLog.Infof("confirmed the cosigners for %q; waiting for the others", rec.Label)
	// An attestation set that arrived early is acted on now, never before.
	maybeCompleteAttested(ctx, store, rec.TempID)
	return nil
}

// maybeCompleteAttested imports the ladder once this node has both confirmed
// the roster itself and verified every other cosigner's signature over it.
// Until both hold, the record stays short of active and no receive address is
// handed out.
func maybeCompleteAttested(ctx context.Context, store *Store, tempID string) {
	rec, ok := store.Wallet(tempID)
	if !ok || !rec.HD || rec.Status != StatusAttested || len(rec.Attests) == 0 {
		return
	}
	// The set was verified when it arrived, against the record as it stood
	// then. Check it again against the record as it stands now: these are the
	// signatures that decide whether an address is handed out, and a set that
	// covers a different key set than the one about to be imported must not
	// be one of them.
	params, err := paramsForNetwork(rec.Network)
	if err == nil {
		err = VerifyRosterAttests(rec, rec.Attests, params)
	}
	if err != nil {
		failRound(store, tempID, fmt.Sprintf("the cosigner signatures do not cover this wallet's keys: %v", err))
		msigLog.Warnf("attestations for %q rejected: %v", rec.Label, err)
		return
	}
	if err := store.UpdateWallet(tempID, func(r *WalletRecord) error {
		if r.Status != StatusAttested {
			return fmt.Errorf("wallet %s left the attested state", r.TempID)
		}
		r.Status = StatusPendingImport
		return nil
	}); err != nil {
		msigLog.Error(err)
		return
	}
	completeCosignerImportHD(ctx, store, tempID)
}

// inboundAttestSet accepts the collected attestations from any member. Every
// signature is checked against this node's OWN roster digest, so a set gathered
// over a different key set cannot satisfy it, and every key must be covered, so
// a slot nobody signed for cannot slip through.
func inboundAttestSet(ctx context.Context, store *Store, rec *WalletRecord, msg *Message, fromUID string) {
	if rec.Role != RoleCosigner || rec.peerByUID(fromUID) == nil || rec.Terminal() {
		return
	}
	if rec.Status != StatusConfirming && rec.Status != StatusAttested {
		return
	}
	if msg.WalletID != rec.Address {
		msigLog.Warnf("attestation set for %q names the wrong address", rec.Label)
		return
	}
	params, err := paramsForNetwork(rec.Network)
	if err != nil {
		msigLog.Error(err)
		return
	}
	if err := VerifyRosterAttests(rec, msg.Attests, params); err != nil {
		// Any member may relay TypeAttestSet because the set is self-verifying,
		// so a malformed or forged set from one peer must never fail a round
		// that honest peers can still complete.
		msigLog.Warnf("attestation set for %q ignored: %v", rec.Label, err)
		return
	}
	if err := store.UpdateWallet(rec.TempID, func(r *WalletRecord) error {
		if r.Role != RoleCosigner || (r.Status != StatusConfirming && r.Status != StatusAttested) || r.RosterDigest != rec.RosterDigest {
			return fmt.Errorf("stale attestation set")
		}
		r.Attests = append([]RosterAttest(nil), msg.Attests...)
		for _, p := range r.Peers {
			if a, ok := attestFor(msg.Attests, p.Xpub); ok {
				p.AttestSig = a.Sig
			}
		}
		return nil
	}); err != nil {
		msigLog.Error(err)
		return
	}
	// Arriving before this node has confirmed is fine and expected; the set is
	// stored and ConfirmRoster picks it up. The human gate is never skipped.
	maybeCompleteAttested(ctx, store, rec.TempID)
}

// rosterMatchesRecord reports whether a roster frame restates exactly
// the membership this record settled on.
func rosterMatchesRecord(rec *WalletRecord, msg *Message) bool {
	if msg.M != rec.M || msg.N != rec.N || msg.Label != rec.Label ||
		msg.Network != rec.Network || msg.Address != rec.Address ||
		len(msg.Xpubs) != len(rec.Xpubs) {
		return false
	}
	for i, x := range msg.Xpubs {
		if rec.Xpubs[i] != x {
			return false
		}
	}
	return true
}

// mergeRosterPeers folds the roster's identity tuples into the peer
// list. Routing hints only: tuples for unknown roster xpubs are added,
// everything already known stays untouched. Manual records mint local
// ids because wire uids belong to the sender's namespace; relay records
// need an unused identity or the tuple is skipped.
func mergeRosterPeers(r *WalletRecord, msg *Message) error {
	if len(msg.Peers) == 0 {
		return nil
	}
	inRoster := make(map[string]bool, len(msg.Xpubs))
	for _, x := range msg.Xpubs {
		inRoster[x] = true
	}
	known := make(map[string]bool, 2*len(r.Peers))
	for _, p := range r.Peers {
		if p.Xpub != "" {
			known[p.Xpub] = true
		}
		if p.UID != "" {
			known[p.UID] = true
		}
	}
	for _, t := range msg.Peers {
		if !inRoster[t.Xpub] || known[t.Xpub] || (r.OwnHD != nil && t.Xpub == r.OwnHD.Xpub) {
			continue
		}
		uid := t.UID
		if r.ManualTransport() {
			var err error
			if uid, err = NewID(); err != nil {
				return err
			}
		} else if uid == "" || known[uid] {
			continue
		}
		known[t.Xpub], known[uid] = true, true
		r.Peers = append(r.Peers, &Peer{UID: uid, Nick: t.Nick, Xpub: t.Xpub, State: PeerAccepted})
	}
	return nil
}

// completeCosignerImportHD imports the ladder windows and reports ready.
// Wallet-gated; the sweep resumes it after a switch.
func completeCosignerImportHD(ctx context.Context, store *Store, tempID string) {
	rec, ok := store.Wallet(tempID)
	if !ok || !rec.HD || rec.Status != StatusPendingImport {
		return
	}
	if store.WalletName() != activeWalletSeam() {
		msigLog.Infof("shared wallet %q waits for wallet %q to import its ladder", rec.Label, store.WalletName())
		return
	}
	if _, err := ensureWindowImported(ctx, store, tempID); err != nil {
		msigLog.Warnf("ladder import deferred: %v", err)
		return
	}
	tip, err := tipHeightSeam(ctx)
	if err != nil {
		msigLog.Warnf("tip height: %v", err)
		return
	}
	err = store.UpdateWallet(tempID, func(r *WalletRecord) error {
		// The height taken when the roster verified stays: funds may have
		// arrived since, and the scan below has to start before them.
		if r.CreatedHeight == 0 {
			r.CreatedHeight = tip
		}
		r.Status = StatusActive
		return nil
	})
	if err != nil {
		msigLog.Error(err)
		return
	}
	rec, _ = store.Wallet(tempID)
	// The ladder was imported only now, after the initiator may already have
	// handed out addresses and been paid; scan from the roster's height.
	requestRescan(store, tempID, rec.CreatedHeight-1)
	// No ready is sent here: ConfirmRoster already sent it, carrying the
	// signature that made this import possible in the first place. A lost
	// ready is recovered by the roster re-announce, which answers with the
	// stored signature rather than a bare frame.
	msigLog.Infof("HD shared wallet %q active at %s", rec.Label, rec.Address)
	walletAlert(rec, alertWalletActive, StatusActive, readyDetail(rec))
	// The set completes every member, and every member checks it against
	// its own roster, so passing it on lets a member the initiator never
	// sent it to finish too.
	shareAttestSet(store, rec)
}

// shareAttestSet sends this node's verified attestation set to every other
// member but the initiator, which sends its own.
func shareAttestSet(store *Store, rec *WalletRecord) {
	if len(rec.Attests) == 0 {
		return
	}
	msg := &Message{
		Type: TypeAttestSet, TempID: rec.TempID, WalletID: rec.Address,
		Attests: rec.Attests,
	}
	for _, p := range rec.Peers {
		if p.UID == rec.InitiatorUID {
			continue
		}
		if err := sendFrame(store, p.UID, msg, ""); err != nil {
			msigLog.Warnf("attestation set to %s: %v", p.Nick, err)
		}
	}
}
