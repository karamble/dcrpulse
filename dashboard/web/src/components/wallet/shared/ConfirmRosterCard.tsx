// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useId, useState } from 'react';
import { ShieldCheck } from 'lucide-react';
import { KeyEnds } from '../../AddressGroups';
import { PassphraseModal } from '../PassphraseModal';
import { Alert } from '../../common/Alert';
import { apiError } from '../../../utils/apiError';
import { passphraseRejected } from './passphraseRejected';
import { CardHeader } from '../../common/CardHeader';
import { KeySetFingerprint } from './KeySetFingerprint';
import {
  MsigWallet,
  activateMsigRound,
  confirmMsigRoster,
  msigMemberName,
} from '../../../services/msigApi';

// ConfirmRosterCard is the checkpoint between "every key is in" and "this
// wallet can hold money": no receive address is handed out until the user
// signs the assembled key set. The fingerprint hashes that key set, so every
// cosigner's card shows the same words.
export const ConfirmRosterCard = ({
  rec,
  fingerprint,
  canAct,
  onDone,
}: {
  rec: MsigWallet;
  fingerprint?: string[];
  canAct: boolean;
  onDone: () => void;
}) => {
  const [open, setOpen] = useState(false);
  const [checked, setChecked] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const checkId = useId();

  // Reviewing is the initiator's turn, confirming the cosigner's.
  const isInitiator = rec.status === 'reviewing';
  const words = fingerprint ?? [];
  const hasWords = words.length > 0;
  const peers = rec.peers ?? [];
  const initiator = peers.find((p) => p.uid === rec.initiatorUid)?.nick || peers[0]?.nick || 'the initiator';
  const keys = [
    ...(rec.ownHd?.xpub ? [{ nick: 'You', xpub: rec.ownHd.xpub, self: true }] : []),
    ...peers.map((p) => ({
      nick: msigMemberName(p),
      xpub: p.xpub || '',
      self: false,
    })),
  ];

  // Cosigners compare the words; the initiator signs first, before anyone has them.
  const compares = !isInitiator;
  const copy = isInitiator
    ? {
        title: 'Sign the key set',
        body: 'Everyone has joined. Check the keys below, then sign the key set. Your cosigners get it once you sign, and everyone then compares its 16-word fingerprint before the wallet can receive funds.',
        note: '',
        check: '',
        button: 'Sign the key set',
      }
    : {
        title: 'Check who holds the keys',
        body: `Any ${rec.m} of these ${rec.n} keys can spend from ${rec.label}. Before this wallet can receive funds, every member signs this exact list.`,
        note: `Call or meet each cosigner, not through ${initiator}, and read these 16 words to each other. They must match word for word. The words are not a seed. Never type them anywhere.`,
        check: 'I compared all 16 words with every cosigner, and they match.',
        button: 'Confirm and sign',
      };

  const submit = async (passphrase: string) => {
    setErr(null);
    try {
      if (isInitiator) {
        await activateMsigRound(rec.tempId, passphrase);
      } else {
        await confirmMsigRoster(rec.tempId, passphrase);
      }
      setOpen(false);
      onDone();
    } catch (e: any) {
      if (passphraseRejected(e)) throw e;
      setOpen(false);
      setErr(apiError(e, 'Could not sign the key set'));
    }
  };

  return (
    <div className="p-6 rounded-xl bg-gradient-card border border-border/40 space-y-4">
      <CardHeader icon={ShieldCheck} title={copy.title} subtitle={copy.body} as="h2" />

      <ul className="space-y-2">
        {keys.map((k, i) => (
          <li
            key={`${k.nick}-${i}`}
            className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-1 sm:gap-3 p-2 rounded-lg bg-background/40 border border-border/40"
          >
            <span className="text-sm truncate min-w-0">{k.nick}</span>
            <span className="text-xs text-muted-foreground sm:shrink-0">
              {k.xpub ? <KeyEnds value={k.xpub} /> : 'no key'}
            </span>
          </li>
        ))}
      </ul>

      {compares &&
        (hasWords ? (
          <KeySetFingerprint words={words} note={copy.note} />
        ) : (
          <Alert tone="warning">
            The 16-word fingerprint did not load. Refresh the page before you confirm.
          </Alert>
        ))}

      {err && <Alert tone="error">{err}</Alert>}

      {canAct && (
        <>
          {compares && hasWords && (
            <label htmlFor={checkId} className="flex items-start gap-2 text-sm">
              <input
                id={checkId}
                type="checkbox"
                checked={checked}
                onChange={(e) => setChecked(e.target.checked)}
                className="accent-primary mt-0.5"
              />
              <span>{copy.check}</span>
            </label>
          )}
          <button
            type="button"
            onClick={() => setOpen(true)}
            disabled={compares && (!hasWords || !checked)}
            className="px-4 py-2 rounded-lg bg-gradient-primary text-white font-semibold text-sm disabled:opacity-50 disabled:cursor-not-allowed"
          >
            {copy.button}
          </button>
        </>
      )}

      <PassphraseModal
        isOpen={open}
        title={isInitiator ? 'Sign the key set' : 'Confirm the key set'}
        description="Your wallet passphrase unlocks this wallet's account key, which signs the key set."
        submitLabel={copy.button}
        busyLabel="Signing..."
        onSubmit={submit}
        onClose={() => setOpen(false)}
      />
    </div>
  );
};
