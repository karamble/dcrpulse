// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useEffect, useId, useMemo, useState } from 'react';
import { Loader2, Send } from 'lucide-react';
import { PassphraseModal } from '../PassphraseModal';
import { MsigWallet, msigMemberName, proposeMsigSpend } from '../../../services/msigApi';
import { parseDcrAmount } from '../../../utils/amounts';
import { apiError } from '../../../utils/apiError';
import { Alert } from '../../common/Alert';
import { CardHeader } from '../../common/CardHeader';

// A request expires after 288 blocks (about 24 hours), so no cosigner's
// window may be longer.
const TTL_CHOICES = [
  { label: '1 hour', secs: 3600 },
  { label: '6 hours', secs: 21600 },
  { label: '24 hours', secs: 86400 },
];

// ProposalComposePanel builds a payment from a shared wallet and sends it
// to the chosen cosigners for approval.
export const ProposalComposePanel = ({
  wallet,
  onProposed,
}: {
  wallet: MsigWallet;
  onProposed: () => void;
}) => {
  const ids = { address: useId(), amount: useId(), ttl: useId(), note: useId(), queue: useId() };
  const [address, setAddress] = useState('');
  const [amount, setAmount] = useState('');
  const [sendAll, setSendAll] = useState(false);
  const [note, setNote] = useState('');
  const [ttl, setTtl] = useState(86400);
  const [queue, setQueue] = useState<string[]>(() => wallet.peers.map((p) => p.uid));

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
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);

  const parsed = useMemo(() => parseDcrAmount(amount), [amount]);
  const manual = wallet.transport === 'manual';
  const needed = wallet.m - 1;
  const enough = queue.length >= needed;
  const valid = address.trim().length > 0 && (sendAll || parsed.error === null) && enough;

  const toggle = (uid: string) => {
    setQueue((prev) => (prev.includes(uid) ? prev.filter((u) => u !== uid) : [...prev, uid]));
  };

  const submit = async (passphrase: string) => {
    setBusy(true);
    setErr(null);
    try {
      await proposeMsigSpend(
        wallet.tempId,
        [{ address: address.trim(), amountAtoms: sendAll ? 0 : parsed.atoms }],
        sendAll,
        queue,
        note.trim(),
        manual ? 0 : ttl,
        passphrase,
      );
      setAddress('');
      setAmount('');
      setSendAll(false);
      setNote('');
      setAskPass(false);
      onProposed();
    } catch (e: any) {
      setErr(apiError(e, 'Could not create the payment'));
      throw e;
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="p-6 rounded-xl bg-gradient-card border border-border/50 space-y-4">
      <CardHeader icon={Send} title="Send from this wallet" as="h2" />

      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <div className="sm:col-span-2">
          <label htmlFor={ids.address} className="block text-sm font-medium mb-1">
            To address
          </label>
          <input
            id={ids.address}
            type="text"
            value={address}
            onChange={(e) => setAddress(e.target.value)}
            placeholder="Dc..."
            className="w-full px-3 py-2 rounded-lg bg-background border border-border font-mono text-sm focus:outline-none focus:border-primary"
          />
        </div>
        <div>
          <div className="flex items-center justify-between mb-1">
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
            onChange={(e) => setAmount(e.target.value)}
            disabled={sendAll}
            placeholder={sendAll ? 'Entire spendable balance' : '0.00000000'}
            className="w-full px-3 py-2 rounded-lg bg-background border border-border focus:outline-none focus:border-primary disabled:opacity-50"
          />
          {!sendAll && amount.trim() !== '' && parsed.error && (
            <p className="text-xs text-destructive mt-1">{parsed.error}</p>
          )}
        </div>
        {!manual && (
          <div>
            <label htmlFor={ids.ttl} className="block text-sm font-medium mb-1">
              Give cosigners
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
            Note for cosigners (optional)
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
        A payment request expires after 288 blocks (about 24 hours). Cosigners who have not
        signed by then have to be asked again with a new request.
      </p>

      <div>
        <p id={ids.queue} className="text-sm font-medium mb-2">
          Ask these cosigners, in order (need {needed})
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

      {err && <Alert tone="error">{err}</Alert>}

      <button
        type="button"
        onClick={() => setAskPass(true)}
        disabled={!valid || busy}
        className="px-4 py-2 rounded-lg bg-gradient-primary text-white font-semibold text-sm disabled:opacity-50 disabled:cursor-not-allowed inline-flex items-center gap-2"
      >
        {busy && <Loader2 className="h-4 w-4 animate-spin" />}
        Create payment
      </button>

      <PassphraseModal
        isOpen={askPass}
        title="Sign this payment"
        description="Your signature is added first, then the payment goes to your cosigners for approval."
        submitLabel="Sign and send"
        busyLabel="Signing..."
        onSubmit={submit}
        onClose={() => setAskPass(false)}
      />
    </div>
  );
};

export default ProposalComposePanel;
