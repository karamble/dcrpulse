// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useState, type ReactNode } from 'react';
import { Link } from 'react-router-dom';
import { Check, Loader2, Send, X } from 'lucide-react';
import { PassphraseModal } from '../PassphraseModal';
import { AddressGroups } from '../../AddressGroups';
import {
  MsigProposal,
  MsigWallet,
  abortMsigProposal,
  msigHopLabel,
  msigMemberName,
  msigPaymentReason,
  msigProposalLabel,
  msigProposalNote,
  msigTone,
  rebroadcastMsigProposal,
  rejectMsigProposal,
  signMsigProposal,
} from '../../../services/msigApi';
import { formatAtomsDcr } from '../../../utils/amounts';
import { apiError } from '../../../utils/apiError';
import { formatDuration, timeAgo } from '../../../utils/date';
import { Alert } from '../../common/Alert';
import { CopyButton } from '../../common/CopyButton';
import { useConfirm } from '../../common/DialogProvider';
import { StatusBadge } from '../../common/StatusBadge';
import { DeclineModal } from './DeclineModal';
import { passphraseRejected } from './passphraseRejected';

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
  const outputs = p.outputs ?? [];
  const recipients = outputs.filter((o) => !o.isChange);
  const change = outputs.filter((o) => o.isChange);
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

// Statuses of a payment that can still go somewhere.
const LIVE = new Set(['incoming', 'collecting', 'ready', 'invalid', 'signed', 'broadcast']);

export interface MsigChain {
  tipHeight?: number;
  blockSeconds?: number;
}

// expiryLine tells when a live request's transaction expires, in blocks and time.
const expiryLine = (p: MsigProposal, chain: MsigChain): string | null => {
  if (!p.expiryHeight || chain.tipHeight === undefined || !chain.blockSeconds) return null;
  const left = p.expiryHeight - chain.tipHeight;
  if (left <= 0) return `Expired at block ${p.expiryHeight}.`;
  return `Expires at block ${p.expiryHeight}, in about ${formatDuration(left * chain.blockSeconds)}.`;
};

// NoticeCard is a payment this member only heard was sent: its amounts and
// addresses are known to the members who signed, and to the chain.
const NoticeCard = ({ p }: { p: MsigProposal }) => (
  <div className="p-5 rounded-xl bg-gradient-card border border-border/50 space-y-3">
    <div className="flex items-start justify-between gap-3 flex-wrap">
      <div className="min-w-0">
        <p className="font-semibold">Payment sent by {p.fromNick || 'a cosigner'}</p>
        <p className="text-xs text-muted-foreground">
          You were not asked to approve this payment. Its details are on the chain.
        </p>
      </div>
      <StatusBadge tone={msigTone(p.status)}>{msigProposalLabel(p.status)}</StatusBadge>
    </div>
    <p className="text-[10px] font-mono text-muted-foreground break-all">
      <Link to={`/explorer/tx/${p.txid}`} className="hover:text-primary">
        {p.txid}
      </Link>
    </p>
  </div>
);

// ProposalList renders every payment of a shared wallet, with the review
// and approval controls for requests waiting on this node.
export const ProposalList = ({
  wallet,
  proposals,
  canAct,
  chain = {},
  onChanged,
}: {
  wallet: MsigWallet;
  proposals: MsigProposal[];
  // canAct is false while another wallet is active; actions then stay hidden.
  canAct: boolean;
  chain?: MsigChain;
  onChanged: () => void;
}) => {
  const [askPassFor, setAskPassFor] = useState<string | null>(null);
  const [declineFor, setDeclineFor] = useState<string | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const confirm = useConfirm();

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

  const cancelPayment = async (txid: string) => {
    const ok = await confirm({
      title: 'Cancel this payment?',
      body: 'Cosigners who already have the request are told it is withdrawn. Signatures collected so far are discarded.',
      confirmLabel: 'Cancel payment',
      cancelLabel: 'Keep it',
      tone: 'danger',
    });
    if (ok) await run(txid, () => abortMsigProposal(wallet.tempId, txid));
  };

  // A request withdrawn or expired while the dialog is open closes it.
  const asking = proposals.find((p) => p.txid === askPassFor && p.status === 'incoming');
  const declining = proposals.find((p) => p.txid === declineFor && p.status === 'incoming');

  const approve = async (txid: string, passphrase: string) => {
    try {
      await signMsigProposal(wallet.tempId, txid, passphrase);
      setAskPassFor(null);
      onChanged();
    } catch (e: any) {
      if (passphraseRejected(e)) throw e;
      setAskPassFor(null);
      setErr(apiError(e, 'Could not approve'));
      onChanged();
    }
  };

  const nowSecs = Math.floor(Date.now() / 1000);

  const card = (p: MsigProposal) => {
    if (p.noticeOnly) return <NoticeCard key={p.txid} p={p} />;
    const outputs = p.outputs ?? [];
    const payments = outputs.filter((o) => !o.isChange);
    const total = payments.reduce((sum, o) => sum + o.atoms, 0);
    const change = outputs.filter((o) => o.isChange).reduce((sum, o) => sum + o.atoms, 0);
    const spent = (p.inputs ?? []).reduce((sum, i) => sum + i.atoms, 0);
    const note = msigProposalNote(p.status);
    const reason = msigPaymentReason(p);
    const expiry = LIVE.has(p.status) ? expiryLine(p, chain) : null;
    const sent = p.status === 'broadcast' || p.status === 'confirmed';
    return (
      <div key={p.txid} className="p-5 rounded-xl bg-gradient-card border border-border/50 space-y-3">
        <div className="flex items-start justify-between gap-3 flex-wrap">
          <div className="min-w-0">
            <p className="font-semibold">
              {formatAtomsDcr(total)}
              {p.role === 'cosigner' && p.fromNick ? ` requested by ${p.fromNick}` : ''}
            </p>
            <p className="text-xs text-muted-foreground">
              {p.sigCount} of {wallet.m} signatures - fee {formatAtomsDcr(p.feeAtoms)}
            </p>
            {p.note && <p className="text-sm mt-1">{p.note}</p>}
          </div>
          <StatusBadge tone={msigTone(p.status)}>{msigProposalLabel(p.status)}</StatusBadge>
        </div>

        {(note || (p.role === 'cosigner' && LIVE.has(p.status)) || expiry) && (
          <div className="text-xs text-muted-foreground space-y-0.5">
            {note && <p>{note}</p>}
            {p.role === 'cosigner' && LIVE.has(p.status) && <p>Received {timeAgo(p.createdAt * 1000)}.</p>}
            {expiry && <p>{expiry}</p>}
          </div>
        )}

        {spent > 0 && (
          <p className="text-xs text-muted-foreground">
            Takes {formatAtomsDcr(spent)} from the shared funds: {formatAtomsDcr(total)} to
            recipients, {formatAtomsDcr(change)} back as change, {formatAtomsDcr(p.feeAtoms)} fee
          </p>
        )}

        {outputs.length > 0 && (
          <ul className="text-xs space-y-2">
            {outputs.map((o, i) => (
              <li key={`${o.address}-${i}`} className="flex flex-wrap items-start justify-between gap-x-3 gap-y-1">
                <span className="min-w-0">
                  {o.isChange && <span className="block text-muted-foreground">Change, back to this wallet</span>}
                  <OutputAddress address={o.address} change={o.isChange} />
                </span>
                <span className="whitespace-nowrap">{formatAtomsDcr(o.atoms)}</span>
              </li>
            ))}
          </ul>
        )}

        {reason &&
          (p.status === 'failed' || p.status === 'invalid' ? (
            <Alert tone="error" size="sm">
              {reason}
            </Alert>
          ) : (
            <p className="text-xs text-muted-foreground">{reason}</p>
          ))}

        {p.queue && p.queue.length > 0 && (
          <ul className="text-xs text-muted-foreground space-y-1">
            {p.queue.map((h) => (
              <li key={h.uid} className="flex flex-wrap justify-between gap-x-3">
                <span className="truncate">{msigMemberName(h)}</span>
                <span className="whitespace-nowrap">
                  {msigHopLabel(h.state)}
                  {h.reason ? ` - ${h.reason}` : ''}
                </span>
                {h.state === 'sent' && h.sentAt ? (
                  <span className="basis-full">
                    Asked {timeAgo(h.sentAt * 1000)}.
                    {h.deadline ? ` Answer due in ${formatDuration(h.deadline - nowSecs)}.` : ''}
                  </span>
                ) : null}
              </li>
            ))}
          </ul>
        )}

        {wallet.transport === 'manual' && (p.queue ?? []).some((h) => h.state === 'sent') && (
          <p className="text-xs text-muted-foreground">
            Hand the payment request to its cosigner from the Coordination card below, and import
            their answer there.
          </p>
        )}

        {sent ? (
          <p className="text-[10px] font-mono text-muted-foreground break-all">
            <Link to={`/explorer/tx/${p.txid}`} className="hover:text-primary">
              {p.txid}
            </Link>
          </p>
        ) : (
          <p className="flex items-center gap-1 text-[10px] text-muted-foreground">
            <span className="shrink-0">Payment ID</span>
            <span className="font-mono break-all">{p.txid}</span>
            <CopyButton text={p.txid} label="Copy payment ID" iconOnly />
          </p>
        )}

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
                onClick={() => setDeclineFor(p.txid)}
                disabled={busy === p.txid}
                className="px-3 py-2 rounded-lg border border-border hover:bg-muted/30 text-sm disabled:opacity-50 inline-flex items-center gap-2"
              >
                <X className="h-4 w-4" />
                Decline
              </button>
            </>
          )}
          {canAct && p.role === 'initiator' && (p.status === 'collecting' || p.status === 'ready' || p.status === 'invalid') && (
            <button
              type="button"
              onClick={() => cancelPayment(p.txid)}
              disabled={busy === p.txid}
              className="px-3 py-2 rounded-lg border border-border hover:bg-muted/30 text-sm disabled:opacity-50 inline-flex items-center gap-2"
            >
              {busy === p.txid && <Loader2 className="h-4 w-4 animate-spin" />}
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
              Send now
            </button>
          )}
        </div>
      </div>
    );
  };

  const current = proposals.filter((p) => p.status === 'incoming').concat(
    proposals.filter((p) => p.status !== 'incoming' && LIVE.has(p.status)),
  );
  const past = proposals.filter((p) => !LIVE.has(p.status));
  const decliningFrom = declining ? declining.fromNick || 'The proposer' : '';

  return (
    <div className="space-y-3">
      {err && <Alert tone="error">{err}</Alert>}
      {current.map(card)}
      {past.length > 0 && (
        <details>
          <summary className="cursor-pointer text-sm font-semibold text-muted-foreground hover:text-foreground">
            Past payments ({past.length})
          </summary>
          <div className="mt-3 space-y-3">{past.map(card)}</div>
        </details>
      )}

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

      {declining && (
        <DeclineModal
          title="Decline this payment?"
          body={`${decliningFrom} is told, and the request moves on to the next cosigner if there is one.`}
          recipient={declining.fromNick || 'the proposer'}
          confirmLabel="Decline payment"
          onDecline={async (reason) => {
            await rejectMsigProposal(wallet.tempId, declining.txid, reason || undefined);
            onChanged();
          }}
          onClose={() => setDeclineFor(null)}
        />
      )}
    </div>
  );
};

export default ProposalList;
