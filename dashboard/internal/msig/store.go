// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package msig

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"dcrpulse/internal/fsutil"

	"dcrpulse/internal/config"
)

// Shared-wallet records persist per wallet in msig.json next to the
// wallet's config.json. The wallet database itself keeps the imported
// script, but it cannot enumerate scripts, name cosigners or survive a
// seed restore, so this registry is the durable source of truth for
// everything except keys.

// storeSchemaVersion 2 added the HD ladder fields; 3 added the manual
// transport (record transport + typed outbox items). Documents are
// forward-readable (unknown JSON fields are dropped on the next save),
// which is exactly why openStore refuses files written by a NEWER build:
// silently stripping a future schema's fields would destroy state.
// Version 4 adds the live invalid-signature state; 5 adds bounded broadcast hints.
const storeSchemaVersion = 5

// TransportManual marks a wallet whose coordination frames are ferried
// by the humans themselves instead of Bison Relay. The empty string is
// the Bison Relay default, keeping older records byte-stable.
const TransportManual = "manual"

// seenTTL keeps journaled mids and sent outbox items past the BR server's
// 7 day delivery horizon so a replayed frame can never look new.
const seenTTL = 30 * 24 * time.Hour

// journalHorizon is how long a processed mid is kept: past the longest an
// envelope may stay valid (ManualTTL plus ClockSkewGrace, see Parse).
const journalHorizon = seenTTL + time.Hour

// Path resolution seams; tests point them at temp directories.
var (
	walletDirFn  = config.WalletDir
	walletsDirFn = config.WalletsDir
)

// Wallet record roles.
const (
	RoleInitiator = "initiator"
	RoleCosigner  = "cosigner"
)

// Wallet record statuses. Initiators move inviting, reviewing, activating,
// active. Cosigners move invited, accepted, confirming, attested,
// pending_import, active; pending_import holds a fully verified roster whose
// script import waits for the owning wallet to become the active one.
//
// Reviewing and confirming are the two human checkpoints: every key is in, but
// nobody signs off on the key set until its holder has looked at it. See
// attest.go for why that step cannot be automated away.
const (
	StatusInviting      = "inviting"
	StatusReviewing     = "reviewing"
	StatusActivating    = "activating"
	StatusActive        = "active"
	StatusInvited       = "invited"
	StatusAccepted      = "accepted"
	StatusConfirming    = "confirming"
	StatusAttested      = "attested"
	StatusPendingImport = "pending_import"
	StatusDeclined      = "declined"
	StatusFailed        = "failed"
)

// Per-peer handshake states tracked by the initiator.
const (
	PeerInvited    = "invited"
	PeerAccepted   = "accepted"
	PeerRosterSent = "roster_sent"
	PeerReady      = "ready"
	PeerDeclined   = "declined"
)

// Outbox item states.
const (
	OutboxSending = "sending"
	OutboxSent    = "sent"
)

// Proposal statuses. A proposer collects signatures, then broadcasts; a
// cosigner sees an incoming request it can sign or reject. Superseded
// marks a proposal whose inputs were spent by a different transaction.
const (
	ProposalCollecting = "collecting"
	ProposalReady      = "ready"
	ProposalInvalid    = "invalid"
	ProposalBroadcast  = "broadcast"
	ProposalConfirmed  = "confirmed"
	ProposalIncoming   = "incoming"
	ProposalSigned     = "signed"
	ProposalDeclined   = "declined"
	ProposalFailed     = "failed"
	ProposalAborted    = "aborted"
	ProposalSuperseded = "superseded"
	// ProposalExpired marks a request whose transaction passed its expiry
	// height unmined; consensus never mines it after that.
	ProposalExpired = "expired"
)

// Per-hop states in a proposer's cosigner queue.
const (
	HopPending  = "pending"
	HopSent     = "sent"
	HopSigned   = "signed"
	HopDeclined = "declined"
	HopTimeout  = "timeout"
)

// OwnHDKey records this wallet's HD contribution: the dedicated
// account's number and its extended public key. The xpub doubles as the
// restore-time ownership proof, since the same seed always derives the
// same xpub at the same account.
type OwnHDKey struct {
	Xpub    string `json:"xpub"`
	Account uint32 `json:"account"`
}

// CursorState tracks one branch of an HD wallet's ladder. Next is the
// next index to hand out, ImportedThrough is one past the highest index
// whose script this wallet has imported, and LastUsed is one past the
// highest index observed used on-chain (0 = none). All three count raw
// child indices, skipped holes included.
type CursorState struct {
	Next            uint32 `json:"next"`
	ImportedThrough uint32 `json:"importedThrough"`
	LastUsed        uint32 `json:"lastUsed"`
}

// Peer is one cosigner as seen from this node.
type Peer struct {
	UID    string `json:"uid"`
	Nick   string `json:"nick"`
	PubKey string `json:"pubkey,omitempty"`
	Xpub   string `json:"xpub,omitempty"`
	State  string `json:"state"`
	// AttestSig is this peer's verified signature over the roster, stored
	// only once it checked out against the peer's own key.
	AttestSig  string `json:"attestSig,omitempty"`
	LastSeenTs int64  `json:"lastSeenTs,omitempty"`
	Reason     string `json:"reason,omitempty"`
}

// OutboxItem is one frame persisted before its first send attempt so a
// crash between the state change and the send never loses the message.
// Bodies are resent byte-identical; receiver mid journals absorb repeats.
// Manual items are never sent by the engine: they wait for the user to
// hand them over, and Type/RecID let the export surface group them
// without re-parsing bodies.
type OutboxItem struct {
	MID    string `json:"mid"`
	ToUID  string `json:"toUid"`
	Body   string `json:"body"`
	State  string `json:"state"`
	Ts     int64  `json:"ts"`
	Manual bool   `json:"manual,omitempty"`
	Type   string `json:"type,omitempty"`
	RecID  string `json:"recId,omitempty"`
	TxID   string `json:"txid,omitempty"`
}

// ProposalInput is one shared UTXO a proposal spends. Values are
// recorded so a cosigner can verify the fee without a chain lookup;
// Address names the ladder rung the input spends from.
type ProposalInput struct {
	TxID    string `json:"txid"`
	Vout    uint32 `json:"vout"`
	Tree    int8   `json:"tree"`
	Atoms   int64  `json:"atoms"`
	Address string `json:"address,omitempty"`
}

// ProposalOutput is one recipient of a proposal.
type ProposalOutput struct {
	Address  string `json:"address"`
	Atoms    int64  `json:"atoms"`
	IsChange bool   `json:"isChange"`
}

// QueueHop is one cosigner's turn in the signing relay.
type QueueHop struct {
	UID      string `json:"uid"`
	Nick     string `json:"nick"`
	State    string `json:"state"`
	SentMID  string `json:"sentMid,omitempty"`
	SentAt   int64  `json:"sentAt,omitempty"`
	Deadline int64  `json:"deadline,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

// Proposal is one spend awaiting or having gathered signatures. The txid
// is stable from construction because Decred excludes signatures from it,
// so it keys the proposal for its whole life.
type Proposal struct {
	NoticeOnly bool             `json:"noticeOnly,omitempty"`
	TxID       string           `json:"txid"`
	Role       string           `json:"role"`
	Status     string           `json:"status"`
	RawTx      string           `json:"rawTx"`
	SigCount   int              `json:"sigCount"`
	SignedBy   map[string]bool  `json:"signedBy,omitempty"`
	Inputs     []ProposalInput  `json:"inputs"`
	Outputs    []ProposalOutput `json:"outputs"`
	FeeAtoms   int64            `json:"feeAtoms"`
	Note       string           `json:"note,omitempty"`
	Reason     string           `json:"reason,omitempty"`
	Queue      []*QueueHop      `json:"queue,omitempty"`
	HopTTLSecs int64            `json:"hopTtlSecs,omitempty"`
	FromUID    string           `json:"fromUid,omitempty"`
	FromNick   string           `json:"fromNick,omitempty"`
	EndedBy    map[string]int64 `json:"endedBy,omitempty"`
	CreatedAt  int64            `json:"createdAt"`
	UpdatedAt  int64            `json:"updatedAt"`

	// AnswerBy is when a received request's relay moves past this member, in
	// unix seconds; unset when the request is handed over by hand.
	AnswerBy int64 `json:"answerBy,omitempty"`

	// ExpiryHeight is the block height at which the request ends; the
	// transaction itself carries no expiry, which would lock its coins.
	ExpiryHeight int64 `json:"expiryHeight,omitempty"`

	// BroadcastError is the network's last refusal to take the payment.
	BroadcastError string `json:"broadcastError,omitempty"`
}

// Terminal reports whether a proposal can never progress again.
func (p *Proposal) Terminal() bool {
	switch p.Status {
	case ProposalConfirmed, ProposalDeclined, ProposalFailed, ProposalAborted, ProposalSuperseded, ProposalExpired:
		return true
	}
	return false
}

// Live reports whether a proposal still holds a claim on its inputs.
func (p *Proposal) Live() bool {
	if p.NoticeOnly {
		return false
	}
	switch p.Status {
	case ProposalCollecting, ProposalReady, ProposalInvalid, ProposalIncoming, ProposalSigned, ProposalBroadcast:
		return true
	}
	return false
}

// WalletRecord is one shared wallet's lifecycle state.
type WalletRecord struct {
	TempID  string `json:"tempId"`
	Address string `json:"address,omitempty"`
	Label   string `json:"label"`
	M       int    `json:"m"`
	N       int    `json:"n"`
	Network string `json:"network"`

	// The ladder: the roster's account xpubs, this wallet's own account,
	// and the per-branch cursors. Address holds the external index-0
	// address, the wallet's identity.
	HD    bool         `json:"hd,omitempty"`
	Xpubs []string     `json:"xpubs,omitempty"`
	OwnHD *OwnHDKey    `json:"ownHd,omitempty"`
	Ext   *CursorState `json:"ext,omitempty"`
	Int   *CursorState `json:"int,omitempty"`

	// Cosigner attestations over the settled roster (see attest.go).
	// RosterDigest is the exact string this node signed, kept so a re-send
	// never needs the passphrase again. Attests is the verified set; it is
	// only ever written after every signature checked out, so its presence
	// is what the UI reads as "these keys are confirmed".
	RosterDigest string         `json:"rosterDigest,omitempty"`
	OwnAttest    string         `json:"ownAttest,omitempty"`
	Attests      []RosterAttest `json:"attests,omitempty"`

	// ProposedPeers is who the initiator said it was inviting, captured
	// from the invite so the invitee can see the membership before
	// accepting. Unverified by construction, and kept apart from Peers so
	// it can never be mistaken for a settled roster.
	ProposedPeers []RosterPeer `json:"proposedPeers,omitempty"`

	Transport string `json:"transport,omitempty"`

	Role          string  `json:"role"`
	Status        string  `json:"status"`
	FailReason    string  `json:"failReason,omitempty"`
	CreatedHeight int64   `json:"createdHeight,omitempty"`
	InitiatorUID  string  `json:"initiatorUid,omitempty"`
	Peers         []*Peer `json:"peers"`
	CreatedAt     int64   `json:"createdAt"`
	UpdatedAt     int64   `json:"updatedAt"`

	// Hidden keeps an ended setup out of the list until the user brings it back.
	Hidden bool `json:"hidden,omitempty"`

	// BackupExportedAt is when this member last downloaded the backup card,
	// in unix seconds. Device-local: a card neither carries nor restores it.
	BackupExportedAt int64 `json:"backupExportedAt,omitempty"`

	// OwnUID is this node's Bison Relay identity, signed into its proofs and
	// the roster. Empty on the manual transport, which has no shared ids.
	OwnUID string `json:"ownUid,omitempty"`

	// PendingRescan is a wallet rescan this shared wallet still needs; it
	// stays until a pass that started after the request ran to its end.
	PendingRescan *RescanRequest `json:"pendingRescan,omitempty"`

	Proposals      map[string]*Proposal      `json:"proposals,omitempty"`
	BroadcastHints map[string]*BroadcastHint `json:"broadcastHints,omitempty"`
	HintAdmissions map[string][]int64        `json:"hintAdmissions,omitempty"`
}

// RescanRequest is a wallet rescan from From that a shared wallet needs,
// asked for at RequestedAt (unix nanoseconds).
type RescanRequest struct {
	From        int64 `json:"from"`
	RequestedAt int64 `json:"requestedAt"`
}

// Terminal reports whether the record can never progress again.
func (r *WalletRecord) Terminal() bool {
	return r.Status == StatusDeclined || r.Status == StatusFailed
}

// ManualTransport reports whether this wallet's frames are hand-carried.
func (r *WalletRecord) ManualTransport() bool { return r.Transport == TransportManual }

// peerByUID returns the peer entry for uid, or nil.
func (r *WalletRecord) peerByUID(uid string) *Peer {
	for _, p := range r.Peers {
		if p.UID == uid {
			return p
		}
	}
	return nil
}

type storeFile struct {
	HintBudgets   hintBudgets              `json:"hintBudgets,omitempty"`
	SchemaVersion int                      `json:"schemaVersion"`
	Wallets       map[string]*WalletRecord `json:"wallets"`
	ProcessedMids map[string]int64         `json:"processedMids"`
	Outbox        []*OutboxItem            `json:"outbox"`
}

// Store is one wallet's msig.json. All mutations rewrite the whole
// document atomically under the mutex; documents are a few KB.
type Store struct {
	mu         sync.Mutex
	path       string
	walletName string
	data       *storeFile
}

func openStore(path, walletName string) (*Store, error) {
	f, migrated, err := readStoreFile(path)
	if err != nil {
		return nil, err
	}
	s := &Store{path: path, walletName: walletName, data: f}
	if migrated {
		if err := s.saveLocked(); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// readStoreFile decodes msig.json, or an empty registry when there is none,
// and reports whether it came from an older schema.
func readStoreFile(path string) (*storeFile, bool, error) {
	empty := &storeFile{
		SchemaVersion: storeSchemaVersion,
		Wallets:       make(map[string]*WalletRecord),
		ProcessedMids: make(map[string]int64),
	}
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return empty, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if len(raw) == 0 {
		return empty, false, nil
	}
	var f storeFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, false, fmt.Errorf("parse %s: %v", path, err)
	}
	if f.SchemaVersion > storeSchemaVersion {
		return nil, false, fmt.Errorf("%s was written by a newer dcrpulse (schema %d, this build reads %d); upgrade instead of downgrading",
			path, f.SchemaVersion, storeSchemaVersion)
	}
	if f.Wallets == nil {
		f.Wallets = make(map[string]*WalletRecord)
	}
	if f.ProcessedMids == nil {
		f.ProcessedMids = make(map[string]int64)
	}
	migrated := f.SchemaVersion < storeSchemaVersion
	if f.SchemaVersion < 5 {
		migrateBroadcastHints(&f, time.Now())
	}
	f.SchemaVersion = storeSchemaVersion
	return &f, migrated, nil
}

// writeStoreSeam persists the registry; tests make it fail.
var writeStoreSeam = atomicWriteJSON

// saveLocked persists the registry. When the write fails, memory goes back
// to what the file holds, the last state that was saved, so no change that
// did not persist outlives the failure.
func (s *Store) saveLocked() error {
	err := writeStoreSeam(s.path, s.data)
	if err == nil {
		return nil
	}
	if f, _, rerr := readStoreFile(s.path); rerr == nil {
		s.data = f
	} else {
		msigLog.Errorf("reload %s after a failed save: %v", s.path, rerr)
	}
	return err
}

// notifyChange, when set, is invoked with a record's stable id after a
// wallet or proposal mutation persists. The engine points it at the
// browser event bus: pages reload on the frame's arrival event before the
// engine finishes processing it, so without a commit signal they render
// the pre-frame state until a manual refresh.
var notifyChange func(walletID string)

func notifyRecordChanged(r *WalletRecord) {
	if notifyChange == nil || r == nil {
		return
	}
	id := r.Address
	if id == "" {
		id = r.TempID
	}
	if id != "" {
		notifyChange(id)
	}
}

// WalletName returns the owning dcrpulse wallet's name.
func (s *Store) WalletName() string { return s.walletName }

func cloneRecord(r *WalletRecord) *WalletRecord {
	if r == nil {
		return nil
	}
	c := *r
	if r.BroadcastHints != nil {
		c.BroadcastHints = make(map[string]*BroadcastHint, len(r.BroadcastHints))
		for id, h := range r.BroadcastHints {
			hc := *h
			c.BroadcastHints[id] = &hc
		}
	}
	if r.HintAdmissions != nil {
		c.HintAdmissions = make(map[string][]int64, len(r.HintAdmissions))
		for uid, ts := range r.HintAdmissions {
			c.HintAdmissions[uid] = append([]int64(nil), ts...)
		}
	}
	c.Peers = make([]*Peer, len(r.Peers))
	for i, p := range r.Peers {
		pc := *p
		c.Peers[i] = &pc
	}
	c.Xpubs = append([]string(nil), r.Xpubs...)
	c.Attests = append([]RosterAttest(nil), r.Attests...)
	c.ProposedPeers = append([]RosterPeer(nil), r.ProposedPeers...)
	if r.OwnHD != nil {
		hc := *r.OwnHD
		c.OwnHD = &hc
	}
	if r.Ext != nil {
		ec := *r.Ext
		c.Ext = &ec
	}
	if r.Int != nil {
		ic := *r.Int
		c.Int = &ic
	}
	if r.PendingRescan != nil {
		pc := *r.PendingRescan
		c.PendingRescan = &pc
	}
	if r.Proposals != nil {
		c.Proposals = make(map[string]*Proposal, len(r.Proposals))
		for k, p := range r.Proposals {
			c.Proposals[k] = cloneProposal(p)
		}
	}
	return &c
}

func cloneProposal(p *Proposal) *Proposal {
	if p == nil {
		return nil
	}
	c := *p
	c.Inputs = append([]ProposalInput(nil), p.Inputs...)
	c.Outputs = append([]ProposalOutput(nil), p.Outputs...)
	c.Queue = make([]*QueueHop, len(p.Queue))
	for i, h := range p.Queue {
		hc := *h
		c.Queue[i] = &hc
	}
	if p.SignedBy != nil {
		c.SignedBy = make(map[string]bool, len(p.SignedBy))
		for k, v := range p.SignedBy {
			c.SignedBy[k] = v
		}
	}
	if p.EndedBy != nil {
		c.EndedBy = make(map[string]int64, len(p.EndedBy))
		for k, v := range p.EndedBy {
			c.EndedBy[k] = v
		}
	}
	return &c
}

// Proposal returns a clone of one proposal of a shared wallet.
func (s *Store) Proposal(walletID, txid string) (*WalletRecord, *Proposal, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.lookupLocked(walletID)
	if r == nil {
		return nil, nil, false
	}
	p, ok := r.Proposals[txid]
	if !ok {
		return cloneRecord(r), nil, false
	}
	return cloneRecord(r), cloneProposal(p), true
}

// UpdateProposal mutates one proposal under the store lock, creating it
// when create is true.
func (s *Store) UpdateProposal(walletID, txid string, create bool, fn func(*WalletRecord, *Proposal) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	live := s.lookupLocked(walletID)
	if live == nil {
		return fmt.Errorf("unknown shared wallet %s", walletID)
	}
	// The callback works on a copy, which replaces the record only once it
	// succeeded; an error leaves the record exactly as it was.
	r := cloneRecord(live)
	if r.Proposals == nil {
		r.Proposals = make(map[string]*Proposal)
	}
	p, ok := r.Proposals[txid]
	if !ok {
		if !create {
			return fmt.Errorf("unknown proposal %s", txid)
		}
		now := time.Now().Unix()
		p = &Proposal{TxID: txid, CreatedAt: now}
		r.Proposals[txid] = p
	}
	if err := fn(r, p); err != nil {
		return err
	}
	now := time.Now().Unix()
	p.UpdatedAt = now
	r.UpdatedAt = now
	s.data.Wallets[live.TempID] = r
	if err := s.saveLocked(); err != nil {
		return err
	}
	notifyRecordChanged(r)
	return nil
}

// Wallets returns clones of every record.
func (s *Store) Wallets() []*WalletRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*WalletRecord, 0, len(s.data.Wallets))
	for _, r := range s.data.Wallets {
		out = append(out, cloneRecord(r))
	}
	return out
}

// Wallet returns a clone of the record whose tempId or address is id.
func (s *Store) Wallet(id string) (*WalletRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.lookupLocked(id)
	if r == nil {
		return nil, false
	}
	return cloneRecord(r), true
}

func (s *Store) lookupLocked(id string) *WalletRecord {
	if r, ok := s.data.Wallets[id]; ok {
		return r
	}
	for _, r := range s.data.Wallets {
		if r.Address != "" && r.Address == id {
			return r
		}
	}
	return nil
}

// PutWallet inserts a new record keyed by its tempId.
func (s *Store) PutWallet(r *WalletRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.TempID == "" {
		return fmt.Errorf("record has no tempId")
	}
	if _, exists := s.data.Wallets[r.TempID]; exists {
		return fmt.Errorf("record %s already exists", r.TempID)
	}
	now := time.Now().Unix()
	r.CreatedAt = now
	r.UpdatedAt = now
	s.data.Wallets[r.TempID] = r
	if err := s.saveLocked(); err != nil {
		return err
	}
	notifyRecordChanged(r)
	return nil
}

// UpdateWallet mutates the record identified by tempId or address under
// the store lock. The callback works on a copy that replaces the record
// only when it succeeds; returning an error abandons the mutation.
func (s *Store) UpdateWallet(id string, fn func(*WalletRecord) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	live := s.lookupLocked(id)
	if live == nil {
		return fmt.Errorf("unknown shared wallet %s", id)
	}
	r := cloneRecord(live)
	if err := fn(r); err != nil {
		return err
	}
	r.UpdatedAt = time.Now().Unix()
	s.data.Wallets[live.TempID] = r
	if err := s.saveLocked(); err != nil {
		return err
	}
	notifyRecordChanged(r)
	return nil
}

// DeleteWallet removes a record when ok, checked under the store lock,
// allows it. Only invites never accepted are deleted: they hold no keys and
// no account.
func (s *Store) DeleteWallet(id string, ok func(*WalletRecord) bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.lookupLocked(id)
	if r == nil || !ok(r) {
		return nil
	}
	delete(s.data.Wallets, r.TempID)
	return s.saveLocked()
}

// PruneJournal drops processed-frame ids older than the replay horizon. No
// envelope stays valid longer than that (Parse caps its expiry), so a
// pruned id can never be replayed.
func (s *Store) PruneJournal(now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cutoff := now.Add(-journalHorizon).Unix()
	pruned := false
	for k, ts := range s.data.ProcessedMids {
		if ts < cutoff {
			delete(s.data.ProcessedMids, k)
			pruned = true
		}
	}
	if !pruned {
		return nil
	}
	return s.saveLocked()
}

// MarkProcessed journals a frame mid and reports whether it was new.
// Mids older than the replay horizon are pruned opportunistically.
func (s *Store) MarkProcessed(mid string, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.markProcessedLocked(mid, now) {
		return false, nil
	}
	return true, s.saveLocked()
}

// UnmarkProcessed removes a frame mid from the replay journal when an inbound
// handler had to hold the verified frame back for a transient wallet RPC error.
func (s *Store) UnmarkProcessed(mid string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.data.ProcessedMids[mid]; !ok {
		return nil
	}
	delete(s.data.ProcessedMids, mid)
	return s.saveLocked()
}

const maxProcessedMids = 8192

// markProcessedLocked journals a mid and reports whether it was new. The
// caller must hold s.mu and save.
func (s *Store) markProcessedLocked(mid string, now time.Time) bool {
	if _, dup := s.data.ProcessedMids[mid]; dup {
		return false
	}
	if len(s.data.ProcessedMids) >= maxProcessedMids {
		cutoff := now.Add(-seenTTL).Unix()
		for k, ts := range s.data.ProcessedMids {
			if ts < cutoff {
				delete(s.data.ProcessedMids, k)
			}
		}
		if len(s.data.ProcessedMids) >= maxProcessedMids {
			type midEntry struct {
				mid string
				ts  int64
			}
			entries := make([]midEntry, 0, len(s.data.ProcessedMids))
			for k, ts := range s.data.ProcessedMids {
				entries = append(entries, midEntry{mid: k, ts: ts})
			}
			sort.Slice(entries, func(i, j int) bool {
				if entries[i].ts != entries[j].ts {
					return entries[i].ts < entries[j].ts
				}
				return entries[i].mid < entries[j].mid
			})
			evict := len(s.data.ProcessedMids) - maxProcessedMids + 1
			if evict < maxProcessedMids/8 {
				evict = maxProcessedMids / 8
			}
			if evict > len(entries) {
				evict = len(entries)
			}
			for i := 0; i < evict; i++ {
				delete(s.data.ProcessedMids, entries[i].mid)
			}
		}
	}
	s.data.ProcessedMids[mid] = now.Unix()
	return true
}

// AppendOutbox persists a frame before its first send attempt, and journals
// its mid. Journaling our own sends is what keeps a frame from coming back at
// us as if a peer had sent it: history replay serves both directions and tells
// them apart only by nick, which the relay cannot always supply, and a hand-off
// card can be pasted back into the node that exported it. A mid we minted is
// never one we should act on.
func (s *Store) AppendOutbox(item *OutboxItem) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Outbox = append(s.data.Outbox, item)
	s.markProcessedLocked(item.MID, time.Now())
	return s.saveLocked()
}

// MarkOutboxSent flips one outbox item to sent and prunes sent items
// older than the replay horizon. Items are keyed by mid AND recipient:
// an invite fans the same mid out to every peer.
func (s *Store) MarkOutboxSent(mid, toUID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cutoff := time.Now().Add(-seenTTL).Unix()
	changed := false
	kept := s.data.Outbox[:0]
	for _, it := range s.data.Outbox {
		if it.MID == mid && it.ToUID == toUID && it.State != OutboxSent {
			it.State = OutboxSent
			changed = true
		}
		if it.State == OutboxSent && it.Ts < cutoff {
			changed = true
			continue
		}
		kept = append(kept, it)
	}
	s.data.Outbox = kept
	if !changed {
		return nil
	}
	return s.saveLocked()
}

// PendingOutbox returns clones of items still awaiting a successful send.
// SeenMid reports whether a frame id was already processed.
func (s *Store) SeenMid(mid string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.data.ProcessedMids[mid]
	return ok
}

// UpdateOutboxBody persists a re-framed body (same mid and payload, a
// fresh expiry) so manual exports never hand out stale envelopes.
func (s *Store) UpdateOutboxBody(mid, toUID, newBody string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for _, it := range s.data.Outbox {
		if it.MID == mid && it.ToUID == toUID && it.Body != newBody {
			it.Body = newBody
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return s.saveLocked()
}

func (s *Store) PendingOutbox() []*OutboxItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*OutboxItem
	for _, it := range s.data.Outbox {
		if it.State != OutboxSent {
			c := *it
			out = append(out, &c)
		}
	}
	return out
}

// atomicWriteJSON writes doc to path via a temp file rename. Kept local so
// the package stays self-contained, mirroring the timestamp store.
func atomicWriteJSON(path string, doc any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(path, raw, 0o600)
}

// Manager opens and caches the per-wallet stores of one network and
// routes inbound frames to the store holding the referenced record.
type Manager struct {
	mu      sync.Mutex
	network string
	stores  map[string]*Store
}

var (
	mgrMu sync.Mutex
	mgr   *Manager
)

// manager returns the process-wide store manager for the network,
// resetting it if the network ever changes.
func manager(network string) *Manager {
	mgrMu.Lock()
	defer mgrMu.Unlock()
	if mgr == nil || mgr.network != network {
		mgr = &Manager{network: network, stores: make(map[string]*Store)}
	}
	return mgr
}

func msigPath(network, walletName string) string {
	return filepath.Join(walletDirFn(network, walletName), "msig.json")
}

// StoreFor opens (or returns the cached) store of one wallet.
func (m *Manager) StoreFor(walletName string) (*Store, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s, ok := m.stores[walletName]; ok {
		return s, nil
	}
	s, err := openStore(msigPath(m.network, walletName), walletName)
	if err != nil {
		return nil, err
	}
	m.stores[walletName] = s
	return s, nil
}

// Route finds the store and record for a tempId or shared address across
// every wallet on this network, opening stores lazily from disk. Records
// are returned as clones. The match filter disambiguates rounds that span
// two local wallets (both sides of a handshake share the tempId when a
// user cosigns between their own wallets); the active wallet's store is
// preferred for the same reason.
func (m *Manager) Route(id string, match func(*WalletRecord) bool) (*Store, *WalletRecord) {
	if match == nil {
		match = func(*WalletRecord) bool { return true }
	}
	try := func(s *Store) *WalletRecord {
		if r, ok := s.Wallet(id); ok && match(r) {
			return r
		}
		return nil
	}
	if s, err := m.StoreFor(activeWalletSeam()); err == nil {
		if r := try(s); r != nil {
			return s, r
		}
	}
	scan := func() (*Store, *WalletRecord) {
		m.mu.Lock()
		stores := make([]*Store, 0, len(m.stores))
		for _, s := range m.stores {
			stores = append(stores, s)
		}
		m.mu.Unlock()
		for _, s := range stores {
			if r := try(s); r != nil {
				return s, r
			}
		}
		return nil, nil
	}
	if s, r := scan(); r != nil {
		return s, r
	}
	m.OpenExisting()
	return scan()
}

// OpenExisting opens every wallet store that already has an msig.json on
// disk, without creating any.
func (m *Manager) OpenExisting() {
	dirs, _ := filepath.Glob(filepath.Join(walletsDirFn(m.network), "*", "msig.json"))
	for _, p := range dirs {
		name := filepath.Base(filepath.Dir(p))
		if _, err := m.StoreFor(name); err != nil {
			continue
		}
	}
}

// Stores returns every currently opened store.
func (m *Manager) Stores() []*Store {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*Store, 0, len(m.stores))
	for _, s := range m.stores {
		out = append(out, s)
	}
	return out
}
