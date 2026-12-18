// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package msig

import (
	"fmt"

	"github.com/decred/dcrd/dcrutil/v4"

	"dcrpulse/internal/alerts"
)

// emitAlertSeam records one Alerts center event; tests replace it.
var emitAlertSeam = alerts.EmitScoped

// Alerts center codes for shared-wallet events, catalogued in the alerts package.
const (
	alertInviteReceived   = "msig_invite_received"
	alertActionNeeded     = "msig_action_needed"
	alertWalletActive     = "msig_wallet_active"
	alertPaymentRequest   = "msig_payment_request"
	alertPaymentSent      = "msig_payment_sent"
	alertPaymentFailed    = "msig_payment_failed"
	alertPaymentExpired   = "msig_payment_expired"
	alertPaymentWithdrawn = "msig_payment_withdrawn"
)

// walletAlert reports a record's state change once per record and event.
func walletAlert(rec *WalletRecord, code, event, detail string) {
	emitAlertSeam(code, rec.TempID, detail, rec.TempID+"|"+event)
}

// paymentAlert reports a payment's state change once per payment and event.
func paymentAlert(rec *WalletRecord, txid, code, event, detail string) {
	emitAlertSeam(code, rec.TempID, detail, txid+"|"+event)
}

// payoutAtoms totals what a payment pays out, change excluded.
func payoutAtoms(outputs []ProposalOutput) int64 {
	var total int64
	for _, o := range outputs {
		if !o.IsChange {
			total += o.Atoms
		}
	}
	return total
}

// quoted puts a shared wallet's label in plain double quotes.
func quoted(rec *WalletRecord) string {
	return "\"" + rec.Label + "\""
}

// readyDetail tells a member its shared wallet finished setting up.
func readyDetail(rec *WalletRecord) string {
	return fmt.Sprintf("%s is ready: every member confirmed the key set.", quoted(rec))
}

// paymentPhrase names a payment by its amount and its shared wallet.
func paymentPhrase(rec *WalletRecord, p *Proposal) string {
	return fmt.Sprintf("%s from %s", dcrutil.Amount(payoutAtoms(p.Outputs)), quoted(rec))
}

// sentAlert reports this member's fully signed payment found on the chain
// while it still counted as unsent; was is the status it replaced.
func sentAlert(rec *WalletRecord, p *Proposal, was string) {
	if was != ProposalReady {
		return
	}
	paymentAlert(rec, p.TxID, alertPaymentSent, ProposalBroadcast,
		fmt.Sprintf("The payment of %s was sent.", paymentPhrase(rec, p)))
}

// expiredAlert reports a payment this member made or was asked to approve
// that passed its expiry unmined.
func expiredAlert(rec *WalletRecord, p *Proposal) {
	what := "payment of"
	if p.Role == RoleCosigner {
		what = "payment request for"
	}
	paymentAlert(rec, p.TxID, alertPaymentExpired, ProposalExpired,
		fmt.Sprintf("The %s %s expired; its funds are free again.", what, paymentPhrase(rec, p)))
}
