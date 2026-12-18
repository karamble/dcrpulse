// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { Check } from 'lucide-react';
import { MsigWallet, msigMemberName } from '../../../services/msigApi';

type StepState = 'done' | 'current' | 'waiting';

interface Step {
  title: string;
  detail?: string;
}

const names = (list: string[]) => list.join(', ');

// The step each status stands at, per role.
const initiatorStep: Record<string, number> = { inviting: 1, reviewing: 2, activating: 3 };
const cosignerStep: Record<string, number> = { invited: 0, accepted: 1, confirming: 2, attested: 3, pending_import: 4 };

// stepsFor lists the setup steps for this member's role and the index of the
// current one, with the detail naming who that step waits for.
const stepsFor = (rec: MsigWallet, canAct: boolean): { steps: Step[]; current: number } => {
  const peers = rec.peers ?? [];
  if (rec.role === 'initiator') {
    const joined = peers.filter((p) => p.xpub);
    const notJoined = peers.filter((p) => !p.xpub).map(msigMemberName);
    const unconfirmed = peers.filter((p) => !p.attestSig).map(msigMemberName);
    const current = initiatorStep[rec.status] ?? 0;
    return {
      current,
      steps: [
        { title: 'Invitations sent' },
        {
          title: 'Cosigners join',
          detail:
            current === 1
              ? `${joined.length} of ${peers.length} joined. Waiting for ${names(notJoined)}.`
              : undefined,
        },
        {
          title: 'You check the keys and sign',
          detail: current === 2 ? 'Everyone has joined. Check their keys below, then sign.' : undefined,
        },
        {
          title: 'Cosigners compare and confirm',
          detail:
            current === 3
              ? `Compare the 16 words below with every cosigner.${
                  unconfirmed.length > 0 ? ` Waiting for ${names(unconfirmed)}.` : ''
                }`
              : undefined,
        },
        { title: 'Ready to receive' },
      ],
    };
  }
  const initiator = peers.find((p) => p.uid === rec.initiatorUid) ?? peers[0];
  const initiatorName = initiator ? msigMemberName(initiator) : 'the initiator';
  const unheard = peers.filter((p) => !p.attestSig).map(msigMemberName);
  const current = cosignerStep[rec.status] ?? 0;
  return {
    current,
    steps: [
      { title: 'You join', detail: current === 0 ? 'Accept or decline the invitation.' : undefined },
      {
        title: `${initiatorName} checks the keys and signs`,
        detail: current === 1 ? `Waiting for everyone to join and for ${initiatorName} to sign.` : undefined,
      },
      {
        title: 'You compare and confirm',
        detail: current === 2 ? 'Compare the 16-word fingerprint below, then confirm.' : undefined,
      },
      {
        title: 'Everyone confirms',
        detail:
          current === 3
            ? unheard.length > 0
              ? `Waiting to hear from ${names(unheard)}.`
              : "Waiting for everyone's confirmations to arrive from any member."
            : undefined,
      },
      {
        title: 'Ready to receive',
        detail:
          current === 4
            ? canAct
              ? "Importing the wallet's addresses."
              : 'Switch to this wallet to finish.'
            : undefined,
      },
    ],
  };
};

// SetupProgress shows where a shared wallet's setup stands, for this member's
// role, and who each open step waits for.
export const SetupProgress = ({ rec, canAct }: { rec: MsigWallet; canAct: boolean }) => {
  const { steps, current } = stepsFor(rec, canAct);
  return (
    <ol className="space-y-3" aria-label="Setup steps">
      {steps.map((step, i) => {
        const state: StepState = i < current ? 'done' : i === current ? 'current' : 'waiting';
        return (
          <li key={step.title} aria-current={state === 'current' ? 'step' : undefined} className="flex items-start gap-3">
            <span
              className={`mt-0.5 h-6 w-6 shrink-0 rounded-full border text-xs font-semibold flex items-center justify-center ${
                state === 'done'
                  ? 'bg-success/10 border-success/30 text-success'
                  : state === 'current'
                    ? 'bg-primary border-primary text-primary-foreground'
                    : 'border-border text-muted-foreground'
              }`}
              aria-hidden="true"
            >
              {state === 'done' ? <Check className="h-3.5 w-3.5" /> : i + 1}
            </span>
            <div className="min-w-0">
              <p className={`text-sm ${state === 'waiting' ? 'text-muted-foreground' : 'font-medium'}`}>
                {step.title}
                {state === 'done' && <span className="sr-only"> (done)</span>}
              </p>
              {step.detail && <p className="text-xs text-muted-foreground">{step.detail}</p>}
            </div>
          </li>
        );
      })}
    </ol>
  );
};
