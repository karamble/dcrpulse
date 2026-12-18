// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useEffect, useId, useMemo, useRef, useState } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { ArrowLeft, Check, Users } from 'lucide-react';
import {
  BisonrelayContact,
  getBisonrelayContacts,
  getBisonrelayStatus,
} from '../../../services/bisonrelayApi';
import { PassphraseModal } from '../PassphraseModal';
import { createMsigWallet, MsigInvitee } from '../../../services/msigApi';
import { apiError } from '../../../utils/apiError';
import { displayNick } from '../../bisonrelay/bisonrelayNick';
import { Alert } from '../../common/Alert';
import { useConfirm } from '../../common/DialogProvider';
import { passphraseRejected } from './passphraseRejected';
import { Modal } from '../../common/Modal';
import { CardHeader } from '../../common/CardHeader';
import { Spinner } from '../../common/Spinner';
import { shorten } from '../../../utils/text';

type Step = 'scheme' | 'cosigners' | 'review';

const stepTitles: Record<Step, string> = {
  scheme: 'Name and coordination',
  cosigners: 'Cosigners',
  review: 'Signatures and review',
};
const stepOrder: Step[] = ['scheme', 'cosigners', 'review'];

// SharedWalletCreateWizard collects the scheme and the cosigners, then
// sends the invites. The wallet passphrase creates a dedicated account
// whose extended public key is this wallet's contribution.
export const SharedWalletCreateWizard = ({
  onClose,
  onCreated,
}: {
  onClose: () => void;
  onCreated: () => void;
}) => {
  const ids = { title: useId(), name: useId(), required: useId(), transport: useId() };
  const navigate = useNavigate();
  const confirm = useConfirm();
  const [step, setStep] = useState<Step>('scheme');
  const stepHeading = useRef<HTMLHeadingElement | null>(null);
  const firstStep = useRef(true);
  const [label, setLabel] = useState('');
  const [required, setRequired] = useState(2);
  const [transport, setTransport] = useState<'' | 'manual'>('');
  const [labels, setLabels] = useState<string[]>(['']);
  const [contacts, setContacts] = useState<BisonrelayContact[] | null>(null);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [askPass, setAskPass] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const [contactsErr, setContactsErr] = useState<string | null>(null);
  const [brStage, setBrStage] = useState<'ready' | 'needs-setup' | 'unavailable' | null>(null);

  useEffect(() => {
    getBisonrelayStatus()
      .then((s) =>
        setBrStage(s.stage === 'ready' ? 'ready' : s.stage === 'needs-identity' ? 'needs-setup' : 'unavailable'),
      )
      .catch(() => setBrStage('unavailable'));
    getBisonrelayContacts()
      .then(setContacts)
      .catch((e) => {
        // Without a working Bison Relay this failure is expected; the
        // greyed relay card explains what to do, so the banner only
        // shows when the relay claims to be ready.
        setContacts([]);
        setContactsErr(apiError(e, 'Could not load contacts'));
      });
  }, []);

  const candidates = (contacts ?? [])
    .filter((c) => c.id?.identity)
    .sort((a, b) => displayNick(a).toLowerCase().localeCompare(displayNick(b).toLowerCase()));
  // The relay path needs a ready Bison Relay AND someone to invite.
  const brBlocked =
    brStage === 'needs-setup' ||
    brStage === 'unavailable' ||
    (brStage === 'ready' && contacts !== null && candidates.length === 0);
  const brBlockReason =
    brStage === 'needs-setup'
      ? 'Set up Bison Relay first'
      : brStage === 'unavailable'
        ? 'Bison Relay is not connected'
        : 'Key-exchange with a contact first';

  // While the relay is unusable, manual exchange is the only workable
  // choice; preselect it but keep the relay card visible so users learn
  // what unlocks it.
  useEffect(() => {
    if (brBlocked && transport === '') setTransport('manual');
  }, [brBlocked, transport]);

  const manual = transport === 'manual';
  const cleanLabels = labels.map((l) => l.trim()).filter((l) => l.length > 0);
  const labelsUnique = new Set(cleanLabels.map((l) => l.toLowerCase())).size === cleanLabels.length;
  const total = (manual ? cleanLabels.length : selected.size) + 1;
  // The threshold never exceeds the members picked, however many are removed later.
  const m = Math.min(Math.max(required, 1), total);
  const schemeValid = label.trim().length > 0 && label.length <= 64;
  const cosignersValid = manual
    ? cleanLabels.length >= 1 && labelsUnique && total <= 8
    : selected.size >= 1 && total <= 8;

  // Each step change moves focus to its heading, so a screen reader announces it.
  useEffect(() => {
    if (firstStep.current) {
      firstStep.current = false;
      return;
    }
    stepHeading.current?.focus();
  }, [step]);

  const invitees: MsigInvitee[] = useMemo(
    () =>
      manual
        ? cleanLabels.map((l) => ({ uid: '', nick: l }))
        : candidates
            .filter((c) => selected.has(c.id!.identity!))
            .map((c) => ({ uid: c.id!.identity!, nick: displayNick(c) })),
    [manual, labels, candidates, selected],
  );

  // Closing asks first once anything is filled in, so a stray Escape loses nothing.
  const dirty = label.trim() !== '' || selected.size > 0 || labels.some((l) => l.trim() !== '');
  const requestClose = async () => {
    if (
      dirty &&
      !(await confirm({
        title: 'Discard this shared wallet?',
        body: 'What you entered so far is lost.',
        confirmLabel: 'Discard',
        cancelLabel: 'Keep editing',
        tone: 'danger',
      }))
    ) {
      return;
    }
    onClose();
  };

  const toggle = (uid: string) => {
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(uid)) next.delete(uid);
      else next.add(uid);
      return next;
    });
  };

  const submit = async (passphrase: string) => {
    setErr(null);
    try {
      const rec = await createMsigWallet(label.trim(), m, invitees, transport, passphrase);
      setAskPass(false);
      onCreated();
      onClose();
      navigate(`/wallet/shared/${encodeURIComponent(rec.tempId)}${manual ? '#coordination' : ''}`);
    } catch (e: any) {
      if (passphraseRejected(e)) throw e;
      setAskPass(false);
      setErr(apiError(e, 'Could not send the invitations'));
    }
  };

  return (
    <>
      <Modal
        onClose={requestClose}
        labelledBy={ids.title}
        className="w-full max-w-2xl rounded-xl bg-card border border-border/50 shadow-xl max-h-[90vh] overflow-y-auto"
      >
        <CardHeader
          icon={Users}
          title={<span id={ids.title}>New shared wallet</span>}
          subtitle="Funds move only when enough cosigners approve."
          as="h2"
          className="p-6 border-b border-border/50"
        />

        <div className="p-6 space-y-5">
          <h3 ref={stepHeading} tabIndex={-1} className="text-base font-semibold focus:outline-none">
            Step {stepOrder.indexOf(step) + 1} of 3: {stepTitles[step]}
          </h3>
          {step === 'scheme' && (
            <>
              <div>
                <label htmlFor={ids.name} className="block text-sm font-medium mb-1">
                  Name
                </label>
                <input
                  id={ids.name}
                  type="text"
                  value={label}
                  maxLength={64}
                  onChange={(e) => setLabel(e.target.value)}
                  placeholder="Team treasury"
                  className="w-full px-3 py-2 rounded-lg bg-background border border-border focus:outline-none focus:border-primary"
                />
              </div>
              <div>
                <p id={ids.transport} className="block text-sm font-medium mb-1">
                  Coordination
                </p>
                <div role="radiogroup" aria-labelledby={ids.transport} className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                  <button
                    type="button"
                    role="radio"
                    aria-checked={!brBlocked && !manual}
                    onClick={() => !brBlocked && setTransport('')}
                    aria-disabled={brBlocked}
                    className={`px-3 py-2 rounded-lg border text-left ${
                      brBlocked
                        ? 'border-border opacity-60 cursor-not-allowed'
                        : !manual
                          ? 'border-primary bg-primary/10'
                          : 'border-border hover:bg-muted/30'
                    }`}
                  >
                    <span className="block text-sm font-medium">Bison Relay</span>
                    <span className="block text-xs text-muted-foreground mt-0.5">
                      Messages travel automatically between your contacts.
                    </span>
                  </button>
                  <button
                    type="button"
                    role="radio"
                    aria-checked={manual}
                    onClick={() => setTransport('manual')}
                    className={`px-3 py-2 rounded-lg border text-left ${
                      manual ? 'border-primary bg-primary/10' : 'border-border hover:bg-muted/30'
                    }`}
                  >
                    <span className="block text-sm font-medium">Manual exchange</span>
                    <span className="block text-xs text-muted-foreground mt-0.5">
                      You hand each message to your cosigners over any channel you trust.
                    </span>
                  </button>
                </div>
                {brBlocked && (
                  <p className="text-xs text-warning mt-2">
                    {brBlockReason}
                    {' - '}
                    <Link to="/br" className="underline hover:text-primary">
                      open Bison Relay
                    </Link>
                  </p>
                )}
              </div>
              <p className="text-xs text-muted-foreground">
                Creating the wallet adds a dedicated account to your wallet. Only that
                account's extended public key is shared with your cosigners; your other
                accounts stay private.
              </p>
            </>
          )}

          {step === 'cosigners' && manual && (
            <>
              <p className="text-sm text-muted-foreground">
                Name the people who hold the other keys. After the wallet is created you hand
                each of them their invitation from the Coordination card.
              </p>
              <div className="space-y-2">
                {labels.map((l, i) => (
                  <div key={i} className="flex items-center gap-2">
                    <input
                      type="text"
                      aria-label={`Cosigner ${i + 1} name`}
                      value={l}
                      maxLength={64}
                      onChange={(e) =>
                        setLabels((prev) => prev.map((v, vi) => (vi === i ? e.target.value : v)))
                      }
                      placeholder={`Cosigner ${i + 1}`}
                      className="flex-1 px-3 py-2 rounded-lg bg-background border border-border focus:outline-none focus:border-primary"
                    />
                    {labels.length > 1 && (
                      <button
                        type="button"
                        aria-label={`Remove cosigner ${i + 1}`}
                        onClick={() => setLabels((prev) => prev.filter((_, vi) => vi !== i))}
                        className="px-3 py-2 rounded-lg border border-border hover:bg-muted/30 text-sm"
                      >
                        Remove
                      </button>
                    )}
                  </div>
                ))}
                {cleanLabels.length < 7 && (
                  <button
                    type="button"
                    onClick={() => setLabels((prev) => [...prev, ''])}
                    className="px-3 py-2 rounded-lg border border-border hover:bg-muted/30 text-sm"
                  >
                    Add cosigner
                  </button>
                )}
              </div>
              {!labelsUnique && (
                <p className="text-xs text-destructive">Every cosigner needs a distinct name.</p>
              )}
              <p className="text-sm">
                <span className="font-semibold">{total} members</span>: you and {total - 1} cosigner
                {total - 1 === 1 ? '' : 's'}. You choose how many must sign in the next step.
              </p>
            </>
          )}

          {step === 'cosigners' && !manual && (
            <>
              <p className="text-sm text-muted-foreground">
                Pick the Bison Relay contacts who hold the other keys. They each confirm on their
                own dcrpulse before the wallet becomes usable.
              </p>
              {contacts === null ? (
                <div role="status" className="flex items-center gap-2 text-sm text-muted-foreground">
                  <Spinner className="h-4 w-4" /> Loading contacts...
                </div>
              ) : candidates.length === 0 ? (
                <p className="text-sm text-muted-foreground">
                  No Bison Relay contacts yet. Add a contact first.
                </p>
              ) : (
                <div
                  role="group"
                  aria-label="Bison Relay contacts"
                  className="max-h-72 overflow-y-auto rounded-lg border border-border/50 divide-y divide-border/50"
                >
                  {candidates.map((c) => {
                    const uid = c.id!.identity!;
                    const on = selected.has(uid);
                    const full = !on && total >= 8;
                    return (
                      <button
                        key={uid}
                        type="button"
                        onClick={() => !full && toggle(uid)}
                        role="checkbox"
                        aria-checked={on}
                        aria-disabled={full}
                        className={`w-full flex items-center gap-3 px-3 py-2 text-left ${
                          full ? 'opacity-50 cursor-not-allowed' : 'hover:bg-muted/30'
                        }`}
                      >
                        <span
                          className={`h-4 w-4 rounded border flex items-center justify-center ${
                            on ? 'bg-primary border-primary' : 'border-border'
                          }`}
                        >
                          {on && <Check className="h-3 w-3 text-primary-foreground" />}
                        </span>
                        <span className="flex-1 min-w-0">
                          <span className="block truncate">{displayNick(c)}</span>
                          <span className="block text-xs text-muted-foreground truncate">
                            {shorten(uid, 16, 0)}
                          </span>
                        </span>
                      </button>
                    );
                  })}
                </div>
              )}
              <p className="text-sm">
                <span className="font-semibold">{total} members</span>: you and {total - 1} cosigner
                {total - 1 === 1 ? '' : 's'}. You choose how many must sign in the next step.
                {total >= 8 && <span className="text-muted-foreground"> (8 members is the maximum)</span>}
              </p>
            </>
          )}

          {step === 'review' && (
            <>
              <div>
                <p id={ids.required} className="text-sm font-medium mb-2">
                  Signatures required
                </p>
                <div role="radiogroup" aria-labelledby={ids.required} className="flex flex-wrap gap-2">
                  {Array.from({ length: total }, (_, i) => i + 1).map((k) => (
                    <button
                      key={k}
                      type="button"
                      role="radio"
                      aria-checked={m === k}
                      onClick={() => setRequired(k)}
                      className={`h-9 min-w-9 px-3 rounded-lg border text-sm font-semibold ${
                        m === k ? 'border-primary bg-primary/10 text-primary' : 'border-border hover:bg-muted/30'
                      }`}
                    >
                      {k}
                    </button>
                  ))}
                </div>
                <p className="text-sm mt-2">
                  Any {m} of {total} members can spend.
                </p>
              </div>
              {m === 1 && (
                <Alert tone="warning">
                  Any one member can spend alone. Pick at least 2 to require agreement.
                </Alert>
              )}
              {m === total && (
                <Alert tone="warning">
                  Every member must sign. If one member loses their key or stops answering, the funds
                  cannot be spent.
                </Alert>
              )}
              <div className="p-4 rounded-lg bg-background border border-border/50 space-y-2 text-sm">
                <div className="flex justify-between gap-3">
                  <span className="text-muted-foreground">Name</span>
                  <span className="font-medium truncate">{label}</span>
                </div>
                <div className="flex justify-between gap-3">
                  <span className="text-muted-foreground">Coordination</span>
                  <span className="font-medium">{manual ? 'Manual exchange' : 'Bison Relay'}</span>
                </div>
                <div>
                  <span className="text-muted-foreground">Members</span>
                  <ul className="mt-1 space-y-1">
                    <li>You</li>
                    {invitees.map((p) => (
                      <li key={p.uid || p.nick} className="truncate">{p.nick}</li>
                    ))}
                  </ul>
                </div>
              </div>
              <div className="text-sm space-y-1">
                <p className="font-medium">What happens next</p>
                <ol className="list-decimal pl-5 space-y-1 text-muted-foreground">
                  <li>
                    {manual
                      ? 'You hand each cosigner their invitation, and they accept.'
                      : 'Each cosigner accepts.'}
                  </li>
                  <li>You check their keys and sign.</li>
                  <li>Everyone compares the 16-word fingerprint and confirms.</li>
                </ol>
              </div>
              <p className="text-xs text-muted-foreground">
                {manual
                  ? 'Creating the wallet adds the dedicated account and prepares an invitation for each cosigner on the Coordination card. Receive addresses appear once every cosigner has confirmed; do not send funds before then.'
                  : 'Sending the invitations creates the dedicated account in your wallet. Receive addresses appear once every cosigner has confirmed; do not send funds before then.'}
              </p>
            </>
          )}

          {err && <Alert tone="error">{err}</Alert>}
          {contactsErr && brStage === 'ready' && <Alert tone="error">{contactsErr}</Alert>}
        </div>

        <div className="p-6 border-t border-border/50 flex items-center justify-between">
          <button
            type="button"
            onClick={step === 'scheme' ? requestClose : () => setStep(step === 'review' ? 'cosigners' : 'scheme')}
            className="px-4 py-2 rounded-lg border border-border hover:bg-muted/30 text-sm inline-flex items-center gap-2"
          >
            {step !== 'scheme' && <ArrowLeft className="h-4 w-4" />}
            {step === 'scheme' ? 'Cancel' : 'Back'}
          </button>
          {step === 'review' ? (
            <button
              type="button"
              onClick={() => setAskPass(true)}
              className="px-4 py-2 rounded-lg bg-gradient-primary text-white font-semibold text-sm inline-flex items-center gap-2"
            >
              {manual ? 'Create wallet' : 'Send invitations'}
            </button>
          ) : (
            <button
              type="button"
              onClick={() => setStep(step === 'scheme' ? 'cosigners' : 'review')}
              disabled={step === 'scheme' ? !schemeValid : !cosignersValid}
              className="px-4 py-2 rounded-lg bg-gradient-primary text-white font-semibold text-sm disabled:opacity-50 disabled:cursor-not-allowed"
            >
              Continue
            </button>
          )}
        </div>
      </Modal>

      <PassphraseModal
        isOpen={askPass}
        title="Create the shared wallet"
        description="Your wallet passphrase creates this wallet's dedicated account. Only the account's extended public key is shared with cosigners."
        submitLabel="Create and invite"
        busyLabel="Creating..."
        onSubmit={submit}
        onClose={() => setAskPass(false)}
      />
    </>
  );
};

export default SharedWalletCreateWizard;
