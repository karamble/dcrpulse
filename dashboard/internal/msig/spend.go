// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package msig

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"time"

	"decred.org/dcrwallet/v5/wallet/txrules"
	"github.com/decred/dcrd/chaincfg/v3"
	"github.com/decred/dcrd/dcrutil/v4"
	"github.com/decred/dcrd/txscript/v4/stdaddr"
	"github.com/decred/dcrd/wire"

	"dcrpulse/internal/services"
	"dcrpulse/internal/utils"
)

// Spend seams, mirroring the handshake ones so the relay is testable
// without a wallet.
var (
	signSeam = func(ctx context.Context, rawTxHex string, prevInputs []services.MsigPrevInput, account uint32, passphrase []byte) (string, error) {
		return services.SignMsigTransaction(ctx, rawTxHex, prevInputs, account, passphrase)
	}
	broadcastSeam = func(ctx context.Context, signedTx []byte) (string, error) {
		return services.BroadcastSignedTransaction(ctx, signedTx)
	}
	txLookupSeam = func(ctx context.Context, txid string) (int64, bool, error) {
		return services.MsigTxConfirmations(ctx, txid)
	}
)

const (
	// DefaultHopTTL bounds how long one cosigner may sit on a request
	// before the relay moves to the next.
	DefaultHopTTL = 6 * time.Hour
	minHopTTL     = 15 * time.Minute
	// maxHopTTL leaves a request, which lives RequestExpiryBlocks (about 24
	// hours), time to reach the next cosigners before it expires.
	maxHopTTL = 6 * time.Hour

	// maxFeeRateMultiple caps how far above the relay floor a proposal's
	// fee may sit before a cosigner refuses to sign it.
	maxFeeRateMultiple = 10
)

// prevInputsFor builds the explicit prevout list handed to
// signrawtransaction, one pkScript per input from its own ladder
// address. The redeem script is deliberately absent: dcrwallet ignores
// it unless raw private keys are passed and always resolves scripts from
// its own store, which is why every ladder script must be imported.
func prevInputsFor(rec *WalletRecord, inputs []ProposalInput) ([]services.MsigPrevInput, error) {
	params, err := paramsForNetwork(rec.Network)
	if err != nil {
		return nil, err
	}
	out := make([]services.MsigPrevInput, 0, len(inputs))
	for _, in := range inputs {
		addr, err := stdaddr.DecodeAddress(in.Address, params)
		if err != nil {
			return nil, fmt.Errorf("input %s:%d address: %v", in.TxID, in.Vout, err)
		}
		_, pkScript := addr.PaymentScript()
		out = append(out, services.MsigPrevInput{
			TxID: in.TxID, Vout: in.Vout, Tree: in.Tree, ScriptPubKey: hex.EncodeToString(pkScript),
		})
	}
	return out, nil
}

// lockedInputs returns the outpoints claimed by live proposals, so two
// local proposals can never fight over the same UTXO.
func lockedInputs(rec *WalletRecord, exceptTxID string) map[string]bool {
	locked := make(map[string]bool)
	for txid, p := range rec.Proposals {
		if txid == exceptTxID || !p.Live() {
			continue
		}
		for _, in := range p.Inputs {
			locked[fmt.Sprintf("%s:%d", in.TxID, in.Vout)] = true
		}
	}
	return locked
}

func requireActive(store *Store, rec *WalletRecord) error {
	if rec.Status != StatusActive {
		return fmt.Errorf("shared wallet %q is not active yet", rec.Label)
	}
	if store.WalletName() != activeWalletSeam() {
		return fmt.Errorf("this shared wallet belongs to wallet %q; switch to it first", store.WalletName())
	}
	return nil
}

// checkRecipients refuses a payment without a recipient, and a send-all
// to more than one.
func checkRecipients(recipients []Recipient, sendAll bool) error {
	if len(recipients) == 0 {
		return fmt.Errorf("no recipients")
	}
	if sendAll && len(recipients) != 1 {
		return utils.ErrSendAllSingleRecipient
	}
	return nil
}

// spendPlan is a payment's inputs, recipients and change address, picked
// from this node's view of the shared funds but not yet built.
type spendPlan struct {
	rec         *WalletRecord
	params      *chaincfg.Params
	selected    []UTXO
	recipients  []Recipient
	changeIndex uint32
	changeAddr  string
	sizeScript  []byte
	tip         int64
}

// planSpend picks a payment's inputs and change address. With importChange
// the change rung is imported first, as a payment about to be signed needs;
// without it the wallet and the store are left exactly as they are.
func planSpend(ctx context.Context, store *Store, rec *WalletRecord, recipients []Recipient, sendAll, importChange bool) (*spendPlan, error) {
	if !rec.HD || rec.OwnHD == nil {
		return nil, fmt.Errorf("this shared wallet predates the HD ladder; recreate it")
	}
	params, err := paramsForNetwork(rec.Network)
	if err != nil {
		return nil, err
	}
	all, err := listWindowUTXOs(ctx, store, rec)
	if err != nil {
		return nil, err
	}
	locked := lockedInputs(rec, "")
	avail := make([]UTXO, 0, len(all))
	for _, u := range all {
		if !locked[fmt.Sprintf("%s:%d", u.TxID, u.Vout)] {
			avail = append(avail, u)
		}
	}
	if len(avail) == 0 {
		return nil, fmt.Errorf("no spendable funds: every output is claimed by another proposal")
	}
	var selected []UTXO
	if sendAll {
		if len(avail) > MaxInputs {
			return nil, fmt.Errorf("send all would require more than %d inputs", MaxInputs)
		}
		var sum int64
		for _, u := range avail {
			sum += u.Atoms
		}
		_, recScript, err := paymentScript(recipients[0].Address, params)
		if err != nil {
			return nil, err
		}
		size := EstimateSpendSize(len(avail), []int{len(recScript)}, 0, rec.M, rec.N)
		fee := int64(txrules.FeeForSerializeSize(txrules.DefaultRelayFeePerKb, size))
		if sum <= fee {
			return nil, fmt.Errorf("spendable balance %v does not cover the %v fee",
				dcrutil.Amount(sum), dcrutil.Amount(fee))
		}
		recipients[0].Atoms = sum - fee
		selected = avail
	} else {
		var target int64
		outputSizes := make([]int, 0, len(recipients))
		for _, r := range recipients {
			target += r.Atoms
			_, script, err := paymentScript(r.Address, params)
			if err != nil {
				return nil, err
			}
			outputSizes = append(outputSizes, len(script))
		}
		// The fresh change address is the same P2SH size as the shared one.
		_, changeScript, err := paymentScript(rec.Address, params)
		if err != nil {
			return nil, err
		}
		selected, err = SelectUTXOs(avail, target, outputSizes, len(changeScript), rec.M, rec.N, 0)
		if err != nil {
			return nil, err
		}
	}
	// Change pays an internal index inside the window every member watches.
	// It is only reserved once the signed proposal is stored, so a payment
	// that fails before that uses nothing up. A sendAll sweep has no change.
	changeAddr := rec.Address
	var changeIndex uint32
	if !sendAll {
		if importChange {
			changeIndex, changeAddr, err = peekChangeIndex(ctx, store, rec)
		} else {
			changeIndex, changeAddr, err = changeAddressOf(store, rec)
		}
		if err != nil {
			return nil, err
		}
	}
	sizeScript, _, err := ScriptAt(rec.M, rec.Xpubs, BranchExternal, 0, params)
	if err != nil {
		return nil, err
	}
	tip, err := tipHeightSeam(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the chain tip: %v", err)
	}
	return &spendPlan{
		rec: rec, params: params, selected: selected, recipients: recipients,
		changeIndex: changeIndex, changeAddr: changeAddr, sizeScript: sizeScript, tip: tip,
	}, nil
}

// build makes the planned payment's transaction, with nonce as the first
// input's sequence number.
func (p *spendPlan) build(nonce uint32) (*wire.MsgTx, int64, int64, error) {
	return BuildSpend(BuildSpendParams{
		UTXOs: p.selected, Recipients: p.recipients, ChangeAddress: p.changeAddr,
		RedeemScript: p.sizeScript, ChainParams: p.params, Nonce: nonce,
	})
}

// newNonce returns a random, non-zero sequence number for a payment.
func newNonce() (uint32, error) {
	var b [4]byte
	for {
		if _, err := rand.Read(b[:]); err != nil {
			return 0, err
		}
		if n := binary.LittleEndian.Uint32(b[:]); n != 0 {
			return n, nil
		}
	}
}

// finish checks a built payment the way a cosigner will, so nothing goes out
// that a cosigner refuses, and lists what it spends and pays.
func (p *spendPlan) finish(tx *wire.MsgTx, change int64) ([]ProposalInput, []ProposalOutput, error) {
	var totalIn int64
	for _, u := range p.selected {
		totalIn += u.Atoms
	}
	if err := checkPlainPayment(tx, totalIn, p.rec.M, len(p.sizeScript)); err != nil {
		return nil, nil, err
	}
	inputs := make([]ProposalInput, 0, len(p.selected))
	for _, u := range p.selected {
		inputs = append(inputs, ProposalInput{TxID: u.TxID, Vout: u.Vout, Tree: u.Tree, Atoms: u.Atoms, Address: u.Address})
	}
	outputs := make([]ProposalOutput, 0, len(p.recipients)+1)
	for _, r := range p.recipients {
		outputs = append(outputs, ProposalOutput{Address: r.Address, Atoms: r.Atoms})
	}
	if change > 0 {
		outputs = append(outputs, ProposalOutput{Address: p.changeAddr, Atoms: change, IsChange: true})
	}
	return inputs, outputs, nil
}

// SpendPreview is a payment as it would be built now: what it spends, what
// it pays, its fee, and the total that leaves the shared funds.
type SpendPreview struct {
	Inputs     []ProposalInput  `json:"inputs"`
	Outputs    []ProposalOutput `json:"outputs"`
	FeeAtoms   int64            `json:"feeAtoms"`
	TotalAtoms int64            `json:"totalAtoms"`
}

// PreviewSpend builds a payment the way ProposeSpend would, so its fee can
// be shown before the passphrase. Nothing is signed, stored or reserved.
func PreviewSpend(ctx context.Context, walletID string, recipients []Recipient, sendAll bool) (*SpendPreview, error) {
	network, err := networkSeam(ctx)
	if err != nil {
		return nil, err
	}
	store, rec := manager(network).Route(walletID, nil)
	if rec == nil {
		return nil, fmt.Errorf("unknown shared wallet %s", walletID)
	}
	if err := requireActive(store, rec); err != nil {
		return nil, err
	}
	if err := checkRecipients(recipients, sendAll); err != nil {
		return nil, err
	}
	plan, err := planSpend(ctx, store, rec, recipients, sendAll, false)
	if err != nil {
		return nil, err
	}
	tx, fee, change, err := plan.build(0)
	if err != nil {
		return nil, err
	}
	inputs, outputs, err := plan.finish(tx, change)
	if err != nil {
		return nil, err
	}
	total := fee + payoutAtoms(outputs)
	return &SpendPreview{Inputs: inputs, Outputs: outputs, FeeAtoms: fee, TotalAtoms: total}, nil
}

// ProposeSpend builds, self-signs and dispatches a spend from a shared
// wallet. The queue lists the cosigners asked to sign, in order; it must
// hold at least m-1 entries. With sendAll the whole spendable balance
// sweeps to a single recipient: the amount is computed here as the input
// sum minus the fee and any amount in the request is ignored. Change
// pays a fresh internal ladder index; the dedicated account signs.
func ProposeSpend(ctx context.Context, walletID string, recipients []Recipient, sendAll bool, queueUIDs []string, note string, hopTTL time.Duration, passphrase []byte) (*Proposal, error) {
	return ProposeSpendChecked(ctx, walletID, recipients, sendAll, queueUIDs, note, hopTTL, 0, 0, passphrase)
}

// ProposeSpendChecked builds, self-signs and dispatches a shared-wallet spend
// while enforcing non-zero previewed totalAtoms and feeAtoms bounds before
// invoking signSeam so UTXO or lock shifts cannot silently alter what is signed.
func ProposeSpendChecked(ctx context.Context, walletID string, recipients []Recipient, sendAll bool, queueUIDs []string, note string, hopTTL time.Duration, expectedTotalAtoms, expectedFeeAtoms int64, passphrase []byte) (*Proposal, error) {
	defer utils.Zero(passphrase)
	if expectedTotalAtoms < 0 || expectedFeeAtoms < 0 {
		return nil, fmt.Errorf("invalid preview totals")
	}
	network, err := networkSeam(ctx)
	if err != nil {
		return nil, err
	}
	store, rec := manager(network).Route(walletID, nil)
	if rec == nil {
		return nil, fmt.Errorf("unknown shared wallet %s", walletID)
	}
	if err := requireActive(store, rec); err != nil {
		return nil, err
	}
	if err := checkRecipients(recipients, sendAll); err != nil {
		return nil, err
	}
	if len(note) > MaxNoteLen {
		return nil, fmt.Errorf("note exceeds %d characters", MaxNoteLen)
	}
	if rec.ManualTransport() {
		// The human ferries the request; deadlines would only re-route
		// behind their back.
		hopTTL = 0
	} else {
		if hopTTL == 0 {
			hopTTL = DefaultHopTTL
		}
		if hopTTL < minHopTTL || hopTTL > maxHopTTL {
			return nil, fmt.Errorf("signing window must be between 15 minutes and 6 hours")
		}
	}
	if len(queueUIDs) < rec.M-1 {
		return nil, fmt.Errorf("pick at least %d cosigner(s) to reach %d signatures", rec.M-1, rec.M)
	}
	queue := make([]*QueueHop, 0, len(queueUIDs))
	seen := make(map[string]bool)
	for _, uid := range queueUIDs {
		p := rec.peerByUID(uid)
		if p == nil {
			return nil, fmt.Errorf("unknown cosigner in the signing queue")
		}
		if seen[uid] {
			return nil, fmt.Errorf("duplicate cosigner in the signing queue")
		}
		seen[uid] = true
		queue = append(queue, &QueueHop{UID: uid, Nick: p.Nick, State: HopPending})
	}

	plan, err := planSpend(ctx, store, rec, recipients, sendAll, true)
	if err != nil {
		return nil, err
	}
	// A random nonce gives every request its own transaction, so a payment
	// identical to one that ended here never reuses that txid or the
	// approvals given on it.
	var (
		tx          *wire.MsgTx
		fee, change int64
		txid        string
	)
	for try := 0; ; try++ {
		if try == 3 {
			return nil, fmt.Errorf("could not give this payment its own transaction id; try again")
		}
		nonce, err := newNonce()
		if err != nil {
			return nil, err
		}
		tx, fee, change, err = plan.build(nonce)
		if err != nil {
			return nil, err
		}
		txid = tx.TxHash().String()
		if _, _, known := store.Proposal(rec.TempID, txid); !known {
			break
		}
	}
	inputs, outputs, err := plan.finish(tx, change)
	if err != nil {
		return nil, err
	}
	totalAtoms := fee + payoutAtoms(outputs)
	if (expectedFeeAtoms > 0 && fee != expectedFeeAtoms) || (expectedTotalAtoms > 0 && totalAtoms != expectedTotalAtoms) {
		return nil, fmt.Errorf("spendable funds or network fee changed since preview (now %v total, %v fee); review the updated amount and sign again",
			dcrutil.Amount(totalAtoms), dcrutil.Amount(fee))
	}
	rawBytes, err := tx.Bytes()
	if err != nil {
		return nil, err
	}

	prevs, err := prevInputsFor(rec, inputs)
	if err != nil {
		return nil, err
	}
	signedHex, err := signSeam(ctx, hex.EncodeToString(rawBytes), prevs, rec.OwnHD.Account, passphrase)
	if err != nil {
		return nil, err
	}
	signedTx, err := DecodeTxHex(signedHex)
	if err != nil {
		return nil, err
	}
	resolve, err := resolverForInputs(rec, inputs)
	if err != nil {
		return nil, err
	}
	signers, err := VerifyProposalUpdateHD(signedTx, txid, resolve)
	if err != nil {
		return nil, fmt.Errorf("local signing produced an unusable transaction: %v", err)
	}
	if len(signers) == 0 {
		return nil, fmt.Errorf("the wallet added no signature; is this account's key part of the roster?")
	}

	err = store.UpdateProposal(rec.TempID, txid, true, func(r *WalletRecord, p *Proposal) error {
		if change > 0 {
			if c := cursorFor(r, BranchInternal); c.Next <= plan.changeIndex {
				c.Next = plan.changeIndex + 1
			}
		}
		p.Role = RoleInitiator
		p.Status = ProposalCollecting
		p.RawTx = signedHex
		p.SigCount = len(signers)
		p.SignedBy = signers
		p.Inputs = inputs
		p.Outputs = outputs
		p.FeeAtoms = fee
		p.Note = note
		p.Queue = queue
		p.HopTTLSecs = int64(hopTTL / time.Second)
		p.ExpiryHeight = plan.tip + RequestExpiryBlocks
		return nil
	})
	if err != nil {
		return nil, err
	}
	advanceProposal(store, rec.TempID, txid)
	_, prop, _ := store.Proposal(rec.TempID, txid)
	return prop, nil
}

// advanceProposal sends the request to the next pending cosigner, or
// broadcasts once the threshold is met. Called after every signature.
func advanceProposal(store *Store, walletID, txid string) {
	rec, prop, ok := store.Proposal(walletID, txid)
	if !ok || prop.Role != RoleInitiator || prop.Terminal() || prop.Status == ProposalInvalid {
		return
	}
	if prop.SigCount >= rec.M {
		_ = broadcastProposal(store, walletID, txid)
		return
	}
	for _, h := range prop.Queue {
		if h.State == HopSent {
			return
		}
	}
	var next *QueueHop
	for _, h := range prop.Queue {
		if h.State == HopPending {
			next = h
			break
		}
	}
	if next == nil {
		if err := store.UpdateProposal(walletID, txid, false, func(_ *WalletRecord, p *Proposal) error {
			p.Status = ProposalFailed
			p.Reason = "no cosigner left to ask"
			return nil
		}); err != nil {
			msigLog.Error(err)
			return
		}
		msigLog.Warnf("proposal %s ran out of cosigners", txid[:12])
		paymentAlert(rec, txid, alertPaymentFailed, ProposalFailed,
			fmt.Sprintf("The payment of %s failed: no cosigner is left to approve it.", paymentPhrase(rec, prop)))
		sendWithdrawals(store, walletID, txid, "no cosigner left to ask")
		return
	}
	mid, err := NewID()
	if err != nil {
		msigLog.Error(err)
		return
	}
	// A manual request carries the long hand-carried lifetime and no hop
	// deadline: the human is the relay, nothing re-routes behind them.
	manual := rec.ManualTransport()
	expiry := time.Now().Add(ManualTTL)
	var hopDeadline int64
	if !manual {
		ttl := time.Duration(prop.HopTTLSecs) * time.Second
		if ttl == 0 {
			ttl = DefaultHopTTL
		}
		expiry = time.Now().Add(ttl)
		hopDeadline = expiry.Unix()
	}
	deadline, _ := ProposalExpiryHeight(prop)
	msg := &Message{
		Type: TypeSignReq, WalletID: rec.Address, TxID: txid,
		RawTx: prop.RawTx, Note: prop.Note, SigsHave: prop.SigCount, Expiry: deadline,
	}
	payload, err := EncodeMessage(msg)
	if err != nil {
		msigLog.Error(err)
		return
	}
	body, err := Encode(payload, mid, expiry)
	if err != nil {
		msigLog.Error(err)
		return
	}
	err = store.UpdateProposal(walletID, txid, false, func(_ *WalletRecord, p *Proposal) error {
		for _, h := range p.Queue {
			if h.UID == next.UID && h.State == HopPending {
				h.State = HopSent
				h.SentMID = mid
				h.SentAt = time.Now().Unix()
				h.Deadline = hopDeadline
				return nil
			}
		}
		return fmt.Errorf("hop already advanced")
	})
	if err != nil {
		return
	}
	if err := store.AppendOutbox(&OutboxItem{
		MID: mid, ToUID: next.UID, Body: body, State: OutboxSending, Ts: time.Now().Unix(),
		Manual: manual, Type: TypeSignReq, RecID: rec.TempID, TxID: txid,
	}); err != nil {
		msigLog.Error(err)
		return
	}
	if manual {
		if fresh, ok := store.Wallet(rec.TempID); ok {
			notifyRecordChanged(fresh)
		}
		msigLog.Infof("proposal %s waiting for hand-over to %s (%d/%d signatures)", txid[:12], next.Nick, prop.SigCount, rec.M)
		return
	}
	deliverOutbox(store, mid, next.UID, body)
	msigLog.Infof("proposal %s sent to %s (%d/%d signatures)", txid[:12], next.Nick, prop.SigCount, rec.M)
}

func broadcastProposal(store *Store, walletID, txid string) error {
	rec, prop, ok := store.Proposal(walletID, txid)
	if !ok || prop.Terminal() || prop.Status == ProposalInvalid {
		return nil
	}
	// Recheck even persisted Ready records; old builds may have stored a
	// signature count for a stack that cannot execute. Never release inputs.
	tx, err := DecodeTxHex(prop.RawTx)
	var signers map[string]bool
	if err == nil {
		var resolve InputResolver
		resolve, err = resolverForInputs(rec, prop.Inputs)
		if err == nil {
			signers, err = VerifyProposalUpdateHD(tx, txid, resolve)
		}
		if err == nil && len(signers) < rec.M {
			err = fmt.Errorf("not enough verified participants")
		}
	}
	if err != nil {
		reason := "invalid signatures: " + err.Error()
		if store.UpdateProposal(walletID, txid, false, func(_ *WalletRecord, p *Proposal) error {
			if p.Terminal() || p.RawTx != prop.RawTx {
				return fmt.Errorf("stale validation")
			}
			p.Status, p.Reason = ProposalInvalid, reason
			return nil
		}) == nil {
			paymentAlert(rec, txid, alertPaymentFailed, ProposalInvalid,
				fmt.Sprintf("The payment of %s failed: its signatures do not check out.", paymentPhrase(rec, prop)))
		}
		return fmt.Errorf("%s", reason)
	}
	if err := store.UpdateProposal(walletID, txid, false, func(_ *WalletRecord, p *Proposal) error {
		if p.Terminal() || p.RawTx != prop.RawTx || p.Status == ProposalInvalid {
			return fmt.Errorf("stale broadcast")
		}
		p.Status = ProposalReady
		p.SigCount, p.SignedBy = len(signers), signers
		return nil
	}); err != nil {
		return nil
	}
	if store.WalletName() != activeWalletSeam() {
		return fmt.Errorf("this shared wallet belongs to wallet %q; switch to it first", store.WalletName())
	}
	raw, err := hex.DecodeString(prop.RawTx)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), walletCallTimeout)
	defer cancel()
	// The request's deadline is kept here, not in the transaction: past it
	// the payment is never sent and every member is told it ended.
	tip, err := tipHeightSeam(ctx)
	if err != nil {
		return fmt.Errorf("read the chain tip: %v", err)
	}
	if requestExpired(prop, tip+1) {
		if store.UpdateProposal(walletID, txid, false, func(_ *WalletRecord, p *Proposal) error {
			if p.Terminal() {
				return fmt.Errorf("already settled")
			}
			p.Status, p.Reason = ProposalExpired, "the payment request expired before it was sent"
			return nil
		}) == nil {
			expiredAlert(rec, prop)
			announceEnded(store, rec, txid, EndedExpired)
		}
		return fmt.Errorf("this payment request expired before it was sent")
	}
	sent, err := broadcastSeam(ctx, raw)
	if err != nil {
		msigLog.Warnf("broadcast of %s deferred: %v", txid[:12], err)
		_ = store.UpdateProposal(walletID, txid, false, func(_ *WalletRecord, p *Proposal) error {
			p.BroadcastError = err.Error()
			return nil
		})
		return fmt.Errorf("the network refused this payment: %v", err)
	}
	if err := store.UpdateProposal(walletID, txid, false, func(_ *WalletRecord, p *Proposal) error {
		p.Status = ProposalBroadcast
		p.BroadcastError = ""
		return nil
	}); err != nil {
		msigLog.Error(err)
	} else {
		paymentAlert(rec, txid, alertPaymentSent, ProposalBroadcast,
			fmt.Sprintf("The payment of %s was sent.", paymentPhrase(rec, prop)))
	}
	notice := &Message{Type: TypeBroadcast, WalletID: rec.Address, TxID: txid}
	for _, p := range rec.Peers {
		if err := sendFrame(store, p.UID, notice, ""); err != nil {
			msigLog.Warnf("broadcast notice: %v", err)
		}
	}
	msigLog.Infof("proposal %s broadcast as %s", txid[:12], sent)
	return nil
}

// RebroadcastProposal retries a fully signed proposal whose broadcast
// failed or whose wallet was inactive at the time.
func RebroadcastProposal(ctx context.Context, walletID, txid string) error {
	network, err := networkSeam(ctx)
	if err != nil {
		return err
	}
	store, rec := manager(network).Route(walletID, nil)
	if rec == nil {
		return fmt.Errorf("unknown shared wallet %s", walletID)
	}
	_, prop, ok := store.Proposal(rec.TempID, txid)
	if !ok {
		return fmt.Errorf("unknown proposal")
	}
	// A click can race the automatic broadcast; converging on an already
	// sent payment is success, not an error.
	if prop.Status == ProposalBroadcast || prop.Status == ProposalConfirmed {
		return nil
	}
	if prop.Status != ProposalReady {
		return fmt.Errorf("this payment is not waiting to be broadcast")
	}
	return broadcastProposal(store, rec.TempID, txid)
}

// AbortProposal cancels a proposal this wallet is collecting signatures
// for, releasing its inputs, and tells every cosigner that already holds
// the request that it is withdrawn.
func AbortProposal(ctx context.Context, walletID, txid string) error {
	network, err := networkSeam(ctx)
	if err != nil {
		return err
	}
	store, rec := manager(network).Route(walletID, nil)
	if rec == nil {
		return fmt.Errorf("unknown shared wallet %s", walletID)
	}
	if err := store.UpdateProposal(rec.TempID, txid, false, func(_ *WalletRecord, p *Proposal) error {
		if p.Status != ProposalCollecting && p.Status != ProposalReady && p.Status != ProposalInvalid {
			return fmt.Errorf("this payment can no longer be cancelled")
		}
		p.Status = ProposalAborted
		p.Reason = "cancelled locally"
		return nil
	}); err != nil {
		return err
	}
	sendWithdrawals(store, rec.TempID, txid, "cancelled by the proposer")
	return nil
}

// sendWithdrawals tells every member that this wallet withdrew its request,
// so copies stop holding the funds and nobody signs it later.
func sendWithdrawals(store *Store, walletID, txid, reason string) {
	rec, prop, ok := store.Proposal(walletID, txid)
	if !ok || prop.Role != RoleInitiator {
		return
	}
	announceEnded(store, rec, txid, reason)
}

// EndedExpired is the reason an ended-request notice carries for a request
// that reached its deadline.
const EndedExpired = "expired"

// announceEnded tells every other member that a payment request ended, so
// none of them signs that exact transaction later: the transaction carries
// no expiry, and approvals given on it stay valid until its coins move.
func announceEnded(store *Store, rec *WalletRecord, txid, reason string) {
	for _, p := range rec.Peers {
		if err := sendFrame(store, p.UID, &Message{
			Type: TypeAbort, WalletID: rec.Address, TxID: txid, Reason: reason,
		}, ""); err != nil {
			msigLog.Warnf("ended notice to %s: %v", p.Nick, err)
		}
	}
}

// SignIncomingProposal verifies an incoming request against local state,
// adds this wallet's signature and returns it to the proposer. The
// dedicated account signs after its branch indices are synced through
// the imported window.
func SignIncomingProposal(ctx context.Context, walletID, txid string, passphrase []byte) error {
	defer utils.Zero(passphrase)
	network, err := networkSeam(ctx)
	if err != nil {
		return err
	}
	store, rec := manager(network).Route(walletID, nil)
	if rec == nil {
		return fmt.Errorf("unknown shared wallet %s", walletID)
	}
	if err := requireActive(store, rec); err != nil {
		return err
	}
	if !rec.HD || rec.OwnHD == nil {
		return fmt.Errorf("this shared wallet predates the HD ladder; recreate it")
	}
	_, prop, ok := store.Proposal(rec.TempID, txid)
	if !ok {
		return fmt.Errorf("unknown payment request")
	}
	if prop.Status != ProposalIncoming {
		return fmt.Errorf("this payment request is no longer open")
	}
	tx, err := DecodeTxHex(prop.RawTx)
	if err != nil {
		return err
	}
	// Re-verify against live wallet state at signing time, not just at
	// arrival: funds may have moved while the request sat in the inbox.
	if err := verifyAgainstWallet(ctx, store, rec, tx, prop); err != nil {
		return err
	}
	// The wallet only signs for child keys its address manager has seen;
	// make sure the window (and so every input's index) is synced.
	if _, err := ensureWindowImported(ctx, store, rec.TempID); err != nil {
		return err
	}
	prevs, err := prevInputsFor(rec, prop.Inputs)
	if err != nil {
		return err
	}
	signedHex, err := signSeam(ctx, prop.RawTx, prevs, rec.OwnHD.Account, passphrase)
	if err != nil {
		return err
	}
	signedTx, err := DecodeTxHex(signedHex)
	if err != nil {
		return err
	}
	resolve, err := resolverForInputs(rec, prop.Inputs)
	if err != nil {
		return err
	}
	signers, err := VerifyProposalUpdateHD(signedTx, txid, resolve)
	if err != nil {
		return err
	}
	if len(signers) <= prop.SigCount {
		return fmt.Errorf("the wallet added no signature; is this account's key part of the roster?")
	}
	err = store.UpdateProposal(rec.TempID, txid, false, func(_ *WalletRecord, p *Proposal) error {
		p.RawTx = signedHex
		p.SigCount = len(signers)
		p.SignedBy = signers
		p.Status = ProposalSigned
		return nil
	})
	if err != nil {
		return err
	}
	return sendFrame(store, prop.FromUID, &Message{
		Type: TypeSig, WalletID: rec.Address, TxID: txid, RawTx: signedHex,
	}, "")
}

// RejectIncomingProposal declines a payment request.
func RejectIncomingProposal(ctx context.Context, walletID, txid, reason string) error {
	network, err := networkSeam(ctx)
	if err != nil {
		return err
	}
	store, rec := manager(network).Route(walletID, nil)
	if rec == nil {
		return fmt.Errorf("unknown shared wallet %s", walletID)
	}
	_, prop, ok := store.Proposal(rec.TempID, txid)
	if !ok {
		return fmt.Errorf("unknown payment request")
	}
	if prop.Status != ProposalIncoming {
		return fmt.Errorf("this payment request is no longer open")
	}
	reason = clampReason(reason)
	err = store.UpdateProposal(rec.TempID, txid, false, func(_ *WalletRecord, p *Proposal) error {
		p.Status = ProposalDeclined
		p.Reason = reason
		return nil
	})
	if err != nil {
		return err
	}
	return sendFrame(store, prop.FromUID, &Message{
		Type: TypeSigDecline, WalletID: rec.Address, TxID: txid, Reason: reason,
	}, "")
}

// outpointKey names an output by txid, index and tree, so an input matches a
// wallet UTXO only when all three agree.
func outpointKey(txid string, vout uint32, tree int8) string {
	return fmt.Sprintf("%s:%d:%d", txid, vout, tree)
}

// verifyAgainstWallet checks a proposal against this node's own view of
// the shared wallet: it must be a plain payment (checkPlainPayment), every
// input a current UTXO of the ladder window, and the fee sane. Recipients
// are CLASSIFIED, not vetoed: an output to a derived internal address is
// machine-verified change, everything else a recipient the human reviews
// in the approval UI. A cosigner never trusts the proposer's summary.
func verifyAgainstWallet(ctx context.Context, store *Store, rec *WalletRecord, tx *wire.MsgTx, prop *Proposal) error {
	utxos, err := listWindowUTXOs(ctx, store, rec)
	if err != nil {
		return err
	}
	byOutpoint := make(map[string]int64, len(utxos))
	for _, u := range utxos {
		byOutpoint[outpointKey(u.TxID, u.Vout, u.Tree)] = u.Atoms
	}
	var totalIn int64
	for _, in := range tx.TxIn {
		op := in.PreviousOutPoint
		atoms, ok := byOutpoint[outpointKey(op.Hash.String(), op.Index, op.Tree)]
		if !ok {
			return fmt.Errorf("this payment spends funds that are no longer available (%s:%d)", op.Hash, op.Index)
		}
		totalIn += atoms
	}
	params, err := paramsForNetwork(rec.Network)
	if err != nil {
		return err
	}
	sizeScript, _, err := ScriptAt(rec.M, rec.Xpubs, BranchExternal, 0, params)
	if err != nil {
		return err
	}
	if err := checkPlainPayment(tx, totalIn, rec.M, len(sizeScript)); err != nil {
		return err
	}
	tip, err := tipHeightSeam(ctx)
	if err != nil {
		return fmt.Errorf("read the chain tip: %v", err)
	}
	deadline, _ := ProposalExpiryHeight(prop)
	return checkRequestDeadline(deadline, tip)
}
