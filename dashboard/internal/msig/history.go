// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package msig

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"sort"

	"github.com/decred/dcrd/txscript/v4"
	"github.com/decred/dcrd/txscript/v4/stdaddr"
	"github.com/decred/dcrd/txscript/v4/stdscript"
	"github.com/decred/dcrd/wire"

	"dcrpulse/internal/services"
)

// walletTxsSeam lists the active wallet's own transactions from a height on.
var walletTxsSeam = services.MsigWalletTransactions

// History entry kinds and this member's part in a sent payment.
const (
	HistoryReceived = "received"
	HistorySent     = "sent"

	PartProposed  = "proposed"
	PartApproved  = "approved"
	PartSigned    = "signed"
	PartNotAsked  = "not_asked"
	PartNotSigned = "not_signed"
)

// HistoryMember names a member of the shared wallet in its history.
type HistoryMember struct {
	UID  string `json:"uid,omitempty"`
	Nick string `json:"nick,omitempty"`
	You  bool   `json:"you,omitempty"`
}

// HistoryEntry is one transaction that paid into or out of a shared wallet.
type HistoryEntry struct {
	TxID          string `json:"txid"`
	Kind          string `json:"kind"`
	Height        int32  `json:"height"`
	Confirmations int64  `json:"confirmations"`
	Timestamp     int64  `json:"timestamp"`
	// AmountAtoms is what came in for a deposit and what went to the
	// recipients for a payment.
	AmountAtoms int64 `json:"amountAtoms"`
	// FeeAtoms is known when the wallet recorded every input it spent.
	FeeAtoms int64            `json:"feeAtoms,omitempty"`
	Outputs  []ProposalOutput `json:"outputs"`
	Proposer *HistoryMember   `json:"proposer,omitempty"`
	Signers  []HistoryMember  `json:"signers,omitempty"`
	Part     string           `json:"part,omitempty"`
	Note     string           `json:"note,omitempty"`
}

// History lists every transaction that paid into or out of the shared
// wallet, newest first, from the active wallet's own records. Who signed a
// payment is read from its signatures, checked against the members' keys.
func History(ctx context.Context, walletID string) ([]HistoryEntry, int64, error) {
	network, err := networkSeam(ctx)
	if err != nil {
		return nil, 0, err
	}
	store, rec := manager(network).Route(walletID, nil)
	if rec == nil {
		return nil, 0, fmt.Errorf("unknown shared wallet %s", walletID)
	}
	if err := requireActive(store, rec); err != nil {
		return nil, 0, err
	}
	view, err := ladderFor(rec)
	if err != nil {
		return nil, 0, err
	}
	params, err := paramsForNetwork(rec.Network)
	if err != nil {
		return nil, 0, err
	}
	tip, err := tipHeightSeam(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("read the chain tip: %v", err)
	}
	startHeight := int64(0)
	if rec.CreatedHeight > 1 && rec.CreatedHeight <= tip {
		startHeight = min(rec.CreatedHeight-1, math.MaxInt32)
	}
	txs, err := walletTxsSeam(ctx, int32(startHeight))
	if err != nil {
		return nil, 0, err
	}
	members := historyMembers(rec)
	var entries []HistoryEntry
	for _, wtx := range txs {
		var tx wire.MsgTx
		if err := tx.Deserialize(bytes.NewReader(wtx.Raw)); err != nil {
			continue
		}
		// An input is the shared wallet's when its redeem script, the last
		// push of its signature script, pays to one of the ladder's addresses.
		inputs := make([]ProposalInput, 0, len(tx.TxIn))
		for _, in := range tx.TxIn {
			redeem := lastPush(in.SignatureScript)
			if len(redeem) == 0 {
				continue
			}
			addr, err := stdaddr.NewAddressScriptHashV0(redeem, params)
			if err != nil {
				continue
			}
			if _, ok := view.byAddr[addr.String()]; ok {
				inputs = append(inputs, ProposalInput{
					TxID: in.PreviousOutPoint.Hash.String(), Vout: in.PreviousOutPoint.Index,
					Tree: in.PreviousOutPoint.Tree, Address: addr.String(),
				})
			}
		}
		var outputs []ProposalOutput
		var toShared, toOthers, totalOut int64
		for _, out := range tx.TxOut {
			totalOut += out.Value
			addr := ""
			if _, addrs := stdscript.ExtractAddrs(out.Version, out.PkScript, params); len(addrs) == 1 {
				addr = addrs[0].String()
			}
			_, shared := view.byAddr[addr]
			if shared {
				toShared += out.Value
			} else {
				toOthers += out.Value
			}
			outputs = append(outputs, ProposalOutput{Address: addr, Atoms: out.Value, IsChange: shared})
		}
		if len(inputs) == 0 && toShared == 0 {
			continue
		}
		e := HistoryEntry{TxID: wtx.TxID, Height: wtx.Height, Timestamp: wtx.Timestamp}
		if wtx.Height >= 0 {
			e.Confirmations = max(tip-int64(wtx.Height)+1, 1)
		}
		if len(inputs) == 0 {
			e.Kind = HistoryReceived
			e.AmountAtoms = toShared
			for _, o := range outputs {
				if o.IsChange {
					e.Outputs = append(e.Outputs, ProposalOutput{Address: o.Address, Atoms: o.Atoms})
				}
			}
			entries = append(entries, e)
			continue
		}
		e.Kind = HistorySent
		e.AmountAtoms = toOthers
		e.Outputs = outputs
		if len(inputs) == len(tx.TxIn) {
			var totalIn int64
			for _, d := range wtx.Debits {
				totalIn += d.PrevAmount
			}
			if len(wtx.Debits) == len(tx.TxIn) && totalIn >= totalOut {
				e.FeeAtoms = totalIn - totalOut
			}
			e.Signers = signersOf(rec, &tx, inputs, members)
		}
		describePart(&e, rec.Proposals[wtx.TxID])
		entries = append(entries, e)
	}
	sort.SliceStable(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if (a.Height < 0) != (b.Height < 0) {
			return a.Height < 0
		}
		if a.Height != b.Height {
			return a.Height > b.Height
		}
		return a.Timestamp > b.Timestamp
	})
	return entries, tip, nil
}

// lastPush returns the final data push of a signature script.
func lastPush(sigScript []byte) []byte {
	var last []byte
	tok := txscript.MakeScriptTokenizer(0, sigScript)
	for tok.Next() {
		last = tok.Data()
	}
	if tok.Err() != nil {
		return nil
	}
	return last
}

// historyMembers maps each roster xpub to the member holding it.
func historyMembers(rec *WalletRecord) map[string]HistoryMember {
	members := make(map[string]HistoryMember, len(rec.Peers)+1)
	if rec.OwnHD != nil {
		members[rec.OwnHD.Xpub] = HistoryMember{You: true}
	}
	for _, p := range rec.Peers {
		if p.Xpub != "" {
			members[p.Xpub] = HistoryMember{UID: p.UID, Nick: p.Nick}
		}
	}
	return members
}

// signersOf names the members whose signatures are on every input, checked
// against their keys; nil when the signatures cannot be attributed.
func signersOf(rec *WalletRecord, tx *wire.MsgTx, inputs []ProposalInput, members map[string]HistoryMember) []HistoryMember {
	resolve, err := resolverForInputs(rec, inputs)
	if err != nil {
		return nil
	}
	owners, err := VerifyProposalUpdateHD(tx, tx.TxHash().String(), resolve)
	if err != nil {
		return nil
	}
	var signers []HistoryMember
	for _, x := range rec.Xpubs {
		if owners[x] {
			signers = append(signers, members[x])
		}
	}
	return signers
}

// describePart names who proposed a payment and what this member did in it.
func describePart(e *HistoryEntry, prop *Proposal) {
	signed := false
	for _, s := range e.Signers {
		if s.You {
			signed = true
		}
	}
	switch {
	case prop != nil && prop.Role == RoleInitiator:
		e.Proposer = &HistoryMember{You: true}
		e.Part = PartProposed
	case prop != nil:
		e.Proposer = &HistoryMember{UID: prop.FromUID, Nick: prop.FromNick}
		switch {
		case signed:
			e.Part = PartApproved
		case prop.NoticeOnly:
			e.Part = PartNotAsked
		default:
			e.Part = PartNotSigned
		}
	case signed:
		e.Part = PartSigned
	default:
		e.Part = PartNotSigned
	}
	if prop != nil {
		e.Note = prop.Note
	}
}
