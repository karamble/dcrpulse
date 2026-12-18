// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useState, type ReactNode } from 'react';
import { Link } from 'react-router-dom';
import { AlertCircle, Check, Loader2, Send, X } from 'lucide-react';
import { PassphraseModal } from '../PassphraseModal';
import { AddressGroups } from '../../AddressGroups';
import {
  MsigProposal,
  MsigWallet,
  abortMsigProposal,
  msigHopLabel,
  msigProposalLabel,
  rebroadcastMsigProposal,
  rejectMsigProposal,
  signMsigProposal,
} from '../../../services/msigApi';
import { formatAtoms, formatAtomsDcr } from '../../../utils/amounts';
import { apiError } from '../../../utils/apiError';


const tone = (status: string): string => {
  switch (status) {
    case 'confirmed':
    case 'broadcast':
      return 'bg-success/10 text-success border-success/20';
    case 'incoming':
      return 'bg-warning/10 text-warning border-warning/20';
    case 'declined':
    case 'failed':
    case 'aborted':
    case 'superseded':
      return 'bg-destructive/10 text-destructive border-destructive/20';
    default:
      return 'bg-muted/30 text-muted-foreground border-border/50';
  }
};

// OutputAddress shows an output's address whole, in verification groups.
const OutputAddress = ({ address, change, className }: { address: string; change?: boolean; className?: string }) =>
  address ? (
    <AddressGroups value={address} variant={change ? 'change' : 'default'} wrap className={className} />
  ) : (
    <span className="text-muted-foreground">Unrecognized output</span>
  );

const SummaryRow = ({ label, children }: { label: string; children: ReactNode }) => (
  <div className="flex justify-between gap-3">
    <span className="text-muted-foreground">{label}</span>
    <span className="text-right">{children}</span>
  </div>
);

// ApprovalSummary is everything the approver signs: each output whole, the fee
// and what the payment takes from the shared funds.
const ApprovalSummary = ({ p, m }: { p: MsigProposal; m: number }) => {
  const recipients = p.outputs.filter((o) => !o.isChange);
  const change = p.outputs.filter((o) => o.isChange);
  const spent = (p.inputs ?? []).reduce((sum, i) => sum + i.atoms, 0);
  const signature = p.sigCount + 1;
  return (
    <div className="space-y-3">
      <div className="space-y-3 p-4 rounded-lg bg-background border border-border text-sm">
        {p.fromNick && <SummaryRow label="Requested by">{p.fromNick}</SummaryRow>}
        {recipients.map((o, i) => (
          <div key={`to-${i}`} className="space-y-1">
            <SummaryRow label="To">
              <span className="font-semibold whitespace-nowrap">{formatAtomsDcr(o.atoms)}</span>
            </SummaryRow>
            <OutputAddress address={o.address} className="text-xs" />
          </div>
        ))}
        {change.map((o, i) => (
          <div key={`change-${i}`} className="space-y-1">
            <SummaryRow label="Change back to this wallet">
              <span className="whitespace-nowrap">{formatAtomsDcr(o.atoms)}</span>
            </SummaryRow>
            <OutputAddress address={o.address} change className="text-xs" />
          </div>
        ))}
        <SummaryRow label="Network fee">
          <span className="whitespace-nowrap">{formatAtomsDcr(p.feeAtoms)}</span>
        </SummaryRow>
        {spent > 0 && (
          <div className="pt-2 border-t border-border/50">
            <SummaryRow label="Taken from the shared funds">
              <span className="font-semibold whitespace-nowrap">{formatAtomsDcr(spent)}</span>
            </SummaryRow>
          </div>
        )}
        {p.note && (
          <p className="break-words">
            <span className="text-muted-foreground">Note from {p.fromNick || 'the requester'}:</span> {p.note}
          </p>
        )}
      </div>
      <p className="text-sm">
        Your approval is signature {signature} of {m}.{' '}
        {signature >= m
          ? `This completes the payment. It goes back to ${p.fromNick || 'the requester'}, whose dashboard sends it to the network.`
          : `It goes back to ${p.fromNick || 'the requester'}, who then asks the next cosigner.`}
      </p>
    </div>
  );
};

// ProposalList renders every payment of a shared wallet, with the review
// and approval controls for requests waiting on this node.
export const ProposalList = ({
  wallet,
  proposals,
  canAct,
  onChanged,
}: {
  wallet: MsigWallet;
  proposals: MsigProposal[];
  // canAct is false while another wallet is active; actions then stay hidden.
  canAct: boolean;
  onChanged: () => void;
}) => {
  const [askPassFor, setAskPassFor] = useState<string | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [err, setErr] = useState<string | null>(null);

  if (proposals.length === 0) {
    return (
      <div className="p-6 rounded-xl bg-gradient-card border border-border/50">
        <p className="text-sm text-muted-foreground">No payments yet.</p>
      </div>
    );
  }

  const run = async (txid: string, fn: () => Promise<void>) => {
    setBusy(txid);
    setErr(null);
    try {
      await fn();
      onChanged();
    } catch (e: any) {
      setErr(apiError(e, 'Action failed'));
      // A rejected action usually means the card is stale; re-sync it.
      onChanged();
    } finally {
      setBusy(null);
    }
  };

  // A request withdrawn or expired while the dialog is open closes it.
  const asking = proposals.find((p) => p.txid === askPassFor && p.status === 'incoming');

  const approve = async (txid: string, passphrase: string) => {
    try {
      await signMsigProposal(wallet.tempId, txid, passphrase);
      setAskPassFor(null);
      onChanged();
    } catch (e: any) {
      setErr(apiError(e, 'Could not approve'));
      throw e;
    }
  };

  return (
    <div className="space-y-3">
      {err && (
        <div className="flex items-start gap-2 text-sm text-destructive">
          <AlertCircle className="h-4 w-4 mt-0.5 shrink-0" />
          <span>{err}</span>
        </div>
      )}
      {proposals.map((p) => {
        const payments = p.outputs.filter((o) => !o.isChange);
        const total = payments.reduce((sum, o) => sum + o.atoms, 0);
        const change = p.outputs.filter((o) => o.isChange).reduce((sum, o) => sum + o.atoms, 0);
        const spent = (p.inputs ?? []).reduce((sum, i) => sum + i.atoms, 0);
        return (
          <div key={p.txid} className="p-5 rounded-xl bg-gradient-card border border-border/50 space-y-3">
            <div className="flex items-start justify-between gap-3 flex-wrap">
              <div className="min-w-0">
                <p className="font-semibold">
                  {formatAtoms(total)} DCR
                  {p.role === 'cosigner' && p.fromNick ? ` requested by ${p.fromNick}` : ''}
                </p>
                <p className="text-xs text-muted-foreground">
                  {p.sigCount} of {wallet.m} signatures - fee {formatAtoms(p.feeAtoms)} DCR
                </p>
                {p.note && <p className="text-sm mt-1">{p.note}</p>}
              </div>
              <span className={`px-2 py-1 rounded-full border text-[10px] font-semibold whitespace-nowrap ${tone(p.status)}`}>
                {msigProposalLabel(p.status)}
              </span>
            </div>

            {spent > 0 && (
              <p className="text-xs text-muted-foreground">
                Takes {formatAtoms(spent)} DCR from the shared funds: {formatAtoms(total)} DCR to
                recipients, {formatAtoms(change)} DCR back as change, {formatAtoms(p.feeAtoms)} DCR fee
              </p>
            )}

            {p.outputs.length > 0 && (
              <ul className="text-xs space-y-2">
                {p.outputs.map((o, i) => (
                  <li key={`${o.address}-${i}`} className="flex flex-wrap items-start justify-between gap-x-3 gap-y-1">
                    <span className="min-w-0">
                      {o.isChange && (
                        <span className="block text-muted-foreground">Change, back to this wallet</span>
                      )}
                      <OutputAddress address={o.address} change={o.isChange} />
                    </span>
                    <span className="whitespace-nowrap">{formatAtomsDcr(o.atoms)}</span>
                  </li>
                ))}
              </ul>
            )}

            {p.reason && <p className="text-xs text-destructive">{p.reason}</p>}

            {p.queue && p.queue.length > 0 && (
              <ul className="text-xs text-muted-foreground space-y-1">
                {p.queue.map((h) => (
                  <li key={h.uid} className="flex justify-between gap-3">
                    <span className="truncate">{h.nick || h.uid.slice(0, 12)}</span>
                    <span className="whitespace-nowrap">
                      {msigHopLabel(h.state)}
                      {h.reason ? ` - ${h.reason}` : ''}
                    </span>
                  </li>
                ))}
              </ul>
            )}

            {wallet.transport === 'manual' &&
              (p.queue ?? []).some((h) => h.state === 'sent') && (
                <p className="text-xs text-muted-foreground">
                  Hand the signing request to its cosigner from the Coordination card below,
                  and import their answer there.
                </p>
              )}

            <p className="text-[10px] font-mono text-muted-foreground break-all">
              <Link to={`/explorer/tx/${p.txid}`} className="hover:text-primary">
                {p.txid}
              </Link>
            </p>

            <div className="flex items-center gap-2 flex-wrap">
              {canAct && p.status === 'incoming' && (
                <>
                  <button
                    type="button"
                    onClick={() => setAskPassFor(p.txid)}
                    disabled={busy === p.txid}
                    className="px-3 py-2 rounded-lg bg-gradient-primary text-white font-semibold text-sm disabled:opacity-50 inline-flex items-center gap-2"
                  >
                    <Check className="h-4 w-4" />
                    Approve
                  </button>
                  <button
                    type="button"
                    onClick={() => run(p.txid, () => rejectMsigProposal(wallet.tempId, p.txid))}
                    disabled={busy === p.txid}
                    className="px-3 py-2 rounded-lg border border-border hover:bg-muted/30 text-sm disabled:opacity-50 inline-flex items-center gap-2"
                  >
                    {busy === p.txid ? <Loader2 className="h-4 w-4 animate-spin" /> : <X className="h-4 w-4" />}
                    Decline
                  </button>
                </>
              )}
              {canAct && p.role === 'initiator' && (p.status === 'collecting' || p.status === 'ready' || p.status === 'invalid') && (
                <button
                  type="button"
                  onClick={() => run(p.txid, () => abortMsigProposal(wallet.tempId, p.txid))}
                  disabled={busy === p.txid}
                  className="px-3 py-2 rounded-lg border border-border hover:bg-muted/30 text-sm disabled:opacity-50"
                >
                  Cancel payment
                </button>
              )}
              {canAct && p.role === 'initiator' && p.status === 'ready' && (
                <button
                  type="button"
                  onClick={() => run(p.txid, () => rebroadcastMsigProposal(wallet.tempId, p.txid))}
                  disabled={busy === p.txid}
                  className="px-3 py-2 rounded-lg bg-gradient-primary text-white font-semibold text-sm disabled:opacity-50 inline-flex items-center gap-2"
                >
                  <Send className="h-4 w-4" />
                  Broadcast now
                </button>
              )}
            </div>
          </div>
        );
      })}

      <PassphraseModal
        isOpen={asking !== undefined}
        title="Approve this payment"
        description="Check the address and the amount. Approving cannot be undone."
        submitLabel="Approve payment"
        busyLabel="Approving..."
        onSubmit={(pass) => (asking ? approve(asking.txid, pass) : Promise.resolve())}
        onClose={() => setAskPassFor(null)}
      >
        {asking && <ApprovalSummary p={asking} m={wallet.m} />}
      </PassphraseModal>
    </div>
  );
};

export default ProposalList;
