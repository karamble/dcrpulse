// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package msig

import (
	"dcrpulse/internal/utils"

	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"decred.org/dcrwallet/v5/wallet/udb"
)

// ListForActiveWallet returns the active wallet's shared-wallet records,
// newest first, plus the wallet's name.
func ListForActiveWallet(ctx context.Context) (string, []*WalletRecord, error) {
	network, err := networkSeam(ctx)
	if err != nil {
		return "", nil, err
	}
	store, err := manager(network).StoreFor(activeWalletSeam())
	if err != nil {
		return "", nil, err
	}
	recs := store.Wallets()
	sort.Slice(recs, func(i, j int) bool { return recs[i].CreatedAt > recs[j].CreatedAt })
	return store.WalletName(), recs, nil
}

// Detail returns one record, its owning wallet's name and whether that
// wallet is the active one.
func Detail(ctx context.Context, id string) (*WalletRecord, string, bool, error) {
	network, err := networkSeam(ctx)
	if err != nil {
		return nil, "", false, err
	}
	store, rec := manager(network).Route(id, nil)
	if rec == nil {
		return nil, "", false, fmt.Errorf("unknown shared wallet %s", id)
	}
	return rec, store.WalletName(), store.WalletName() == activeWalletSeam(), nil
}

// BackupCard bundles everything a restore needs: the xpub roster, the
// cursors and this wallet's own account coordinates. The seed alone
// recovers nothing (the roster lives only here), and the xpubs recover
// nothing without the exact derivation procedure, so the card names its
// scheme and a restore refuses schemes it does not implement: deriving
// any other way would rebuild the wrong wallet. Payments and journals
// are device-local and deliberately excluded. CoinType is the coin type
// the wallet derived its own key under; a wallet deriving under another
// one can never reproduce that key.
type BackupCard struct {
	CardVersion      int           `json:"cardVersion"`
	DerivationScheme string        `json:"derivationScheme"`
	WalletName       string        `json:"walletName"`
	ExportedAt       int64         `json:"exportedAt"`
	CoinType         uint32        `json:"coinType"`
	Record           *WalletRecord `json:"record"`
}

const backupCardVersion = 3

// ErrRestoreNeedsPassphrase asks the caller to re-run the restore with
// the wallet passphrase: the card's dedicated account does not exist yet
// and recreating it needs one.
var ErrRestoreNeedsPassphrase = fmt.Errorf("the wallet passphrase is needed to recreate this shared wallet's account")

// assumedAccountGapLimit mirrors dcrwallet's DefaultAccountGapLimit: the
// wallet refuses a new account while this many trailing accounts have no
// transaction history. The value is config-only upstream and cannot be
// queried over RPC, so the stock default is assumed.
const assumedAccountGapLimit = 10

// ErrRestoreAccountGap reports a restore the wallet is guaranteed to
// refuse: reaching the card's account would require creating more
// consecutive unused accounts than the wallet allows.
var ErrRestoreAccountGap = fmt.Errorf("the wallet refuses to create that many unused accounts in a row")

// ExportBackupCard builds the backup card for one shared wallet.
func ExportBackupCard(ctx context.Context, id string) (*BackupCard, error) {
	rec, walletName, isActive, err := Detail(ctx, id)
	if err != nil {
		return nil, err
	}
	// The card records the coin type of the active wallet, so only the
	// owning wallet may export it.
	if !isActive {
		return nil, fmt.Errorf("this shared wallet belongs to wallet %q; switch to it first", walletName)
	}
	// Only a wallet every member confirmed is backed up: its card carries the
	// signatures a restore checks the key set against.
	if !rec.HD || rec.Status != StatusActive || rec.Address == "" || len(rec.Xpubs) == 0 ||
		rec.OwnHD == nil || len(rec.Attests) == 0 {
		return nil, fmt.Errorf("shared wallet %q has not activated yet; nothing to back up", rec.Label)
	}
	coinType, err := coinTypeSeam(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now().Unix()
	network, err := networkSeam(ctx)
	if err != nil {
		return nil, err
	}
	if store, _ := manager(network).Route(rec.TempID, nil); store != nil {
		if err := store.UpdateWallet(rec.TempID, func(r *WalletRecord) error {
			r.BackupExportedAt = now
			return nil
		}); err != nil {
			return nil, err
		}
	}
	rec.Proposals, rec.BroadcastHints, rec.HintAdmissions, rec.PendingRescan = nil, nil, nil, nil
	rec.BackupExportedAt = 0
	return &BackupCard{
		CardVersion:      backupCardVersion,
		DerivationScheme: DerivationScheme,
		WalletName:       walletName,
		ExportedAt:       now,
		CoinType:         coinType,
		Record:           rec,
	}, nil
}

// ImportBackupCard restores a shared wallet from its backup card into
// the active wallet. Ownership is proven by extended-key equality: the
// same seed derives the same account xpub, so the card's own xpub must
// match an account of this wallet, located by scanning every account,
// which also survives renames and renumbering. Only when no account
// matches are accounts created sequentially up to the card's number,
// which needs the wallet passphrase and is bounded by the wallet's
// unused-account gap limit. The ladder windows are re-imported
// and one deferred rescan bounded by the creation height recovers the
// history.
func ImportBackupCard(ctx context.Context, card *BackupCard, passphrase []byte) (*WalletRecord, error) {
	defer utils.Zero(passphrase)
	if card == nil || card.Record == nil {
		return nil, fmt.Errorf("the backup file is empty")
	}
	if card.CardVersion > backupCardVersion {
		return nil, fmt.Errorf("this backup was made by a newer dcrpulse; upgrade to restore it")
	}
	if card.CardVersion < backupCardVersion {
		return nil, fmt.Errorf("this backup predates HD shared wallets and cannot be restored by this build")
	}
	if card.DerivationScheme != DerivationScheme {
		return nil, fmt.Errorf("this backup uses derivation scheme %q; this build implements %q and restoring would rebuild the wrong addresses",
			card.DerivationScheme, DerivationScheme)
	}
	rec := card.Record
	if !rec.HD || rec.Address == "" || len(rec.Xpubs) == 0 || rec.OwnHD == nil {
		return nil, fmt.Errorf("the backup file is missing the roster or the account key")
	}
	network, err := networkSeam(ctx)
	if err != nil {
		return nil, err
	}
	if rec.Network != network {
		return nil, fmt.Errorf("this backup is for %s; this wallet runs on %s", rec.Network, network)
	}
	params, err := paramsForNetwork(network)
	if err != nil {
		return nil, err
	}
	if err := ValidateXpubRoster(rec.Xpubs, rec.N); err != nil {
		return nil, fmt.Errorf("the backup roster is malformed: %v", err)
	}
	ownIn := false
	for _, x := range rec.Xpubs {
		if x == rec.OwnHD.Xpub {
			ownIn = true
		}
	}
	if !ownIn {
		return nil, fmt.Errorf("the backup key is not part of the shared wallet's roster")
	}
	if err := validateCardRecord(rec); err != nil {
		return nil, fmt.Errorf("the backup file is malformed: %v", err)
	}
	// The card's cursors are hints nobody signed: the import stays bounded
	// and the rescan finds the usage past the limits.
	capCardCursors(rec)
	// In-flight state belongs to the wallet the card was taken from.
	rec.Proposals, rec.BroadcastHints, rec.HintAdmissions, rec.PendingRescan = nil, nil, nil, nil
	// Recompute the wallet id rather than trusting the card.
	derived, err := WalletIDForRoster(rec.M, rec.Xpubs, params)
	if err != nil {
		return nil, err
	}
	if derived != rec.Address {
		return nil, fmt.Errorf("the backup roster does not derive its recorded address")
	}
	// The wallet's coin type decides which key its seed derives for the
	// card's account. Refuse before any account is created while it may
	// still change, or when it is not the card's.
	if walletDiscoveringSeam() {
		return nil, fmt.Errorf("this wallet is still discovering its accounts; restore the card once discovery has finished")
	}
	coinType, err := coinTypeSeam(ctx)
	if err != nil {
		return nil, err
	}
	if coinType != card.CoinType {
		return nil, fmt.Errorf("this backup comes from a wallet deriving its keys under coin type %d, but this wallet derives under coin type %d and its seed can never produce the backup's key; restore the card into a wallet that derives under coin type %d",
			card.CoinType, coinType, card.CoinType)
	}
	// Every member signed this exact key set and these holders. A card whose
	// roster was altered after the fact carries no valid set for it.
	if err := VerifyRosterAttests(rec, rec.Attests, params); err != nil {
		return nil, fmt.Errorf("the backup's key set is not the one its members signed: %v", err)
	}
	store, err := manager(network).StoreFor(activeWalletSeam())
	if err != nil {
		return nil, err
	}
	if _, exists := store.Wallet(rec.Address); exists {
		return nil, fmt.Errorf("this shared wallet is already restored here")
	}
	if _, exists := store.Wallet(rec.TempID); exists {
		return nil, fmt.Errorf("this shared wallet is already restored here")
	}
	account, err := locateAccountByXpub(ctx, rec.OwnHD.Xpub)
	if err != nil {
		// Preflight before demanding a passphrase: every account created on
		// the way up is unused, so a target more than the gap limit past the
		// wallet's last account is guaranteed to be refused.
		highest, herr := highestNormalAccount(ctx)
		if herr != nil {
			return nil, herr
		}
		if rec.OwnHD.Account > highest+assumedAccountGapLimit {
			return nil, fmt.Errorf("%w: the backup needs account %d but this wallet's accounts end at %d; recover the seed's used accounts first (a full seed restore with account discovery), then retry",
				ErrRestoreAccountGap, rec.OwnHD.Account, highest)
		}
		if len(passphrase) == 0 {
			return nil, ErrRestoreNeedsPassphrase
		}
		account, err = recreateAccountTo(ctx, rec.OwnHD, passphrase)
		if err != nil {
			return nil, err
		}
	}

	restored := cloneRecord(rec)
	restored.Status = StatusActive
	restored.FailReason = ""
	restored.BackupExportedAt = 0
	restored.OwnHD.Account = account
	// The digest the fingerprint is drawn from, and the signatures shown per
	// member, come from the verified set, not from the card's own fields.
	members, err := rosterMembers(restored)
	if err != nil {
		return nil, err
	}
	restored.RosterDigest = AttestRosterMessage(restored.Network, restored.TempID, restored.M, restored.N, restored.Address, members)
	restored.OwnAttest = ""
	if a, ok := attestFor(restored.Attests, restored.OwnHD.Xpub); ok {
		restored.OwnAttest = a.Sig
	}
	for _, p := range restored.Peers {
		p.AttestSig = ""
		if a, ok := attestFor(restored.Attests, p.Xpub); ok {
			p.AttestSig = a.Sig
		}
	}
	// Import everything from scratch; the card's cursors only widen the
	// window, they are not trusted as import state.
	if restored.Ext != nil {
		restored.Ext.ImportedThrough = 0
	}
	if restored.Int != nil {
		restored.Int.ImportedThrough = 0
	}
	// Import before saving, so a restore that fails or is cancelled part way
	// leaves no record behind to repeat it on the next start.
	if _, err := importLadder(ctx, restored, func(branch, through uint32) error {
		cursorFor(restored, branch).ImportedThrough = through
		return nil
	}); err != nil {
		return nil, fmt.Errorf("the wallet could not import the ladder: %v", err)
	}
	if err := store.PutWallet(restored); err != nil {
		return nil, err
	}
	scanFrom := int64(0)
	if restored.CreatedHeight > 1 {
		scanFrom = restored.CreatedHeight - 1
	}
	if tip, terr := tipHeightSeam(ctx); terr == nil && tip >= 0 && restored.CreatedHeight > tip {
		scanFrom = 0
	}
	requestRescan(store, restored.TempID, scanFrom)
	out, _ := store.Wallet(restored.TempID)
	return out, nil
}

// maxRestoreCursor bounds the unauthenticated cursor hints a backup card
// may request during initial script import; deeper usage on chain is walked
// gap-by-gap by discoverUsage after the restore rescan settles. A variable
// so tests can lower it.
var maxRestoreCursor uint32 = 16_384

// maxRestoreChangeSlack bounds how far Int.Next may lead Int.LastUsed from
// unbroadcast or cancelled spend proposals on a restored card.
const maxRestoreChangeSlack = 2_048

// capCardCursors lowers a card's cursors to the restore limits.
func capCardCursors(rec *WalletRecord) {
	for _, c := range []*CursorState{rec.Ext, rec.Int} {
		if c != nil {
			c.Next = min(c.Next, maxRestoreCursor)
			c.LastUsed = min(c.LastUsed, maxRestoreCursor)
		}
	}
	if c := rec.Int; c != nil {
		c.Next = min(c.Next, c.LastUsed+maxRestoreChangeSlack)
	}
}

// validateCardRecord checks the parts of a backup card the restore keeps, so a
// malformed card is refused before anything is written.
func validateCardRecord(rec *WalletRecord) error {
	if !validTempID(rec.TempID) {
		return fmt.Errorf("bad wallet id")
	}
	if len(rec.Label) > MaxLabelLen {
		return fmt.Errorf("label exceeds %d characters", MaxLabelLen)
	}
	if rec.Role != RoleInitiator && rec.Role != RoleCosigner {
		return fmt.Errorf("unknown role %q", rec.Role)
	}
	if rec.Transport != "" && rec.Transport != TransportManual {
		return fmt.Errorf("unknown transport %q", rec.Transport)
	}
	if rec.CreatedHeight < 0 || rec.CreatedHeight > math.MaxInt32 {
		return fmt.Errorf("invalid creation height %d", rec.CreatedHeight)
	}
	if _, err := rosterMembers(rec); err != nil {
		return err
	}
	// dcrwallet derives no index past MaxAddressesPerAccount, and no member
	// hands out a receive address past the last used one plus the gap.
	for _, b := range []struct {
		c   *CursorState
		gap uint32
	}{{rec.Ext, GapExt}, {rec.Int, GapInt}} {
		if b.c != nil && (b.c.Next > udb.MaxAddressesPerAccount-b.gap || b.c.LastUsed > udb.MaxAddressesPerAccount-b.gap) {
			return fmt.Errorf("address cursor out of range")
		}
	}
	if c := rec.Ext; c != nil && c.Next > c.LastUsed+GapExt {
		return fmt.Errorf("receive cursor is past the gap")
	}
	return nil
}

// locateAccountByXpub scans every account for the one whose extended
// public key matches; renames and different numbering do not matter.
func locateAccountByXpub(ctx context.Context, xpub string) (uint32, error) {
	accounts, err := accountsSeam(ctx)
	if err != nil {
		return 0, err
	}
	for _, a := range accounts {
		// Only seed accounts prove the key comes from this wallet's seed.
		if a.AccountNumber >= udb.ImportedAddrAccount {
			continue
		}
		got, err := accountXpubSeam(ctx, a.AccountNumber)
		if err != nil {
			continue
		}
		if got == xpub {
			return a.AccountNumber, nil
		}
	}
	return 0, fmt.Errorf("no account of this wallet holds the backup's key")
}

// highestNormalAccount reports the wallet's highest BIP44 account
// number, ignoring the imported and xpub-imported ranges.
func highestNormalAccount(ctx context.Context) (uint32, error) {
	accounts, err := accountsSeam(ctx)
	if err != nil {
		return 0, err
	}
	highest, seen := uint32(0), false
	for _, a := range accounts {
		if a.AccountNumber < udb.ImportedAddrAccount {
			seen = true
			highest = max(highest, a.AccountNumber)
		}
	}
	// A wallet always has account 0, so a list without it is no answer.
	if !seen {
		return 0, fmt.Errorf("the wallet listed no accounts")
	}
	return highest, nil
}

// recreateAccountTo creates accounts sequentially until the card's
// account number exists, then proves the seed by xpub equality.
func recreateAccountTo(ctx context.Context, own *OwnHDKey, passphrase []byte) (uint32, error) {
	for i := 0; i < int(own.Account)+1; i++ {
		highest, err := highestNormalAccount(ctx)
		if err != nil {
			return 0, err
		}
		if highest >= own.Account {
			break
		}
		name := fmt.Sprintf("shared-restored-%d", highest+1)
		if _, err := createAccountSeam(ctx, name, passphrase); err != nil {
			if strings.Contains(err.Error(), "no transaction history") {
				return 0, fmt.Errorf("%w: recreate account %d: %w; recover the seed's used accounts first, then retry",
					ErrRestoreAccountGap, highest+1, err)
			}
			return 0, fmt.Errorf("recreate account %d: %w", highest+1, err)
		}
	}
	got, err := accountXpubSeam(ctx, own.Account)
	if err != nil {
		return 0, err
	}
	if got != own.Xpub {
		return 0, fmt.Errorf("this wallet's seed does not produce the backup's key; restore it into the wallet whose seed created it")
	}
	return own.Account, nil
}

// SetHidden clears an ended setup from the shared wallet list, or brings it
// back. A record that has not ended stays in view and is refused.
func SetHidden(ctx context.Context, id string, hidden bool) error {
	network, err := networkSeam(ctx)
	if err != nil {
		return err
	}
	store, rec := manager(network).Route(id, nil)
	if rec == nil {
		return fmt.Errorf("unknown shared wallet %s", id)
	}
	return store.UpdateWallet(rec.TempID, func(r *WalletRecord) error {
		if !r.Terminal() {
			return fmt.Errorf("only a setup that ended can be cleared from the list")
		}
		r.Hidden = hidden
		return nil
	})
}

// PendingItem is one action waiting on the user, across every local
// wallet: an invite to answer or a verified roster waiting for its
// wallet to become active.
type PendingItem struct {
	WalletName    string `json:"walletName"`
	TempID        string `json:"tempId"`
	Label         string `json:"label"`
	M             int    `json:"m"`
	N             int    `json:"n"`
	Status        string `json:"status"`
	InitiatorNick string `json:"initiatorNick,omitempty"`
	NeedsSwitch   bool   `json:"needsSwitch"`
	Kind          string `json:"kind"`
	// Transport is "manual" when the wallet's messages are handed over by hand.
	Transport string `json:"transport,omitempty"`

	// ProposedPeers is who the initiator says the other cosigners are, so
	// an invitee sees the membership before it accepts. Initiator-asserted
	// and unverified: the UI must present it as a claim, not a fact.
	ProposedPeers []RosterPeer `json:"proposedPeers,omitempty"`
}

// SharedAccounts reports the dedicated account numbers of every shared
// wallet in the active wallet's registry, so account listings can keep
// those key reservoirs out of spend selectors. Every record counts,
// terminal ones included: the account never stops being a reservoir.
// Best-effort by design; any failure reports no accounts rather than
// breaking the listing.
func SharedAccounts(ctx context.Context) map[uint32]bool {
	out := make(map[uint32]bool)
	network, err := networkSeam(ctx)
	if err != nil {
		return out
	}
	s, err := manager(network).StoreFor(activeWalletSeam())
	if err != nil {
		return out
	}
	for _, rec := range s.Wallets() {
		if rec.HD && rec.OwnHD != nil {
			out[rec.OwnHD.Account] = true
		}
	}
	return out
}

// PendingRequest is one payment request waiting for this wallet's approval.
type PendingRequest struct {
	TempID      string `json:"tempId"`
	Label       string `json:"label"`
	TxID        string `json:"txid"`
	FromUID     string `json:"fromUid"`
	FromNick    string `json:"fromNick"`
	AmountAtoms int64  `json:"amountAtoms"`
	CreatedAt   int64  `json:"createdAt"`
	// AnswerBy is when the proposer's relay moves on, unset when unknown.
	AnswerBy int64 `json:"answerBy,omitempty"`
}

// IncomingRequests lists the payment requests waiting for this wallet's
// approval, oldest first, in the active wallet only: only it can approve.
// It reads the registry and nothing else.
func IncomingRequests(ctx context.Context) ([]PendingRequest, error) {
	network, err := networkSeam(ctx)
	if err != nil {
		return nil, err
	}
	s, err := manager(network).StoreFor(activeWalletSeam())
	if err != nil {
		return nil, err
	}
	out := []PendingRequest{}
	for _, rec := range s.Wallets() {
		for _, p := range rec.Proposals {
			if p.Status != ProposalIncoming {
				continue
			}
			out = append(out, PendingRequest{
				TempID: rec.TempID, Label: rec.Label, TxID: p.TxID,
				FromUID: p.FromUID, FromNick: p.FromNick,
				AmountAtoms: payoutAtoms(p.Outputs), CreatedAt: p.CreatedAt, AnswerBy: p.AnswerBy,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt != out[j].CreatedAt {
			return out[i].CreatedAt < out[j].CreatedAt
		}
		return out[i].TxID < out[j].TxID
	})
	return out, nil
}

// Pending lists open invites and deferred imports across all wallets.
func Pending(ctx context.Context) ([]PendingItem, error) {
	network, err := networkSeam(ctx)
	if err != nil {
		return nil, err
	}
	m := manager(network)
	m.OpenExisting()
	if _, err := m.StoreFor(activeWalletSeam()); err != nil {
		return nil, err
	}
	active := activeWalletSeam()
	var items []PendingItem
	for _, s := range m.Stores() {
		for _, rec := range s.Wallets() {
			var kind string
			switch rec.Status {
			case StatusInvited:
				kind = "invite"
			case StatusPendingImport:
				kind = "resume"
			case StatusReviewing:
				// Every key is in; the initiator has to look at the
				// cosigners and sign off before anything is announced.
				kind = "activate"
			case StatusConfirming:
				// The roster verified; the cosigner has to confirm who
				// holds the keys before the wallet can receive funds.
				kind = "confirm"
			default:
				continue
			}
			item := PendingItem{
				WalletName:  s.WalletName(),
				TempID:      rec.TempID,
				Label:       rec.Label,
				M:           rec.M,
				N:           rec.N,
				Status:      rec.Status,
				NeedsSwitch: s.WalletName() != active,
				Kind:        kind,
				Transport:   rec.Transport,
			}
			if len(rec.Peers) > 0 {
				item.InitiatorNick = rec.Peers[0].Nick
			}
			if kind == "invite" {
				item.ProposedPeers = rec.ProposedPeers
			}
			items = append(items, item)
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].TempID < items[j].TempID })
	return items, nil
}
