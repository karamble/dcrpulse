// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package msig

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"decred.org/dcrwallet/v5/pgpwordlist"
	"github.com/decred/dcrd/chaincfg/chainhash"
	"github.com/decred/dcrd/chaincfg/v3"
	"github.com/decred/dcrd/dcrec/secp256k1/v4/ecdsa"
	"github.com/decred/dcrd/dcrutil/v4"
	"github.com/decred/dcrd/txscript/v4/stdaddr"
	"github.com/decred/dcrd/wire"
)

// Cosigner attestation. The roster a cosigner receives is assembled by the
// initiator, so on its own it proves only that the key set derives the address
// it claims. An attestation adds the missing half: every key in the roster is
// proven to be held by someone who signed off on this exact key set.
//
// On the Bison Relay transport every signature also names who is involved:
// the invite names the initiator, the proof of possession names both ends,
// and the roster pairs each key with the identity said to hold it. Each
// member checks the pair naming itself before it signs, so in a roster every
// member signed, each key's pair was confirmed by that key's holder, and a
// frame relayed or forwarded by someone else fails. The manual transport has
// no shared identities; there the human channel is the identity.
//
// What that does and does not buy, stated plainly because the UI must not
// overstate it. It closes a roster seeded with a key nobody holds (which would
// brick the funds at threshold time), a roster that lifts a third party's
// published xpub without their involvement, split views (a key can attest to
// at most one roster, so a divergent story cannot complete on both sides), and
// tampering or relaying by anyone who holds no key in the roster.
//
// It does NOT prove the holders are distinct people, and it does NOT close a
// roster whose other slots are keys the initiator controls outright: it signs
// for those happily, under whatever identities it names. Only comparing the
// key-set fingerprint with each cosigner, over a channel the initiator does
// not carry, closes that one. Say so in the UI.
//
// The signing key is child (0,0) of the participant's own account xpub: the one
// key every other participant can derive from the roster alone. Signatures are
// dcrwallet signmessage compact signatures, so they verify with nothing but this
// package and are checkable out of band with dcrctl verifymessage.
const (
	attestRosterPrefix = "dcrpulse-msig-attest-v2"
	attestPoPPrefix    = "dcrpulse-msig-attest-pop-v2"
	attestInvitePrefix = "dcrpulse-msig-attest-invite-v2"

	// attestBranch and attestIndex pin the ladder rung that signs. They are
	// part of the wire contract: change them and old attestations stop
	// verifying.
	attestBranch = uint32(0)
	attestIndex  = uint32(0)

	// signedMessageMagic is dcrd's message-signing domain separator, which is
	// what keeps a signature over one of these strings from ever being a valid
	// signature over a transaction sighash.
	signedMessageMagic = "Decred Signed Message:\n"
)

// RosterMember is one key of a settled roster and the Bison Relay identity
// said to hold it. UID is empty on the manual transport.
type RosterMember struct {
	Xpub string
	UID  string
}

// AttestRosterMessage is the string every participant signs to commit to a
// settled roster: the network, the round, the threshold, the derived address
// and each key with its holder's identity, ordered by key.
func AttestRosterMessage(network, tempID string, m, n int, address string, members []RosterMember) string {
	sorted := append([]RosterMember(nil), members...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Xpub < sorted[j].Xpub })
	var b strings.Builder
	b.WriteString(attestRosterPrefix)
	b.WriteString("\n")
	b.WriteString(network)
	b.WriteString("\n")
	b.WriteString(tempID)
	b.WriteString("\n")
	b.WriteString(strconv.Itoa(m))
	b.WriteString("-of-")
	b.WriteString(strconv.Itoa(n))
	b.WriteString("\n")
	b.WriteString(address)
	for _, mb := range sorted {
		b.WriteString("\n")
		b.WriteString(mb.Xpub)
		b.WriteString(" ")
		b.WriteString(mb.UID)
	}
	return b.String()
}

// rosterMembers pairs every key of the record's roster with the identity said
// to hold it, enforcing a 1-to-1 bijection between rec.Peers and
// rec.Xpubs \ {rec.OwnHD.Xpub}. Identities stay empty on the manual transport,
// whose ids are local.
func rosterMembers(rec *WalletRecord) ([]RosterMember, error) {
	if rec.OwnHD == nil || rec.OwnHD.Xpub == "" {
		return nil, fmt.Errorf("this wallet's own key is missing from the record")
	}
	inRoster := make(map[string]bool, len(rec.Xpubs))
	for _, x := range rec.Xpubs {
		if x == "" || inRoster[x] {
			return nil, fmt.Errorf("the roster contains a missing or duplicate key")
		}
		inRoster[x] = true
	}
	if !inRoster[rec.OwnHD.Xpub] {
		return nil, fmt.Errorf("this wallet's own key is not in the roster")
	}
	if len(rec.Peers) != len(rec.Xpubs)-1 {
		return nil, fmt.Errorf("the record does not name exactly one peer for each cosigner key")
	}
	manual := rec.ManualTransport()
	uidOf := make(map[string]string, len(rec.Xpubs))
	uidOf[rec.OwnHD.Xpub] = rec.OwnUID
	usedUID := make(map[string]bool, len(rec.Xpubs))
	if !manual {
		if rec.OwnUID == "" {
			return nil, fmt.Errorf("this wallet's Bison Relay identity is missing")
		}
		usedUID[rec.OwnUID] = true
	}
	for _, p := range rec.Peers {
		if p == nil {
			return nil, fmt.Errorf("empty peer entry")
		}
		if p.Xpub == "" || !inRoster[p.Xpub] || p.Xpub == rec.OwnHD.Xpub {
			return nil, fmt.Errorf("peer key is missing, not in the roster, or duplicates this wallet's key")
		}
		if _, dup := uidOf[p.Xpub]; dup {
			return nil, fmt.Errorf("the record names two peers for one key")
		}
		if !manual {
			if p.UID == "" || usedUID[p.UID] {
				return nil, fmt.Errorf("a peer identity is missing or duplicated")
			}
			usedUID[p.UID] = true
		}
		uidOf[p.Xpub] = p.UID
	}
	members := make([]RosterMember, 0, len(rec.Xpubs))
	for _, x := range rec.Xpubs {
		uid, ok := uidOf[x]
		if !ok {
			return nil, fmt.Errorf("no member is known to hold one of the wallet's keys")
		}
		if manual {
			uid = ""
		} else if uid == "" {
			return nil, fmt.Errorf("one of the wallet's keys has no Bison Relay identity")
		}
		members = append(members, RosterMember{Xpub: x, UID: uid})
	}
	return members, nil
}

// wireUID is the identity a proof names: the Bison Relay id, or nothing on
// the manual transport.
func wireUID(rec *WalletRecord, uid string) string {
	if rec.ManualTransport() {
		return ""
	}
	return uid
}

// fingerprintBytes is the key-set fingerprint's length: 128 bits, so no two
// rosters can be ground to the same one.
const fingerprintBytes = 16

// KeySetFingerprint renders a roster digest as 16 words of the PGP word list
// members compare out of band. Every node of a wallet signs the same digest,
// so every node shows the same words; any other roster shows different ones.
func KeySetFingerprint(rosterDigest string) []string {
	sum := sha256.Sum256([]byte(rosterDigest))
	words := make([]string, fingerprintBytes)
	for i, b := range sum[:fingerprintBytes] {
		words[i] = pgpwordlist.ByteToMnemonic(b, i)
	}
	return words
}

// AttestInviteMessage is the string an initiator signs on its invite, binding
// its key to the identity that sends the invite.
func AttestInviteMessage(network, tempID, initiatorUID, initiatorXpub string) string {
	return attestInvitePrefix + "\n" + network + "\n" + tempID + "\n" + initiatorUID + "\n" + initiatorXpub
}

// AttestPoPMessage is the string a cosigner signs when it accepts an invite,
// proving it holds the key behind the xpub it is offering before that key ever
// reaches the roster, and naming the initiator it answers and itself.
func AttestPoPMessage(network, tempID, initiatorUID, accepterUID, ownXpub string) string {
	return attestPoPPrefix + "\n" + network + "\n" + tempID + "\n" + initiatorUID + "\n" + accepterUID + "\n" + ownXpub
}

// AttestAddress returns the address whose key signs this participant's
// attestations, so the signer can name it to the wallet.
func AttestAddress(xpub string, params *chaincfg.Params) (string, error) {
	keys, err := KeysAt([]string{xpub}, attestBranch, attestIndex, params)
	if err != nil {
		return "", err
	}
	addr, err := stdaddr.NewAddressPubKeyHashEcdsaSecp256k1V0(dcrutil.Hash160(keys[0]), params)
	if err != nil {
		return "", err
	}
	return addr.String(), nil
}

// signedMessageHash reproduces dcrd's message-signing digest.
func signedMessageHash(message string) ([]byte, error) {
	var buf bytes.Buffer
	if err := wire.WriteVarString(&buf, 0, signedMessageMagic); err != nil {
		return nil, err
	}
	if err := wire.WriteVarString(&buf, 0, message); err != nil {
		return nil, err
	}
	return chainhash.HashB(buf.Bytes()), nil
}

// VerifyAttest checks that sigB64 is a signature over message by the key behind
// xpub. It recovers the signing key rather than trusting any claim about who
// signed, so a signature only ever verifies against the one roster slot whose
// key produced it.
func VerifyAttest(xpub, message, sigB64 string, params *chaincfg.Params) error {
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(sigB64))
	if err != nil {
		return fmt.Errorf("attestation is not valid base64: %w", err)
	}
	if len(sig) != 65 {
		return fmt.Errorf("attestation is %d bytes, want a 65-byte compact signature", len(sig))
	}
	hash, err := signedMessageHash(message)
	if err != nil {
		return err
	}
	pub, compressed, err := ecdsa.RecoverCompact(sig, hash)
	if err != nil {
		return fmt.Errorf("attestation does not recover a key: %w", err)
	}
	// dcrwallet's verifymessage hashes the key in the form the flag names, so
	// only a compressed-key signature verifies the same way out of band.
	if !compressed {
		return fmt.Errorf("attestation is not a compressed-key signature")
	}
	want, err := KeysAt([]string{xpub}, attestBranch, attestIndex, params)
	if err != nil {
		return err
	}
	if !bytes.Equal(pub.SerializeCompressed(), want[0]) {
		return fmt.Errorf("attestation was not signed by the key it claims")
	}
	return nil
}

// VerifyRosterAttests checks a full attestation set against the verifier's own
// locally derived roster: every xpub must carry exactly one valid signature over
// the verifier's own digest. Both halves matter. Requiring every xpub is what
// makes a phantom slot need a real signature; recomputing the message locally is
// what makes a split-view roster fail, because a signature collected over one
// key set cannot verify against another.
func VerifyRosterAttests(rec *WalletRecord, attests []RosterAttest, params *chaincfg.Params) error {
	if rec == nil {
		return fmt.Errorf("no wallet record")
	}
	members, err := rosterMembers(rec)
	if err != nil {
		return err
	}
	message := AttestRosterMessage(rec.Network, rec.TempID, rec.M, rec.N, rec.Address, members)
	seen := make(map[string]bool, len(attests))
	for _, a := range attests {
		if seen[a.Xpub] {
			return fmt.Errorf("attestation set repeats a key")
		}
		seen[a.Xpub] = true
	}
	for _, x := range rec.Xpubs {
		a, ok := attestFor(attests, x)
		if !ok {
			return fmt.Errorf("no cosigner attestation for one of the wallet's keys")
		}
		if err := VerifyAttest(x, message, a.Sig, params); err != nil {
			return err
		}
	}
	if len(attests) != len(rec.Xpubs) {
		return fmt.Errorf("attestation set covers %d keys, the wallet has %d", len(attests), len(rec.Xpubs))
	}
	return nil
}

func attestFor(attests []RosterAttest, xpub string) (RosterAttest, bool) {
	for _, a := range attests {
		if a.Xpub == xpub {
			return a, true
		}
	}
	return RosterAttest{}, false
}
