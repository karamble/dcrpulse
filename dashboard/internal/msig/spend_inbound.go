// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package msig

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/decred/dcrd/txscript/v4/stdscript"
	"github.com/decred/dcrd/wire"
)

// inboundSpend routes a spend-protocol frame to the shared wallet it
// names. Frames for wallets this node does not hold are dropped without
// journaling so a later restore can still process them.
func inboundSpend(ctx context.Context, m *Manager, msg *Message, frame *Frame, fromUID, fromNick string, now time.Time) {
	store, rec := m.Route(msg.WalletID, func(r *WalletRecord) bool {
		return r.Address == msg.WalletID
	})
	if rec == nil {
		msigLog.Warnf("%s frame for unknown shared wallet from %s, left for catch-up", msg.Type, fromNick)
		return
	}
	// Only members speak the spend protocol.
	if rec.peerByUID(fromUID) == nil {
		msigLog.Warnf("%s frame from a non-member for %q", msg.Type, rec.Label)
		return
	}
	if msg.Type == TypeBroadcast {
		if _, err := store.admitBroadcastHint(rec.TempID, msg.TxID, fromUID, fromNick, now); err != nil {
			msigLog.Warnf("broadcast hint: %v", err)
		}
		return
	}
	// A payment request is checked against its own wallet's UTXOs, so it waits
	// unjournaled until that wallet is active and the catch-up delivers it again.
	if msg.Type == TypeSignReq && store.WalletName() != activeWalletSeam() {
		msigLog.Infof("payment request for %q waits until wallet %q is active", rec.Label, store.WalletName())
		return
	}
	fresh, err := store.MarkProcessed(frame.MID, now)
	if err != nil {
		msigLog.Warnf("journal: %v", err)
		return
	}
	if !fresh {
		return
	}
	switch msg.Type {
	case TypeSignReq:
		// A relayed request expires when the proposer's relay moves on, so
		// its expiry is when this member's answer is due.
		var answerBy int64
		if !rec.ManualTransport() {
			answerBy = frame.Exp.Unix()
		}
		inboundSignReq(ctx, store, rec, msg, fromUID, fromNick, now, answerBy)
	case TypeSig:
		inboundSig(store, rec, msg, fromUID)
	case TypeSigDecline:
		inboundSigDecline(store, rec, msg, fromUID, fromNick)
	case TypeAbort:
		inboundAbort(store, rec, msg, fromUID, fromNick)
	}
}

// inboundAbort takes the news that a payment request ended. From the member
// who sent it, a copy still waiting here, or already signed, stops holding
// the funds, and a member whose signature is on it passes the news on: the
// transaction carries no expiry, so the signature stays valid until its
// coins move. From any other member it only keeps a marker where nothing is
// known, so this node never signs that exact transaction later; it never
// changes a request this node holds.
func inboundAbort(store *Store, rec *WalletRecord, msg *Message, fromUID, fromNick string) {
	expired := msg.Reason == EndedExpired
	_, prop, ok := store.Proposal(rec.TempID, msg.TxID)
	if !ok || endedMarker(prop) {
		recordEnded(store, rec, msg.TxID, expired, fromUID, fromNick)
		return
	}
	if prop.Role != RoleCosigner || prop.FromUID != fromUID {
		return
	}
	status, reason := ProposalAborted, "withdrawn by "+fromNick
	if expired {
		status, reason = ProposalExpired, "the payment request expired"
	}
	unanswered, signed := false, false
	if err := store.UpdateProposal(rec.TempID, msg.TxID, false, func(_ *WalletRecord, p *Proposal) error {
		if p.Role != RoleCosigner || p.FromUID != fromUID ||
			(p.Status != ProposalIncoming && p.Status != ProposalSigned) {
			return fmt.Errorf("payment request %s is not open", msg.TxID[:12])
		}
		unanswered = p.Status == ProposalIncoming
		signed = p.Status == ProposalSigned
		p.Status = status
		p.Reason = reason
		return nil
	}); err != nil {
		return
	}
	msigLog.Infof("payment request %s for %q %s", msg.TxID[:12], rec.Label, reason)
	switch {
	case expired:
		expiredAlert(rec, prop)
	case unanswered:
		paymentAlert(rec, msg.TxID, alertPaymentWithdrawn, ProposalAborted,
			fmt.Sprintf("%s withdrew the payment request for %s.", fromNick, paymentPhrase(rec, prop)))
	}
	if signed {
		announceEnded(store, rec, msg.TxID, msg.Reason)
	}
}

// maxEndedMarkers bounds how many ended requests a wallet remembers per
// reporting member without ever having held them; the oldest go first.
const maxEndedMarkers = 200

func ensureMarkerReporters(p *Proposal) {
	if p.EndedBy == nil {
		p.EndedBy = make(map[string]int64, 1)
		if p.FromUID != "" {
			p.EndedBy[p.FromUID] = p.CreatedAt * int64(time.Second)
		}
	}
}

func markerTimestamp(p *Proposal, uid string) (int64, bool) {
	if len(p.EndedBy) > 0 {
		ts, ok := p.EndedBy[uid]
		return ts, ok
	}
	if p.FromUID == uid {
		return p.CreatedAt * int64(time.Second), true
	}
	return 0, false
}

func evictPeerEndedMarkers(r *WalletRecord, fromUID string) {
	type entry struct {
		p  *Proposal
		ts int64
	}
	var markers []entry
	for _, p := range r.Proposals {
		if !endedMarker(p) {
			continue
		}
		if ts, ok := markerTimestamp(p, fromUID); ok {
			markers = append(markers, entry{p: p, ts: ts})
		}
	}
	if len(markers) < maxEndedMarkers {
		return
	}
	sort.Slice(markers, func(i, j int) bool {
		if markers[i].ts != markers[j].ts {
			return markers[i].ts < markers[j].ts
		}
		return markers[i].p.TxID < markers[j].p.TxID
	})
	for _, m := range markers[:len(markers)-maxEndedMarkers+1] {
		ensureMarkerReporters(m.p)
		delete(m.p.EndedBy, fromUID)
		if len(m.p.EndedBy) == 0 {
			delete(r.Proposals, m.p.TxID)
			continue
		}
		if m.p.FromUID == fromUID {
			for remUID := range m.p.EndedBy {
				m.p.FromUID = remUID
				if rp := r.peerByUID(remUID); rp != nil {
					m.p.FromNick = rp.Nick
				}
				break
			}
		}
	}
}

// markerBlocksRequest reports whether an endedMarker came from the sender of
// the incoming request or from a member whose cryptographic signature is
// present on the incoming transaction.
func markerBlocksRequest(r *WalletRecord, p *Proposal, senderUID string, signers map[string]bool) bool {
	checkUID := func(uid string) bool {
		if uid == "" {
			return false
		}
		if uid == senderUID {
			return true
		}
		if signers != nil && r != nil {
			if kp := r.peerByUID(uid); kp != nil && kp.Xpub != "" && signers[kp.Xpub] {
				return true
			}
		}
		return false
	}
	if len(p.EndedBy) > 0 {
		for uid := range p.EndedBy {
			if checkUID(uid) {
				return true
			}
		}
		return false
	}
	return checkUID(p.FromUID)
}

// recordEnded keeps a marker for a payment request this node never held, so
// a later request for that exact transaction is refused as already settled
// when sent by the reporter or carrying the reporter's signature.
func recordEnded(store *Store, rec *WalletRecord, txid string, expired bool, fromUID, fromNick string) {
	status := ProposalAborted
	if expired {
		status = ProposalExpired
	}
	now := time.Now().Unix()
	nowNano := time.Now().UnixNano()
	if err := store.UpdateWallet(rec.TempID, func(r *WalletRecord) error {
		if r.Proposals == nil {
			r.Proposals = make(map[string]*Proposal)
		}
		if existing, ok := r.Proposals[txid]; ok {
			if !endedMarker(existing) {
				return fmt.Errorf("already known")
			}
			if _, dup := markerTimestamp(existing, fromUID); dup {
				return fmt.Errorf("already known")
			}
			evictPeerEndedMarkers(r, fromUID)
			ensureMarkerReporters(existing)
			existing.EndedBy[fromUID] = nowNano
			if expired {
				existing.Status = ProposalExpired
			}
			existing.UpdatedAt = now
			return nil
		}
		evictPeerEndedMarkers(r, fromUID)
		r.Proposals[txid] = &Proposal{
			TxID: txid, Role: RoleCosigner, Status: status, NoticeOnly: true,
			FromUID: fromUID, FromNick: fromNick,
			EndedBy:   map[string]int64{fromUID: nowNano},
			Reason:    "ended, as " + fromNick + " reported",
			CreatedAt: now, UpdatedAt: now,
		}
		return nil
	}); err != nil {
		return
	}
	msigLog.Infof("payment request %s for %q ended, as %s reported", txid[:12], rec.Label, fromNick)
}

// endedMarker reports a record kept only so an ended request is never signed.
func endedMarker(p *Proposal) bool {
	return p.NoticeOnly && (p.Status == ProposalAborted || p.Status == ProposalExpired)
}

// inboundSignReq records an incoming payment request after verifying it
// end to end against local state. Anything that fails verification is
// auto-declined with the reason, so the proposer's relay advances at once
// instead of waiting out the deadline.
func inboundSignReq(ctx context.Context, store *Store, rec *WalletRecord, msg *Message, fromUID, fromNick string, now time.Time, answerBy int64) {
	autoDecline := func(reason string) {
		msigLog.Warnf("declining payment request %s for %q: %s", msg.TxID[:12], rec.Label, reason)
		if err := sendFrame(store, fromUID, &Message{
			Type: TypeSigDecline, WalletID: rec.Address, TxID: msg.TxID, Reason: reason,
		}, ""); err != nil {
			msigLog.Error(err)
		}
	}
	if rec.Status != StatusActive {
		autoDecline("the shared wallet is not active on this node")
		return
	}
	tx, err := DecodeTxHex(msg.RawTx)
	if err != nil {
		autoDecline("the transaction could not be decoded")
		return
	}
	if tx.TxHash().String() != msg.TxID {
		autoDecline("the transaction does not match its stated id")
		return
	}
	if err := checkPaymentShape(tx); err != nil {
		autoDecline(err.Error())
		return
	}
	// A payment this node already knows is never rewritten by a request for
	// it. The relay asks each cosigner once, so a second request for a txid
	// already held is either a member replaying the frame or our own request
	// coming back, and taking it would hand the payment's identity - who is
	// relaying it, who to answer, and the queue itself - to whoever sent it.
	if _, known, ok := store.Proposal(rec.TempID, msg.TxID); ok {
		if endedMarker(known) {
			if markerBlocksRequest(rec, known, fromUID, nil) {
				autoDecline("this payment was already settled here")
				return
			}
		} else {
			// One this node already settled is answered at once, so the
			// proposer's relay moves on instead of waiting out the window.
			if known.Terminal() {
				autoDecline("this payment was already settled here")
				return
			}
			msigLog.Warnf("payment request %s for %q is already known; leaving it as it stands", msg.TxID[:12], rec.Label)
			return
		}
	}
	// Refuse anything spending outputs a local proposal already claims.
	for _, in := range tx.TxIn {
		key := fmt.Sprintf("%s:%d", in.PreviousOutPoint.Hash.String(), in.PreviousOutPoint.Index)
		if lockedInputs(rec, msg.TxID)[key] {
			autoDecline("those funds are already committed to another payment here")
			return
		}
	}

	// Catch up on the wallet's own usage first, so the change window here
	// is the one the proposer picked its change address from.
	if utxos, uerr := listWindowUTXOs(ctx, store, rec); uerr == nil {
		observeUsage(ctx, store, rec, utxos)
		if fresh, ok := store.Wallet(rec.TempID); ok {
			rec = fresh
		}
	}
	inputs, outputs, fee, err := describeTx(ctx, store, rec, tx)
	if err != nil {
		// The request may spend indices this node has not imported or
		// scanned yet (a peer ran ahead within the gap window). Top the
		// window up, schedule the bounded rescan and retry once before
		// burning the hop with a decline.
		if imp, ierr := ensureWindowImported(ctx, store, rec.TempID); ierr == nil && imp {
			from := rec.CreatedHeight - 1
			if from < 0 {
				from = 0
			}
			requestRescan(store, rec.TempID, from)
			if fresh, ok := store.Wallet(rec.TempID); ok {
				rec = fresh
			}
			inputs, outputs, fee, err = describeTx(ctx, store, rec, tx)
		}
	}
	if err != nil {
		autoDecline(err.Error())
		return
	}
	resolve, err := resolverForInputs(rec, inputs)
	if err != nil {
		autoDecline("this payment spends addresses outside the wallet's ladder")
		return
	}
	signers, err := VerifyProposalUpdateHD(tx, msg.TxID, resolve)
	if err != nil {
		autoDecline("the transaction carries signatures this wallet cannot verify")
		return
	}
	if len(signers) == 0 {
		autoDecline("the payment request carries no valid signatures")
		return
	}
	if len(signers) >= rec.M {
		autoDecline("the payment request already carries enough signatures")
		return
	}
	peer := rec.peerByUID(fromUID)
	if peer == nil || peer.Xpub == "" || !signers[peer.Xpub] {
		autoDecline("the payment request is not signed by its sender")
		return
	}
	if curRec, known, ok := store.Proposal(rec.TempID, msg.TxID); ok && endedMarker(known) && markerBlocksRequest(curRec, known, fromUID, signers) {
		autoDecline("this payment was already settled here")
		return
	}
	prop := &Proposal{
		TxID: msg.TxID, Role: RoleCosigner, Status: ProposalIncoming,
		RawTx: msg.RawTx, SigCount: len(signers), SignedBy: signers,
		Inputs: inputs, Outputs: outputs, FeeAtoms: fee,
		Note: msg.Note, FromUID: fromUID, FromNick: fromNick, AnswerBy: answerBy,
		ExpiryHeight: msg.Expiry,
	}
	if err := verifyAgainstWallet(ctx, store, rec, tx, prop); err != nil {
		autoDecline(err.Error())
		return
	}
	settled := false
	err = store.UpdateProposal(rec.TempID, msg.TxID, true, func(r *WalletRecord, p *Proposal) error {
		// Only a proposal this call just minted (or an unverified endedMarker
		// from a peer who did not sign tx) may be written here.
		if endedMarker(p) {
			if markerBlocksRequest(r, p, fromUID, signers) {
				settled = true
				return fmt.Errorf("already settled")
			}
		} else if p.Role != "" {
			return fmt.Errorf("already known")
		}
		*p = *prop
		p.CreatedAt = now.Unix()
		return nil
	})
	if err != nil {
		if settled {
			autoDecline("this payment was already settled here")
		}
		return
	}
	msigLog.Infof("payment request %s received for %q from %s", msg.TxID[:12], rec.Label, fromNick)
	paymentAlert(rec, msg.TxID, alertPaymentRequest, ProposalIncoming,
		fmt.Sprintf("%s asks you to approve a payment of %s.", fromNick, paymentPhrase(rec, prop)))
}

// describeTx renders a transaction into the reviewable shape, resolving
// input values from this node's own UTXO view across the ladder window.
// An output is labeled change only when it is a plain script-hash output
// paying a derived internal-branch address this node can verify; the
// proposer's word is never taken.
func describeTx(ctx context.Context, store *Store, rec *WalletRecord, tx *wire.MsgTx) ([]ProposalInput, []ProposalOutput, int64, error) {
	utxos, err := listWindowUTXOs(ctx, store, rec)
	if err != nil {
		return nil, nil, 0, fmt.Errorf("the wallet could not list the shared funds")
	}
	byOutpoint := make(map[string]UTXO, len(utxos))
	for _, u := range utxos {
		byOutpoint[outpointKey(u.TxID, u.Vout, u.Tree)] = u
	}
	var totalIn int64
	inputs := make([]ProposalInput, 0, len(tx.TxIn))
	for _, in := range tx.TxIn {
		op := in.PreviousOutPoint
		u, ok := byOutpoint[outpointKey(op.Hash.String(), op.Index, op.Tree)]
		if !ok {
			return nil, nil, 0, fmt.Errorf("this payment spends funds that are no longer available")
		}
		inputs = append(inputs, ProposalInput{TxID: u.TxID, Vout: u.Vout, Tree: u.Tree, Atoms: u.Atoms, Address: u.Address})
		totalIn += u.Atoms
	}
	params, err := paramsForNetwork(rec.Network)
	if err != nil {
		return nil, nil, 0, err
	}
	view, err := ladderFor(rec)
	if err != nil {
		return nil, nil, 0, err
	}
	var totalOut int64
	outputs := make([]ProposalOutput, 0, len(tx.TxOut))
	for _, out := range tx.TxOut {
		totalOut += out.Value
		entry := ProposalOutput{Atoms: out.Value}
		class, addrs := stdscript.ExtractAddrs(out.Version, out.PkScript, params)
		if len(addrs) > 0 {
			entry.Address = addrs[0].String()
			if e, ok := view.byAddr[entry.Address]; ok && class == stdscript.STScriptHash && e.Branch == BranchInternal {
				entry.IsChange = true
			}
		}
		outputs = append(outputs, entry)
	}
	return inputs, outputs, totalIn - totalOut, nil
}

func inboundSig(store *Store, rec *WalletRecord, msg *Message, fromUID string) {
	_, prop, ok := store.Proposal(rec.TempID, msg.TxID)
	if !ok || prop.Role != RoleInitiator || prop.Terminal() {
		return
	}
	tx, err := DecodeTxHex(msg.RawTx)
	if err != nil {
		msigLog.Warnf("signature frame for %s could not be decoded", msg.TxID[:12])
		return
	}
	resolve, err := resolverForInputs(rec, prop.Inputs)
	if err != nil {
		msigLog.Error(err)
		return
	}
	signers, err := VerifyProposalUpdateHD(tx, msg.TxID, resolve)
	if err != nil {
		msigLog.Warnf("rejecting returned transaction for %s: %v", msg.TxID[:12], err)
		return
	}
	if (prop.Status == ProposalInvalid && len(signers) < rec.M) || (prop.Status != ProposalInvalid && len(signers) <= prop.SigCount) {
		msigLog.Warnf("returned transaction for %s adds no signature", msg.TxID[:12])
		return
	}
	err = store.UpdateProposal(rec.TempID, msg.TxID, false, func(r *WalletRecord, p *Proposal) error {
		if r.peerByUID(fromUID) == nil || r.RosterDigest != rec.RosterDigest || r.M != rec.M || r.Network != rec.Network || p.Role != RoleInitiator || p.Terminal() || p.RawTx != prop.RawTx || (p.Status == ProposalInvalid && len(signers) < rec.M) || (p.Status != ProposalInvalid && len(signers) <= p.SigCount) {
			return fmt.Errorf("stale signature")
		}
		if p.Status == ProposalInvalid {
			p.Status, p.Reason = ProposalCollecting, ""
		}
		p.RawTx = msg.RawTx
		p.SigCount = len(signers)
		p.SignedBy = signers
		for _, h := range p.Queue {
			if h.UID == fromUID && h.State == HopSent {
				h.State = HopSigned
			}
		}
		return nil
	})
	if err != nil {
		return
	}
	advanceProposal(store, rec.TempID, msg.TxID)
}

func inboundSigDecline(store *Store, rec *WalletRecord, msg *Message, fromUID, fromNick string) {
	_, prop, ok := store.Proposal(rec.TempID, msg.TxID)
	if !ok || prop.Role != RoleInitiator || prop.Terminal() {
		return
	}
	err := store.UpdateProposal(rec.TempID, msg.TxID, false, func(_ *WalletRecord, p *Proposal) error {
		matched := false
		for _, h := range p.Queue {
			if h.UID == fromUID && h.State == HopSent {
				h.State = HopDeclined
				h.Reason = msg.Reason
				matched = true
			}
		}
		if !matched {
			return fmt.Errorf("no active hop for %s", fromUID)
		}
		return nil
	})
	if err != nil {
		return
	}
	msigLog.Infof("%s declined payment %s", fromNick, msg.TxID[:12])
	advanceProposal(store, rec.TempID, msg.TxID)
}

// sweepProposals expires hops whose deadline passed and retires
// proposals whose inputs were spent elsewhere. Runs for every store on
// the periodic sweep; chain checks need the active wallet.
// timeoutHops moves this node's own payments past every cosigner whose
// answer window has closed, asking the next one. Hops of another wallet's
// payments neither time out nor move on: the next cosigner could only be
// asked under the wrong identity.
func timeoutHops(store *Store) {
	if store.WalletName() != activeWalletSeam() {
		return
	}
	now := time.Now().Unix()
	for _, rec := range store.Wallets() {
		for txid, prop := range rec.Proposals {
			if prop.Role != RoleInitiator || prop.Status != ProposalCollecting {
				continue
			}
			hasExpired := false
			for _, h := range prop.Queue {
				if h.State == HopSent && h.Deadline > 0 && h.Deadline < now {
					hasExpired = true
					break
				}
			}
			if !hasExpired {
				continue
			}
			timedOut := false
			if err := store.UpdateProposal(rec.TempID, txid, false, func(_ *WalletRecord, p *Proposal) error {
				for _, h := range p.Queue {
					if h.State == HopSent && h.Deadline > 0 && h.Deadline < now {
						h.State = HopTimeout
						timedOut = true
					}
				}
				return nil
			}); err != nil {
				continue
			}
			if timedOut {
				msigLog.Warnf("payment %s timed out at a cosigner; moving on", txid[:12])
				advanceProposal(store, rec.TempID, txid)
			}
		}
	}
}

func sweepProposals(ctx context.Context, store *Store) {
	sweepBroadcastHints(ctx, store, time.Now())
	timeoutHops(store)
	for _, rec := range store.Wallets() {
		for txid, prop := range rec.Proposals {
			if prop.Status == ProposalReady && store.WalletName() == activeWalletSeam() {
				_ = broadcastProposal(store, rec.TempID, txid)
			}
		}
		if store.WalletName() == activeWalletSeam() && rec.Status == StatusActive && rec.HD {
			utxos, err := listWindowUTXOs(ctx, store, rec)
			if err != nil {
				continue
			}
			// Chain observation drives the cursors: usage a peer caused
			// advances the windows and, when it outran this node's
			// imports, schedules the bounded rescan.
			observeUsage(ctx, store, rec, utxos)
			reconcileSpent(ctx, store, rec, utxos)
		}
	}
}

// reconcileSpent marks proposals whose inputs have left the UTXO set:
// the wallet's own broadcast becomes confirmed, anything else superseded.
func reconcileSpent(ctx context.Context, store *Store, rec *WalletRecord, utxos []UTXO) {
	var live bool
	for _, p := range rec.Proposals {
		if p.Live() {
			live = true
		}
	}
	if !live {
		return
	}
	tip, tipErr := tipHeightSeam(ctx)
	unspent := make(map[string]bool, len(utxos))
	for _, u := range utxos {
		unspent[fmt.Sprintf("%s:%d", u.TxID, u.Vout)] = true
	}
	// setStatus reports the status it replaced, empty when the write failed.
	setStatus := func(txid, status, reason string) string {
		var was string
		if err := store.UpdateProposal(rec.TempID, txid, false, func(_ *WalletRecord, p *Proposal) error {
			was = p.Status
			p.Status = status
			p.Reason = reason
			return nil
		}); err != nil {
			return ""
		}
		msigLog.Infof("payment %s is now %s", txid[:12], status)
		return was
	}
	for txid, prop := range rec.Proposals {
		if !prop.Live() {
			continue
		}
		// The wallet's own view of the proposal's transaction decides the
		// outcome. This also settles records that carry no inputs of
		// their own (broadcast notices for payments this member was never
		// asked to sign) and cosigner records whose notice never arrived.
		conf, seen, lookErr := txLookupSeam(ctx, txid)
		if lookErr == nil && seen && conf > 0 {
			sentAlert(rec, prop, setStatus(txid, ProposalConfirmed, ""))
			continue
		}
		// Past its deadline a request that has not gone out lets its funds
		// go, and a request carrying this node's signature is announced as
		// ended, since its transaction carries no expiry of its own.
		if tipErr == nil && prop.Status != ProposalBroadcast && !(lookErr == nil && seen) && requestExpired(prop, tip+1) {
			announce := prop.Role == RoleInitiator || prop.Status == ProposalSigned
			if setStatus(txid, ProposalExpired, "the payment request expired unmined") != "" {
				expiredAlert(rec, prop)
				if announce {
					announceEnded(store, rec, txid, EndedExpired)
				}
			}
			continue
		}
		gone := false
		for _, in := range prop.Inputs {
			if !unspent[fmt.Sprintf("%s:%d", in.TxID, in.Vout)] {
				gone = true
			}
		}
		if !gone || lookErr != nil {
			// Nothing spent yet, or the spender cannot be attributed
			// right now; the next sweep retries.
			continue
		}
		if seen {
			// The proposal's own transaction spent the inputs and is
			// still unmined. Seeing it locally also retires any
			// "reported but not yet seen" caveat a broadcast notice
			// left behind.
			if prop.Status != ProposalBroadcast || prop.Reason != "" {
				sentAlert(rec, prop, setStatus(txid, ProposalBroadcast, ""))
			}
			continue
		}
		if setStatus(txid, ProposalSuperseded, "another payment spent these funds first") != "" && prop.Role == RoleInitiator {
			paymentAlert(rec, txid, alertPaymentFailed, ProposalSuperseded,
				fmt.Sprintf("The payment of %s failed: another payment spent its funds first.", paymentPhrase(rec, prop)))
		}
	}
}
