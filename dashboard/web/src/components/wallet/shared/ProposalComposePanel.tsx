// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useEffect, useId, useMemo, useState, type ReactNode } from 'react';
import { Check, Loader2, Send, X } from 'lucide-react';
import { PassphraseModal } from '../PassphraseModal';
import { AddressGroups } from '../../AddressGroups';
import {
  MsigSpendPreview,
  MsigWallet,
  msigMemberName,
  previewMsigSpend,
  proposeMsigSpend,
} from '../../../services/msigApi';
import { validateAddress } from '../../../services/api';
import { formatAtomsDcr, parseDcrAmount } from '../../../utils/amounts';
import { apiError } from '../../../utils/apiError';
import { formatDuration } from '../../../utils/date';
import { useLatestRequest } from '../../../hooks/useLatestRequest';
import { Alert } from '../../common/Alert';
import { CardHeader } from '../../common/CardHeader';
import { passphraseRejected } from './passphraseRejected';

// A request lives about 24 hours, so one cosigner's window is at most 6
// hours, leaving time to ask the next; the backend refuses longer ones.
const TTL_CHOICES = [
  { label: '15 minutes', secs: 900 },
  { label: '1 hour', secs: 3600 },
  { label: '6 hours', secs: 21600 },
];

const VALIDATE_DEBOUNCE_MS = 400;
const PREVIEW_DEBOUNCE_MS = 500;

type AddressCheck = { state: 'idle' | 'checking' | 'valid' } | { state: 'invalid'; message: string };
type Preview =
  | { state: 'idle' | 'loading' }
  | { state: 'ready'; data: MsigSpendPreview }
  | { state: 'error'; message: string };

const SummaryRow = ({ label, children }: { label: string; children: ReactNode }) => (
  <div className="flex justify-between gap-3">
    <span className="text-muted-foreground">{label}</span>
    <span className="text-right">{children}</span>
  </div>
);

// ProposalComposePanel builds a payment from a shared wallet and sends it
// to the chosen cosigners for approval.
export const ProposalComposePanel = ({
  wallet,
  spendableAtoms,
  expiry = {},
  onProposed,
}: {
  wallet: MsigWallet;
  // spendableAtoms is the balance not already committed to a pending payment.
  spendableAtoms?: number;
  // expiry is how many blocks a request lives and the network's seconds per block.
  expiry?: { blocks?: number; blockSeconds?: number };
  onProposed: () => void;
}) => {
  const ids = { address: useId(), amount: useId(), ttl: useId(), note: useId(), queue: useId() };
  const [address, setAddress] = useState('');
  const [amount, setAmount] = useState('');
  const [sendAll, setSendAll] = useState(false);
  const [note, setNote] = useState('');
  const [ttl, setTtl] = useState(21600);
  const [queue, setQueue] = useState<string[]>(() => wallet.peers.map((p) => p.uid));
  const [addrCheck, setAddrCheck] = useState<AddressCheck>({ state: 'idle' });
  const [preview, setPreview] = useState<Preview>({ state: 'idle' });
  const [success, setSuccess] = useState<string | null>(null);
  const validation = useLatestRequest();
  const previewing = useLatestRequest();

  // The record's peer list can grow (a re-announced roster fills in
  // missing cosigners) or lose entries; keep the queue inside it while
  // preserving the chosen order.
  useEffect(() => {
    const current = new Set(wallet.peers.map((p) => p.uid));
    setQueue((prev) => {
      const kept = prev.filter((uid) => current.has(uid));
      const added = wallet.peers.map((p) => p.uid).filter((uid) => !prev.includes(uid));
      return [...kept, ...added];
    });
  }, [wallet.peers]);
  const [askPass, setAskPass] = useState(false);
  const [confirmedPreview, setConfirmedPreview] = useState<MsigSpendPreview | null>(null);
  const [err, setErr] = useState<string | null>(null);

  const parsed = useMemo(() => parseDcrAmount(amount), [amount]);
  const manual = wallet.transport === 'manual';
  const needed = wallet.m - 1;
  const singleSig = needed <= 0;
  const enough = singleSig || queue.length >= needed;
  const recipient = address.trim();
  const amountOk = sendAll || parsed.error === null;

  // The address is checked against the node as it is typed, after a pause.
  useEffect(() => {
    if (!recipient) {
      validation.cancel();
      setAddrCheck({ state: 'idle' });
      return;
    }
    setAddrCheck({ state: 'checking' });
    const current = validation.start();
    const timer = window.setTimeout(async () => {
      try {
        const r = await validateAddress(recipient);
        if (!current()) return;
        setAddrCheck(r.isValid ? { state: 'valid' } : { state: 'invalid', message: 'Not a Decred address for this network' });
      } catch {
        if (current()) setAddrCheck({ state: 'invalid', message: 'Could not check the address' });
      }
    }, VALIDATE_DEBOUNCE_MS);
    return () => window.clearTimeout(timer);
  }, [recipient, validation]);

  // Once the payment is complete, the backend builds it without signing, so
  // the fee and total are known before the passphrase.
  const atoms = sendAll ? 0 : parsed.atoms;
  const ready = addrCheck.state === 'valid' && amountOk;
  useEffect(() => {
    if (!ready) {
      previewing.cancel();
      setPreview({ state: 'idle' });
      return;
    }
    setPreview({ state: 'loading' });
    const current = previewing.start();
    const timer = window.setTimeout(async () => {
      try {
        const data = await previewMsigSpend(wallet.tempId, [{ address: recipient, amountAtoms: atoms }], sendAll);
        if (current()) setPreview({ state: 'ready', data });
      } catch (e: any) {
        if (current()) setPreview({ state: 'error', message: apiError(e, 'Could not work out the fee') });
      }
    }, PREVIEW_DEBOUNCE_MS);
    return () => window.clearTimeout(timer);
  }, [ready, recipient, atoms, sendAll, wallet.tempId, spendableAtoms, previewing]);

  const valid = ready && enough && preview.state === 'ready';
  const names = queue.map((uid) => msigMemberName(wallet.peers.find((p) => p.uid === uid) ?? { uid }));
  const ttlLabel = TTL_CHOICES.find((c) => c.secs === ttl)?.label ?? '';
  const lifetime =
    expiry.blocks && expiry.blockSeconds ? formatDuration(expiry.blocks * expiry.blockSeconds) : null;

  const toggle = (uid: string) => {
    setQueue((prev) => (prev.includes(uid) ? prev.filter((u) => u !== uid) : [...prev, uid]));
  };

  const submit = async (passphrase: string) => {
    setErr(null);
    if (!confirmedPreview) {
      setAskPass(false);
      setErr('Review the payment preview before signing.');
      return;
    }
    try {
      const prop = await proposeMsigSpend(
        wallet.tempId,
        [{ address: recipient, amountAtoms: atoms }],
        sendAll,
        singleSig ? [] : queue,
        note.trim(),
        singleSig || manual ? 0 : ttl,
        passphrase,
        {
          expectedTotalAtoms: confirmedPreview.totalAtoms,
          expectedFeeAtoms: confirmedPreview.feeAtoms,
        },
      );
      if (singleSig || prop?.status === 'broadcast' || prop?.status === 'confirmed') {
        setSuccess('Payment signed and broadcast.');
      } else if (names.length > 0) {
        setSuccess(
          manual
            ? `Payment created. Hand it to ${names[0]} from the Coordination card.`
            : `Payment created. It went to ${names[0]} for approval.`,
        );
      } else {
        setSuccess('Payment created.');
      }
      setAddress('');
      setAmount('');
      setSendAll(false);
      setNote('');
      setConfirmedPreview(null);
      setAskPass(false);
      onProposed();
    } catch (e: any) {
      if (passphraseRejected(e)) throw e;
      setConfirmedPreview(null);
      setAskPass(false);
      setErr(apiError(e, 'Could not create the payment'));
    }
  };

  const sweep = preview.state === 'ready' ? preview.data.outputs.find((o) => !o.isChange) : undefined;
  const modalSweep = confirmedPreview?.outputs.find((o) => !o.isChange);

  return (
    <div className="p-6 rounded-xl bg-gradient-card border border-border/50 space-y-4">
      <CardHeader icon={Send} title="Send from this wallet" as="h2" />

      {success && (
        <Alert tone="success" role="status">
          {success}
        </Alert>
      )}

      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <div className="sm:col-span-2">
          <label htmlFor={ids.address} className="block text-sm font-medium mb-1">
            To address
          </label>
          <input
            id={ids.address}
            type="text"
            value={address}
            onChange={(e) => {
              setAddress(e.target.value);
              setSuccess(null);
            }}
            placeholder="Ds... or Dc..."
            className="w-full px-3 py-2 rounded-lg bg-background border border-border font-mono text-sm focus:outline-none focus:border-primary"
          />
          {addrCheck.state === 'valid' && (
            <p className="mt-1 text-xs text-success flex items-center gap-1">
              <Check className="h-3 w-3" aria-hidden="true" />
              Valid address
            </p>
          )}
          {addrCheck.state === 'invalid' && (
            <p className="mt-1 text-xs text-destructive flex items-center gap-1">
              <X className="h-3 w-3" aria-hidden="true" />
              {addrCheck.message}
            </p>
          )}
          <p className="mt-1 text-xs text-muted-foreground">Plain Ds or Dc addresses only.</p>
        </div>
        <div>
          <div className="flex items-center justify-between gap-2 mb-1 flex-wrap">
            <label htmlFor={ids.amount} className="block text-sm font-medium">
              Amount (DCR)
            </label>
            <label className="flex items-center gap-2 text-sm text-muted-foreground">
              <input
                type="checkbox"
                checked={sendAll}
                onChange={(e) => setSendAll(e.target.checked)}
                className="accent-primary"
              />
              Send all
            </label>
          </div>
          <input
            id={ids.amount}
            type="text"
            inputMode="decimal"
            value={sendAll ? '' : amount}
            onChange={(e) => {
              setAmount(e.target.value);
              setSuccess(null);
            }}
            disabled={sendAll}
            placeholder={sendAll ? 'Entire spendable balance' : '0.00000000'}
            className="w-full px-3 py-2 rounded-lg bg-background border border-border focus:outline-none focus:border-primary disabled:opacity-50"
          />
          {!sendAll && amount.trim() !== '' && parsed.error && (
            <p className="text-xs text-destructive mt-1">{parsed.error}</p>
          )}
          {spendableAtoms !== undefined && (
            <p className="text-xs text-muted-foreground mt-1">Available: {formatAtomsDcr(spendableAtoms)}</p>
          )}
          {sendAll && (
            <p className="text-xs text-muted-foreground mt-1">
              Sends everything not already committed to a pending payment, minus the fee.
            </p>
          )}
        </div>
        {!manual && !singleSig && (
          <div>
            <label htmlFor={ids.ttl} className="block text-sm font-medium mb-1">
              Time each cosigner has to answer
            </label>
            <select
              id={ids.ttl}
              value={ttl}
              onChange={(e) => setTtl(Number(e.target.value))}
              className="w-full px-3 py-2 rounded-lg bg-background border border-border focus:outline-none focus:border-primary"
            >
              {TTL_CHOICES.map((c) => (
                <option key={c.secs} value={c.secs}>{c.label}</option>
              ))}
            </select>
            <p className="text-xs text-muted-foreground mt-1">
              After this, the request moves to the next cosigner.
            </p>
          </div>
        )}
        <div className="sm:col-span-2">
          <label htmlFor={ids.note} className="block text-sm font-medium mb-1">
            {singleSig ? 'Note (optional)' : 'Note for cosigners (optional)'}
          </label>
          <input
            id={ids.note}
            type="text"
            value={note}
            maxLength={200}
            onChange={(e) => setNote(e.target.value)}
            placeholder="What is this payment for?"
            className="w-full px-3 py-2 rounded-lg bg-background border border-border focus:outline-none focus:border-primary"
          />
        </div>
      </div>

      <p className="text-xs text-muted-foreground">
        {singleSig
          ? 'Only 1 signature is required on this shared wallet: signing sends the payment to the network right away without asking cosigners.'
          : manual
            ? lifetime
              ? `Hand the request over and import the answers within about ${lifetime}, or it expires.`
              : 'Hand the request over and import the answers soon, or it expires.'
            : lifetime
              ? `A payment request expires about ${lifetime} after you create it. If it has not collected ${wallet.m} signatures by then, create it again.`
              : `A payment request expires if it does not collect ${wallet.m} signatures in time. Create it again then.`}
      </p>

      {!singleSig && (
        <div>
          <p id={ids.queue} className="text-sm font-medium">
            Who to ask, in order
          </p>
          <p className="text-xs text-muted-foreground mb-2">
            {manual
              ? `The request goes to the first person. If they decline, it moves to the next. You need ${needed}; extra people are backups.`
              : `The request goes to the first person. If they decline or do not answer in time, it moves to the next. You need ${needed}; extra people are backups.`}
          </p>
          <div role="group" aria-labelledby={ids.queue} className="space-y-1">
            {wallet.peers.map((p) => {
              const pos = queue.indexOf(p.uid);
              const name = msigMemberName(p);
              return (
                <button
                  key={p.uid}
                  type="button"
                  onClick={() => toggle(p.uid)}
                  aria-pressed={pos >= 0}
                  aria-label={pos >= 0 ? `Ask ${name}, number ${pos + 1}` : `Ask ${name}`}
                  className="w-full flex items-center gap-3 px-3 py-2 rounded-lg border border-border/50 hover:bg-muted/30 text-left"
                >
                  <span
                    className={`h-5 w-5 shrink-0 rounded-full border text-[10px] font-semibold flex items-center justify-center ${
                      pos >= 0 ? 'bg-primary border-primary text-primary-foreground' : 'border-border'
                    }`}
                  >
                    {pos >= 0 ? pos + 1 : ''}
                  </span>
                  <span className="flex-1 min-w-0 truncate text-sm">{name}</span>
                </button>
              );
            })}
          </div>
          {!enough && (
            <p className="text-xs text-destructive mt-2">
              Pick at least {needed} cosigner{needed === 1 ? '' : 's'} so the payment can reach{' '}
              {wallet.m} signatures.
            </p>
          )}
        </div>
      )}

      {preview.state === 'loading' && (
        <p role="status" className="text-sm text-muted-foreground flex items-center gap-2">
          <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" />
          Working out the fee...
        </p>
      )}
      {preview.state === 'ready' && (
        <div className="p-4 rounded-lg bg-background border border-border/50 space-y-1 text-sm">
          {sendAll && sweep && <SummaryRow label="Sends">{formatAtomsDcr(sweep.atoms)}</SummaryRow>}
          <SummaryRow label="Network fee">{formatAtomsDcr(preview.data.feeAtoms)}</SummaryRow>
          <SummaryRow label="Total from the shared funds">
            <span className="font-semibold">{formatAtomsDcr(preview.data.totalAtoms)}</span>
          </SummaryRow>
        </div>
      )}
      {preview.state === 'error' && (
        <Alert tone="warning" size="sm">
          {preview.message}
        </Alert>
      )}

      {err && <Alert tone="error">{err}</Alert>}

      <button
        type="button"
        onClick={() => {
          if (preview.state !== 'ready') return;
          setConfirmedPreview(preview.data);
          setAskPass(true);
        }}
        disabled={!valid}
        className="px-4 py-2 rounded-lg bg-gradient-primary text-white font-semibold text-sm disabled:opacity-50 disabled:cursor-not-allowed inline-flex items-center gap-2"
      >
        Review and sign
      </button>

      <PassphraseModal
        isOpen={askPass}
        title="Sign this payment"
        description={
          singleSig
            ? 'Only 1 signature is required: signing broadcasts this payment immediately without cosigner approval.'
            : 'Your signature is added first, then the payment goes to your cosigners for approval.'
        }
        submitLabel="Sign and send"
        busyLabel="Signing..."
        onSubmit={submit}
        onClose={() => {
          setConfirmedPreview(null);
          setAskPass(false);
        }}
      >
        {confirmedPreview && (
          <div className="space-y-3 p-4 rounded-lg bg-background border border-border text-sm">
            <div className="space-y-1">
              <p className="text-muted-foreground">To</p>
              <AddressGroups value={recipient} wrap className="text-xs" />
            </div>
            <SummaryRow label="Amount">
              {sendAll ? `Everything available (${formatAtomsDcr(modalSweep?.atoms ?? 0)})` : formatAtomsDcr(atoms)}
            </SummaryRow>
            <SummaryRow label="Network fee">{formatAtomsDcr(confirmedPreview.feeAtoms)}</SummaryRow>
            <SummaryRow label="Total from the shared funds">
              <span className="font-semibold">{formatAtomsDcr(confirmedPreview.totalAtoms)}</span>
            </SummaryRow>
            {!singleSig && <SummaryRow label="Asked in order">{names.join(', then ')}</SummaryRow>}
            {!singleSig && !manual && <SummaryRow label="Each has">{ttlLabel} to answer</SummaryRow>}
            {note.trim() && <SummaryRow label="Note">{note.trim()}</SummaryRow>}
          </div>
        )}
      </PassphraseModal>
    </div>
  );
};

export default ProposalComposePanel;
