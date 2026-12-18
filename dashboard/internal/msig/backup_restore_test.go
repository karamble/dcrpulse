// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package msig

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"decred.org/dcrwallet/v5/wallet/udb"
	"github.com/decred/dcrd/chaincfg/v3"
	"github.com/decred/dcrd/hdkeychain/v3"

	"dcrpulse/internal/types"
)

// accountXpubOf derives one account xpub of a harness master key.
func accountXpubOf(t *testing.T, master *hdkeychain.ExtendedKey, number uint32) string {
	t.Helper()
	key := master
	var err error
	for _, step := range []uint32{44, 42, number} {
		if key, err = key.ChildBIP32Std(hdkeychain.HardenedKeyStart + step); err != nil {
			t.Fatal(err)
		}
	}
	return key.Neuter().String()
}

// A member who hands a user a card with an altered roster cannot make it
// restore, even when every field is consistent and the member signed for
// its own keys: the user's own key never signed that key set.
func TestRestoreRefusesAForgedRoster(t *testing.T) {
	hd := newHDHarness(t, "alice", "bob", "carol", "twin")
	hd.masters[hd.nodeByNick("twin").uid] = hd.masters[hd.nodeByNick("alice").uid]
	tempID := hd.createHD(t, 2, "alice", "bob", "carol")
	hd.acceptAll(t, tempID, "bob", "carol")
	hd.settle(t, tempID, "alice", "bob", "carol")
	hd.as("alice")
	genuine, err := ExportBackupCard(hd.ctx, tempID)
	if err != nil {
		t.Fatal(err)
	}
	params := chaincfg.SimNetParams()

	// Bob keeps alice's key and his own, and swaps carol's for a second key
	// of his, under carol's identity. He signs for both of his keys.
	bobMaster := hd.masters[hd.nodeByNick("bob").uid]
	bobXpub := accountXpubOf(t, bobMaster, 1)
	bob2Xpub := accountXpubOf(t, bobMaster, 9)
	raw, _ := json.Marshal(genuine)
	var forged BackupCard
	if err := json.Unmarshal(raw, &forged); err != nil {
		t.Fatal(err)
	}
	rec := forged.Record
	carolUID := hd.nodeByNick("carol").uid
	for _, p := range rec.Peers {
		if p.UID == carolUID {
			p.Xpub = bob2Xpub
		}
	}
	rec.Xpubs = SortXpubs([]string{rec.OwnHD.Xpub, bobXpub, bob2Xpub})
	if rec.Address, err = WalletIDForRoster(2, rec.Xpubs, params); err != nil {
		t.Fatal(err)
	}
	members, err := rosterMembers(rec)
	if err != nil {
		t.Fatal(err)
	}
	digest := AttestRosterMessage(rec.Network, rec.TempID, rec.M, rec.N, rec.Address, members)
	rec.RosterDigest = digest
	hd.as("bob")
	sign := func(account uint32) string {
		sig, err := signMessageSeam(hd.ctx, account, "", digest, []byte("wallet-pass"))
		if err != nil {
			t.Fatal(err)
		}
		return sig
	}
	aliceSig, _ := attestFor(genuine.Record.Attests, rec.OwnHD.Xpub)
	rec.Attests = []RosterAttest{
		{Xpub: rec.OwnHD.Xpub, Sig: aliceSig.Sig},
		{Xpub: bobXpub, Sig: sign(1)},
		{Xpub: bob2Xpub, Sig: sign(9)},
	}

	hd.accounts[hd.nodeByNick("twin").uid] = []string{"restored"}
	origRescan := rescanSeam
	t.Cleanup(func() { rescanSeam = origRescan })
	rescanSeam = func(int64) {}
	hd.as("twin")
	_, err = ImportBackupCard(hd.ctx, &forged, nil)
	if err == nil || !strings.Contains(err.Error(), "not the one its members signed") {
		t.Fatalf("a forged card: got %v", err)
	}
	if _, ok := hd.store("twin").Wallet(rec.Address); ok {
		t.Fatal("the forged wallet was stored")
	}
}

// Only a wallet every member confirmed can be backed up.
func TestExportRefusesAnUnconfirmedRoster(t *testing.T) {
	hd := newHDHarness(t, "alice", "bob")
	tempID := hd.createHD(t, 2, "alice", "bob")
	hd.acceptAll(t, tempID, "bob")
	hd.as("alice")
	if rec := hd.record("alice", tempID); rec.Status != StatusReviewing {
		t.Fatalf("alice is %s, want reviewing", rec.Status)
	}
	if _, err := ExportBackupCard(hd.ctx, tempID); err == nil {
		t.Fatal("a card was exported before every member confirmed")
	}
	if err := ActivateRound(hd.ctx, tempID, []byte("wallet-pass")); err != nil {
		t.Fatal(err)
	}
	hd.pump()
	hd.as("bob")
	if _, err := ExportBackupCard(hd.ctx, tempID); err == nil {
		t.Fatal("bob exported a card before confirming")
	}
}

// A genuine card restores with the same key-set fingerprint, recomputed rather
// than copied, and its own signature taken from the verified set.
func TestRestoreRoundTripKeepsTheFingerprint(t *testing.T) {
	hd, raw := restoreHarness(t)
	card := cardFrom(t, raw)
	rec, err := ImportBackupCard(hd.ctx, card, nil)
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if rec.RosterDigest != card.Record.RosterDigest {
		t.Fatal("the restored digest differs from the original's")
	}
	if strings.Join(KeySetFingerprint(rec.RosterDigest), " ") != strings.Join(KeySetFingerprint(card.Record.RosterDigest), " ") {
		t.Fatal("the fingerprint words differ")
	}
	own, ok := attestFor(rec.Attests, rec.OwnHD.Xpub)
	if !ok || rec.OwnAttest != own.Sig {
		t.Fatal("the restored own signature is not the verified one")
	}

	// A card whose stored digest was tampered with restores with the real one.
	hd2, raw2 := restoreHarness(t)
	card2 := cardFrom(t, raw2)
	card2.Record.RosterDigest = "something else"
	rec2, err := ImportBackupCard(hd2.ctx, card2, nil)
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if rec2.RosterDigest == "something else" {
		t.Fatal("the card's stored digest was taken as it was")
	}
}

// The card carries no payments, so a busy wallet's card stays small.
func TestCardCarriesNoPayments(t *testing.T) {
	hd := newHDHarness(t, "alice", "bob")
	tempID := hd.createHD(t, 2, "alice", "bob")
	hd.acceptAll(t, tempID, "bob")
	hd.settle(t, tempID, "alice", "bob")
	hd.as("alice")
	store := hd.store("alice")
	rawTx := strings.Repeat("ab", 60*300)
	for n := range 23 {
		if err := store.UpdateProposal(tempID, fmt.Sprintf("%064x", n), true, func(_ *WalletRecord, p *Proposal) error {
			p.Role, p.Status, p.RawTx = RoleInitiator, ProposalConfirmed, rawTx
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	card, err := ExportBackupCard(hd.ctx, tempID)
	if err != nil {
		t.Fatal(err)
	}
	if len(card.Record.Proposals) != 0 || len(card.Record.BroadcastHints) != 0 {
		t.Fatalf("the card carries %d payments", len(card.Record.Proposals))
	}
	body, _ := json.Marshal(card)
	if len(body) > 64*1024 {
		t.Fatalf("the card is %d bytes", len(body))
	}
	if _, _, ok := store.Proposal(tempID, fmt.Sprintf("%064x", 0)); !ok {
		t.Fatal("exporting removed the wallet's own payments")
	}
}

// No account is created while the wallet still discovers its accounts, and a
// card from another coin type is refused before any account is created.
func TestRestoreGuardsTheCoinType(t *testing.T) {
	hd, raw := restoreHarness(t)
	twin := hd.nodeByNick("twin").uid
	hd.accounts[twin] = nil
	before := len(hd.accounts[twin])

	walletDiscoveringSeam = func() bool { return true }
	_, err := ImportBackupCard(hd.ctx, cardFrom(t, raw), []byte("wallet-pass"))
	if err == nil || !strings.Contains(err.Error(), "still discovering") {
		t.Fatalf("restore during discovery: got %v", err)
	}
	walletDiscoveringSeam = func() bool { return false }

	other := cardFrom(t, raw)
	other.CoinType = 1
	_, err = ImportBackupCard(hd.ctx, other, []byte("wallet-pass"))
	if err == nil || !strings.Contains(err.Error(), "coin type 1") {
		t.Fatalf("restore across coin types: got %v", err)
	}
	if after := len(hd.accounts[twin]); after != before {
		t.Fatalf("refused restores created %d accounts", after-before)
	}
}

// Creating or accepting a shared wallet waits for account discovery too.
func TestCreateAndAcceptWaitForDiscovery(t *testing.T) {
	hd := newHDHarness(t, "alice", "bob")
	tempID := hd.createHD(t, 2, "alice", "bob")
	hd.pump()
	walletDiscoveringSeam = func() bool { return true }
	hd.as("bob")
	if err := AcceptInviteHD(hd.ctx, tempID, []byte("wallet-pass")); !errors.Is(err, errDiscoveryRunning) {
		t.Fatalf("accept during discovery: got %v", err)
	}
	hd.as("alice")
	_, err := CreateSharedWalletHD(hd.ctx, "second", 2, []InviteePeer{{UID: hd.nodeByNick("bob").uid, Nick: "bob"}}, "", []byte("wallet-pass"))
	if !errors.Is(err, errDiscoveryRunning) {
		t.Fatalf("create during discovery: got %v", err)
	}
	if n := len(hd.accounts[hd.nodeByNick("bob").uid]); n != 0 {
		t.Fatalf("bob created %d accounts during discovery", n)
	}
}

// A restore whose account listing fails stops with that error instead of
// creating accounts it does not need.
func TestRestoreStopsWhenAccountsCannotBeListed(t *testing.T) {
	hd, raw := restoreHarness(t)
	twin := hd.nodeByNick("twin").uid
	before := len(hd.accounts[twin])
	accountsSeam = func(context.Context) ([]types.AccountInfo, error) {
		return nil, errors.New("wallet unreachable")
	}
	_, err := ImportBackupCard(hd.ctx, cardFrom(t, raw), []byte("wallet-pass"))
	if err == nil || !strings.Contains(err.Error(), "wallet unreachable") {
		t.Fatalf("restore without an account list: got %v", err)
	}
	if after := len(hd.accounts[twin]); after != before {
		t.Fatalf("the failed restore created %d accounts", after-before)
	}

	// A wallet always has account 0; a list without it is no answer either.
	accountsSeam = func(context.Context) ([]types.AccountInfo, error) { return nil, nil }
	_, err = ImportBackupCard(hd.ctx, cardFrom(t, raw), []byte("wallet-pass"))
	if err == nil || !strings.Contains(err.Error(), "listed no accounts") {
		t.Fatalf("restore with an empty account list: got %v", err)
	}
	if after := len(hd.accounts[twin]); after != before {
		t.Fatalf("the restore with an empty account list created %d accounts", after-before)
	}
}

// Only seed accounts prove ownership and count as the wallet's last account.
func TestRestoreCountsOnlySeedAccounts(t *testing.T) {
	hd, raw := restoreHarness(t)
	card := cardFrom(t, raw)
	imported := uint32(1<<31 + 5)
	accountsSeam = func(context.Context) ([]types.AccountInfo, error) {
		return []types.AccountInfo{{AccountNumber: 0}, {AccountNumber: imported}}, nil
	}
	origXpub := accountXpubSeam
	accountXpubSeam = func(ctx context.Context, number uint32) (string, error) {
		if number == imported {
			return card.Record.OwnHD.Xpub, nil
		}
		return origXpub(ctx, number)
	}
	if _, err := ImportBackupCard(hd.ctx, card, nil); !errors.Is(err, ErrRestoreNeedsPassphrase) {
		t.Fatalf("an xpub-imported account was taken as the seed's: got %v", err)
	}

	accountsSeam = func(context.Context) ([]types.AccountInfo, error) {
		return []types.AccountInfo{{AccountNumber: 0}, {AccountNumber: 3}, {AccountNumber: udb.ImportedAddrAccount}}, nil
	}
	highest, err := highestNormalAccount(hd.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if highest != 3 {
		t.Fatalf("the highest seed account is %d, want 3", highest)
	}
}
