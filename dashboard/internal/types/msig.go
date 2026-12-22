// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package types

// MsigInvitee names one Bison Relay contact to invite into a shared
// wallet round.
type MsigInvitee struct {
	UID  string `json:"uid"`
	Nick string `json:"nick"`
}

// MsigInviteRequest starts a shared wallet round. The invitees plus this
// wallet form the n keys of an m-of-n scheme. The wallet passphrase
// creates the round's dedicated account.
type MsigInviteRequest struct {
	Label      string        `json:"label"`
	M          int           `json:"m"`
	Invitees   []MsigInvitee `json:"invitees"`
	Transport  string        `json:"transport,omitempty"`
	Passphrase string        `json:"passphrase"`
}

// MsigImportRequest carries one hand-carried coordination message. ID
// and FromUID name the wallet and cosigner for every frame except
// invitations, which instead carry the sender's display name.
type MsigImportRequest struct {
	Body      string `json:"body"`
	ID        string `json:"id,omitempty"`
	FromUID   string `json:"fromUid,omitempty"`
	FromLabel string `json:"fromLabel,omitempty"`
}

// MsigActionRequest targets one shared wallet round by tempId or address.
// Accepting carries the wallet passphrase to create the dedicated
// account; declining never needs it.
type MsigActionRequest struct {
	ID         string `json:"id"`
	Reason     string `json:"reason,omitempty"`
	Passphrase string `json:"passphrase,omitempty"`
}

// MsigRecipient is one payment output of a proposal.
type MsigRecipient struct {
	Address     string `json:"address"`
	AmountAtoms int64  `json:"amountAtoms"`
}

// MsigPreviewRequest asks what a shared wallet payment would spend and cost,
// without signing anything.
type MsigPreviewRequest struct {
	WalletID   string          `json:"walletId"`
	Recipients []MsigRecipient `json:"recipients"`
	SendAll    bool            `json:"sendAll,omitempty"`
}

// MsigProposeRequest builds, self-signs and dispatches a shared wallet
// payment. QueueUIDs lists the cosigners to ask, in order. SendAll sweeps
// the wallet's whole spendable balance to a single recipient, whose
// amount is then computed server-side.
type MsigProposeRequest struct {
	WalletID           string          `json:"walletId"`
	Recipients         []MsigRecipient `json:"recipients"`
	SendAll            bool            `json:"sendAll,omitempty"`
	QueueUIDs          []string        `json:"queueUids"`
	Note               string          `json:"note,omitempty"`
	HopTTLSecs         int64           `json:"hopTtlSecs,omitempty"`
	ExpectedTotalAtoms int64           `json:"expectedTotalAtoms,omitempty"`
	ExpectedFeeAtoms   int64           `json:"expectedFeeAtoms,omitempty"`
	Passphrase         string          `json:"passphrase"`
}

// MsigProposalActionRequest targets one proposal of a shared wallet.
type MsigProposalActionRequest struct {
	WalletID   string `json:"walletId"`
	TxID       string `json:"txid"`
	Reason     string `json:"reason,omitempty"`
	Passphrase string `json:"passphrase,omitempty"`
}
