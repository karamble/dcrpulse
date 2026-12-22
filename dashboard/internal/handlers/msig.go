// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"dcrpulse/internal/msig"
	"dcrpulse/internal/services"
	"dcrpulse/internal/types"
	"dcrpulse/internal/utils"
)

// Shared wallet lookups and the list flag; tests stand in for them.
var (
	msigListWallets  = msig.ListForActiveWallet
	msigSetHidden    = msig.SetHidden
	msigPreviewSpend = msig.PreviewSpend
	msigTipHeight    = services.WalletTipHeight
	msigPending      = msig.Pending
	msigRequests     = msig.IncomingRequests
	msigHistory      = msig.History
)

// msigRecipients converts requested recipients, refusing any amount, or
// total, above the coin supply.
func msigRecipients(req []types.MsigRecipient) ([]msig.Recipient, error) {
	recipients := make([]msig.Recipient, 0, len(req))
	var total int64
	for _, rc := range req {
		total += rc.AmountAtoms
		if rc.AmountAtoms > maxTxAtoms || total > maxTxAtoms {
			return nil, errors.New("amount exceeds the total supply")
		}
		recipients = append(recipients, msig.Recipient{Address: rc.Address, Atoms: rc.AmountAtoms})
	}
	return recipients, nil
}

// msigProposalView adds the block its transaction expires at to a proposal,
// and always lists its inputs and outputs, empty for a notice-only payment.
type msigProposalView struct {
	*msig.Proposal
	Inputs       []msig.ProposalInput  `json:"inputs"`
	Outputs      []msig.ProposalOutput `json:"outputs"`
	ExpiryHeight int64                 `json:"expiryHeight,omitempty"`
}

// msigRecordView is a record whose proposals carry their expiry heights.
type msigRecordView struct {
	*msig.WalletRecord
	Proposals map[string]msigProposalView `json:"proposals,omitempty"`
}

func msigRecordWithExpiry(rec *msig.WalletRecord) msigRecordView {
	view := msigRecordView{WalletRecord: rec}
	if len(rec.Proposals) > 0 {
		view.Proposals = make(map[string]msigProposalView, len(rec.Proposals))
		for txid, p := range rec.Proposals {
			pv := msigProposalView{Proposal: p, Inputs: p.Inputs, Outputs: p.Outputs}
			if pv.Inputs == nil {
				pv.Inputs = []msig.ProposalInput{}
			}
			if pv.Outputs == nil {
				pv.Outputs = []msig.ProposalOutput{}
			}
			if h, ok := msig.ProposalExpiryHeight(p); ok {
				pv.ExpiryHeight = h
			}
			view.Proposals[txid] = pv
		}
	}
	return view
}

// msigSetupExpiresAt is when a record still in setup fails by clock, in unix
// seconds, or 0 when it never will.
func msigSetupExpiresAt(rec *msig.WalletRecord) int64 {
	if deadline, ok := msig.SetupDeadline(rec); ok {
		return deadline.Unix()
	}
	return 0
}

// MsigWalletsHandler lists the active wallet's shared-wallet records
// with a best-effort balance for each active one.
func MsigWalletsHandler(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	walletName, wallets, err := msigListWallets(ctx)
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	type walletEntry struct {
		*msig.WalletRecord
		BalanceAtoms *int64 `json:"balanceAtoms,omitempty"`
		// KeySetFingerprint hashes the signed roster digest, so every
		// node of the same wallet renders the same words.
		KeySetFingerprint []string `json:"keySetFingerprint,omitempty"`
		SetupExpiresAt    int64    `json:"setupExpiresAt,omitempty"`
	}
	entries := make([]walletEntry, 0, len(wallets))
	for _, rec := range wallets {
		entry := walletEntry{WalletRecord: rec, SetupExpiresAt: msigSetupExpiresAt(rec)}
		if rec.RosterDigest != "" {
			entry.KeySetFingerprint = msig.KeySetFingerprint(rec.RosterDigest)
		}
		if rec.Address != "" && rec.Status == msig.StatusActive {
			var total int64
			known := false
			if rec.HD {
				if utxos, uerr := msig.WindowUTXOs(ctx, rec.TempID); uerr == nil {
					for _, u := range utxos {
						total += u.Atoms
					}
					known = true
				}
			} else if utxos, uerr := services.ListSharedUTXOs(ctx, []string{rec.Address}); uerr == nil {
				for _, u := range utxos {
					total += u.Atoms
				}
				known = true
			}
			if known {
				entry.BalanceAtoms = &total
			}
		}
		entries = append(entries, entry)
	}
	writeJSON(w, struct {
		WalletName string        `json:"walletName"`
		Wallets    []walletEntry `json:"wallets"`
	}{walletName, entries})
}

// MsigInviteHandler starts a shared wallet round.
func MsigInviteHandler(w http.ResponseWriter, r *http.Request) {
	if rejectWatchOnly(w, r) {
		return
	}
	var req types.MsigInviteRequest
	if !decodeRequest(w, r, &req) {
		return
	}
	if len(req.Passphrase) > 1024 {
		http.Error(w, "Passphrase too long", http.StatusBadRequest)
		return
	}
	passphrase := []byte(req.Passphrase)
	defer utils.Zero(passphrase)
	req.Passphrase = ""
	invitees := make([]msig.InviteePeer, 0, len(req.Invitees))
	for _, p := range req.Invitees {
		uid := p.UID
		if req.Transport == "" {
			norm, ok := brID(w, uid, "invitee uid")
			if !ok {
				return
			}
			uid = norm
		}
		invitees = append(invitees, msig.InviteePeer{UID: uid, Nick: p.Nick})
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	rec, err := msig.CreateSharedWalletHD(ctx, req.Label, req.M, invitees, req.Transport, passphrase)
	if err != nil {
		msigPassphraseError(w, err)
		return
	}
	writeJSON(w, rec)
}

// MsigActivateHandler is the initiator's checkpoint: every cosigner's key is
// in, and signing the assembled key set is what releases the roster.
func MsigActivateHandler(w http.ResponseWriter, r *http.Request) {
	msigPassphraseAction(w, r, msig.ActivateRound)
}

// MsigConfirmHandler is the cosigner's checkpoint: the roster verified, and
// signing it is the user saying they checked who holds the keys.
func MsigConfirmHandler(w http.ResponseWriter, r *http.Request) {
	msigPassphraseAction(w, r, msig.ConfirmRoster)
}

// msigPassphraseAction runs one id-and-passphrase shared-wallet action. The
// passphrase is lifted out of the decoded body and the field cleared, so it is
// never left sitting in a struct the handler still holds.
func msigPassphraseAction(w http.ResponseWriter, r *http.Request, action func(context.Context, string, []byte) error) {
	if rejectWatchOnly(w, r) {
		return
	}
	var req types.MsigActionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID == "" {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	if len(req.Passphrase) > 1024 {
		http.Error(w, "Passphrase too long", http.StatusBadRequest)
		return
	}
	passphrase := []byte(req.Passphrase)
	defer utils.Zero(passphrase)
	req.Passphrase = ""
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	if err := action(ctx, req.ID, passphrase); err != nil {
		msigPassphraseError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// MsigAcceptHandler accepts an incoming invite.
func MsigAcceptHandler(w http.ResponseWriter, r *http.Request) {
	msigPassphraseAction(w, r, msig.AcceptInviteHD)
}

// MsigDeclineHandler declines an incoming invite.
func MsigDeclineHandler(w http.ResponseWriter, r *http.Request) {
	msigIDAction(w, r, func(ctx context.Context, req types.MsigActionRequest) error {
		return msig.DeclineInvite(ctx, req.ID, req.Reason)
	})
}

// msigIDAction decodes an {id} action and answers 204 on success.
func msigIDAction(w http.ResponseWriter, r *http.Request, act func(ctx context.Context, req types.MsigActionRequest) error) {
	var req types.MsigActionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID == "" {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if err := act(ctx, req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// MsigCancelHandler withdraws a round this wallet initiated.
func MsigCancelHandler(w http.ResponseWriter, r *http.Request) {
	msigIDAction(w, r, func(ctx context.Context, req types.MsigActionRequest) error {
		return msig.CancelRound(ctx, req.ID)
	})
}

// msigDetail looks up one shared wallet record; tests stand in for it.
var msigDetail = msig.Detail

// MsigHideHandler clears an ended setup from the shared wallet list, or
// brings it back.
func MsigHideHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID     string `json:"id"`
		Hidden bool   `json:"hidden"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID == "" {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if err := msigSetHidden(ctx, req.ID, req.Hidden); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// MsigDetailHandler returns one record with live balance data when the
// owning wallet is active and the shared address is watched.
func MsigDetailHandler(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if id == "" {
		http.Error(w, "id query param is required", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	rec, walletName, isActive, err := msigDetail(ctx, id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	type receiveInfo struct {
		Address      string `json:"address"`
		Index        uint32 `json:"index"`
		GapExhausted bool   `json:"gapExhausted"`
	}
	resp := struct {
		Record         msigRecordView        `json:"record"`
		WalletName     string                `json:"walletName"`
		IsActiveWallet bool                  `json:"isActiveWallet"`
		UTXOs          []services.SharedUTXO `json:"utxos,omitempty"`
		BalanceAtoms   int64                 `json:"balanceAtoms"`
		Receive        *receiveInfo          `json:"receive,omitempty"`
		// TipHeight, sent while a payment is live, and the network's block
		// time let a request's expiry height be told in time.
		TipHeight           int64 `json:"tipHeight,omitempty"`
		BlockSeconds        int64 `json:"blockSeconds,omitempty"`
		RequestExpiryBlocks int64 `json:"requestExpiryBlocks"`
		// KeySetFingerprint is the same 16 words the list shows, so the
		// confirm step can be compared on every member's screen.
		KeySetFingerprint []string `json:"keySetFingerprint,omitempty"`
		SetupExpiresAt    int64    `json:"setupExpiresAt,omitempty"`
	}{
		Record: msigRecordWithExpiry(rec), WalletName: walletName, IsActiveWallet: isActive,
		SetupExpiresAt: msigSetupExpiresAt(rec), RequestExpiryBlocks: msig.RequestExpiryBlocks,
	}
	if secs, serr := msig.TargetBlockSeconds(rec.Network); serr == nil {
		resp.BlockSeconds = secs
	}
	for _, p := range rec.Proposals {
		if p.Live() {
			if tip, terr := msigTipHeight(ctx); terr == nil {
				resp.TipHeight = tip
			}
			break
		}
	}
	if rec.RosterDigest != "" {
		resp.KeySetFingerprint = msig.KeySetFingerprint(rec.RosterDigest)
	}
	if isActive && rec.Address != "" && rec.Status == msig.StatusActive {
		if rec.HD {
			if utxos, uerr := msig.WindowUTXOs(ctx, rec.TempID); uerr == nil {
				for _, u := range utxos {
					resp.UTXOs = append(resp.UTXOs, services.SharedUTXO{
						TxID: u.TxID, Vout: u.Vout, Tree: u.Tree, Atoms: u.Atoms,
						Address: u.Address, Confirmations: u.Confirmations, Locked: u.Locked,
					})
					resp.BalanceAtoms += u.Atoms
				}
			}
			if addr, index, exhausted, rerr := msig.ReceiveInfo(ctx, rec.TempID); rerr == nil {
				resp.Receive = &receiveInfo{Address: addr, Index: index, GapExhausted: exhausted}
			}
		} else if utxos, uerr := services.ListSharedUTXOs(ctx, []string{rec.Address}); uerr == nil {
			resp.UTXOs = utxos
			for _, u := range utxos {
				resp.BalanceAtoms += u.Atoms
			}
		}
	}
	writeJSON(w, resp)
}

// MsigReceiveHandler hands out the next receive address of an HD shared
// wallet. The gap bound answers with 409 so the UI can explain instead
// of erroring.
func MsigReceiveHandler(w http.ResponseWriter, r *http.Request) {
	var req types.MsigActionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID == "" {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	addr, index, err := msig.AllocateReceiveAddress(ctx, req.ID)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, msig.ErrGapExhausted) {
			status = http.StatusConflict
		}
		http.Error(w, err.Error(), status)
		return
	}
	writeJSON(w, struct {
		Address string `json:"address"`
		Index   uint32 `json:"index"`
	}{addr, index})
}

// MsigManualOutboxHandler lists a manual wallet's frames waiting to be
// handed over.
func MsigManualOutboxHandler(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if id == "" {
		http.Error(w, "id query param is required", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	frames, err := msig.ManualOutbox(ctx, id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, struct {
		Frames []msig.ManualFrame `json:"frames"`
	}{frames})
}

// MsigManualDoneHandler records a frame as handed over.
func MsigManualDoneHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID    string `json:"id"`
		MID   string `json:"mid"`
		ToUID string `json:"toUid"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID == "" || req.MID == "" || req.ToUID == "" {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if err := msig.MarkManualDelivered(ctx, req.ID, req.MID, req.ToUID); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// MsigImportHandler ingests one hand-carried coordination message.
func MsigImportHandler(w http.ResponseWriter, r *http.Request) {
	if rejectWatchOnly(w, r) {
		return
	}
	var req types.MsigImportRequest
	if !decodeRequest(w, r, &req) {
		return
	}
	if len(req.Body) > 600_000 {
		http.Error(w, "Message too large", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	res, err := msig.ImportFrame(ctx, req.Body, req.ID, req.FromUID, req.FromLabel)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, res)
}

// MsigBackupHandler exports the backup card for one shared wallet.
func MsigBackupHandler(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if id == "" {
		http.Error(w, "id query param is required", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	card, err := msig.ExportBackupCard(ctx, id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, card)
}

// MsigHistoryHandler lists the deposits and payments of one shared wallet,
// read from the active wallet's own records.
func MsigHistoryHandler(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if id == "" {
		http.Error(w, "id query param is required", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	entries, tip, err := msigHistory(ctx, id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if entries == nil {
		entries = []msig.HistoryEntry{}
	}
	writeJSON(w, struct {
		Entries   []msig.HistoryEntry `json:"entries"`
		TipHeight int64               `json:"tipHeight"`
	}{entries, tip})
}

// MsigPendingHandler lists open invites and deferred imports across all
// local wallets, and the payment requests waiting in the active one, for
// badges, banners and the request card.
func MsigPendingHandler(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	items, err := msigPending(ctx)
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	// Requests are the payment requests waiting in the active wallet, and
	// approvals their count for the sidebar badge; a failure to read them
	// leaves both empty.
	requests, _ := msigRequests(ctx)
	if requests == nil {
		requests = []msig.PendingRequest{}
	}
	writeJSON(w, struct {
		Items     []msig.PendingItem    `json:"items"`
		Count     int                   `json:"count"`
		Approvals int                   `json:"approvals"`
		Requests  []msig.PendingRequest `json:"requests"`
	}{items, len(items), len(requests), requests})
}

// msigPassphraseError maps wallet unlock failures to 401 the way the
// send path does, so the UI can re-prompt instead of showing a raw error.
func msigPassphraseError(w http.ResponseWriter, err error) {
	if isWrongPassphrase(err) {
		http.Error(w, "Wrong passphrase", http.StatusUnauthorized)
		return
	}
	http.Error(w, err.Error(), http.StatusBadRequest)
}

// MsigProposeHandler builds and dispatches a shared wallet payment.
func MsigProposeHandler(w http.ResponseWriter, r *http.Request) {
	if rejectWatchOnly(w, r) {
		return
	}
	var req types.MsigProposeRequest
	if !decodeRequest(w, r, &req) {
		return
	}
	if len(req.Passphrase) > 1024 {
		http.Error(w, "Passphrase too long", http.StatusBadRequest)
		return
	}
	passphrase := []byte(req.Passphrase)
	defer utils.Zero(passphrase)
	req.Passphrase = ""
	recipients, err := msigRecipients(req.Recipients)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if req.ExpectedTotalAtoms <= 0 || req.ExpectedFeeAtoms <= 0 {
		http.Error(w, "Preview totals are required; review the payment before signing", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	prop, err := msig.ProposeSpendChecked(ctx, req.WalletID, recipients, req.SendAll, req.QueueUIDs, req.Note,
		time.Duration(req.HopTTLSecs)*time.Second, req.ExpectedTotalAtoms, req.ExpectedFeeAtoms, passphrase)
	if err != nil {
		msigPassphraseError(w, err)
		return
	}
	writeJSON(w, prop)
}

// MsigPreviewHandler builds a shared wallet payment without signing or
// storing it, so its fee and total can be shown first.
func MsigPreviewHandler(w http.ResponseWriter, r *http.Request) {
	if rejectWatchOnly(w, r) {
		return
	}
	var req types.MsigPreviewRequest
	if !decodeRequest(w, r, &req) {
		return
	}
	recipients, err := msigRecipients(req.Recipients)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	preview, err := msigPreviewSpend(ctx, req.WalletID, recipients, req.SendAll)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, preview)
}

// MsigSignHandler adds this wallet's signature to an incoming request.
func MsigSignHandler(w http.ResponseWriter, r *http.Request) {
	if rejectWatchOnly(w, r) {
		return
	}
	var req types.MsigProposalActionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.WalletID == "" || req.TxID == "" {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	if len(req.Passphrase) > 1024 {
		http.Error(w, "Passphrase too long", http.StatusBadRequest)
		return
	}
	passphrase := []byte(req.Passphrase)
	defer utils.Zero(passphrase)
	req.Passphrase = ""
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	if err := msig.SignIncomingProposal(ctx, req.WalletID, req.TxID, passphrase); err != nil {
		msigPassphraseError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// MsigRejectHandler declines an incoming payment request.
func MsigRejectHandler(w http.ResponseWriter, r *http.Request) {
	msigProposalAction(w, r, func(ctx context.Context, req types.MsigProposalActionRequest) error {
		return msig.RejectIncomingProposal(ctx, req.WalletID, req.TxID, req.Reason)
	})
}

// msigProposalAction decodes a {walletId, txId} action and answers 204 on
// success; the members differ only in the msig call.
func msigProposalAction(w http.ResponseWriter, r *http.Request, act func(ctx context.Context, req types.MsigProposalActionRequest) error) {
	var req types.MsigProposalActionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.WalletID == "" || req.TxID == "" {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if err := act(ctx, req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// MsigAbortHandler cancels a payment this wallet proposed.
func MsigAbortHandler(w http.ResponseWriter, r *http.Request) {
	msigProposalAction(w, r, func(ctx context.Context, req types.MsigProposalActionRequest) error {
		return msig.AbortProposal(ctx, req.WalletID, req.TxID)
	})
}

// MsigRebroadcastHandler retries a fully signed payment.
func MsigRebroadcastHandler(w http.ResponseWriter, r *http.Request) {
	var req types.MsigProposalActionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.WalletID == "" || req.TxID == "" {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	if err := msig.RebroadcastProposal(ctx, req.WalletID, req.TxID); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// MsigRestoreHandler imports a backup card into the active wallet.
func MsigRestoreHandler(w http.ResponseWriter, r *http.Request) {
	if rejectWatchOnly(w, r) {
		return
	}
	var req struct {
		Card       *msig.BackupCard `json:"card"`
		Passphrase string           `json:"passphrase,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Card == nil {
		http.Error(w, "The backup file could not be read", http.StatusBadRequest)
		return
	}
	if len(req.Passphrase) > 1024 {
		http.Error(w, "Passphrase too long", http.StatusBadRequest)
		return
	}
	passphrase := []byte(req.Passphrase)
	defer utils.Zero(passphrase)
	req.Passphrase = ""
	// The window imports return quickly; the history rescan runs
	// deferred, so the handler does not block on it.
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	rec, err := msig.ImportBackupCard(ctx, req.Card, passphrase)
	if err != nil {
		if errors.Is(err, msig.ErrRestoreNeedsPassphrase) {
			http.Error(w, err.Error(), http.StatusUnauthorized)
			return
		}
		if errors.Is(err, msig.ErrRestoreAccountGap) {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		msigPassphraseError(w, err)
		return
	}
	writeJSON(w, rec)
}

// MsigRefreshHandler retries unsent frames, resumes wallet-gated steps
// and replays missed frames from every contact.
func MsigRefreshHandler(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	msig.RunSweepNow(ctx)
	msig.CatchUpAllContacts(ctx)
	w.WriteHeader(http.StatusNoContent)
}
