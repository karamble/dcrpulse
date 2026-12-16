// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import type { ReactNode } from 'react';
import { Phone, PhoneOff, Users } from 'lucide-react';
import { AuthorAvatar } from '../../AuthorAvatar';
import type { CallPhase } from '../callPhase';
import { btn } from '../ui';
import type { CallPeer } from './participants';
import { Alert } from '../../../common/Alert';

// CallFace is the other party's avatar and name, or the room when there is no
// single other party. pulse rings it while the call is still ringing.
export const CallFace = ({
  peer,
  roomName,
  pulse,
  icon,
}: {
  peer: CallPeer | null;
  roomName?: string;
  pulse?: boolean;
  icon?: ReactNode;
}) => (
  <div className="flex flex-col items-center gap-3">
    <div className="relative">
      {pulse && (
        <span className="absolute inset-0 rounded-full bg-primary/30 animate-ping" aria-hidden />
      )}
      {peer ? (
        <span className="relative block rounded-full ring-4 ring-primary/20">
          <AuthorAvatar uid={peer.uid} nick={peer.name} avatarB64={peer.avatar} size="lg" />
        </span>
      ) : (
        <span className="relative flex h-16 w-16 items-center justify-center rounded-full bg-primary/15 text-primary ring-4 ring-primary/10">
          {icon ?? <Users className="h-7 w-7" />}
        </span>
      )}
    </div>
    {(peer || roomName) && (
      <p className="max-w-full truncate text-lg font-semibold text-foreground">
        {peer ? peer.name : roomName}
      </p>
    )}
  </div>
);

const WAITING: Record<string, { title: string; detail: string; action: string }> = {
  ringing: {
    title: 'Ringing…',
    detail: 'Waiting for them to answer. Audio starts by itself once they do.',
    action: 'Hang up',
  },
  'awaiting-host': {
    title: 'Connecting…',
    detail: 'Waiting for the caller to send the keys for this call.',
    action: 'Leave',
  },
  connecting: {
    title: 'Connecting…',
    detail: 'Joining the call now.',
    action: 'Leave',
  },
  joining: {
    title: 'Joining the room…',
    detail: 'Bison Relay does not join rooms on its own, so we are asking for you.',
    action: 'Leave',
  },
  'not-joined': {
    title: 'Not in this room',
    detail: 'Joining did not go through. Try again from here.',
    action: 'Back',
  },
};

// waitingText is what a waiting phase says; answeredBy changes the wording once
// the other side has picked up.
const waitingText = (phase: CallPhase, answeredBy: string | null) => {
  const w = WAITING[phase] ?? WAITING.connecting;
  if (phase === 'ringing' && answeredBy) {
    return { ...w, title: 'Answered', detail: `${answeredBy} answered. Connecting…` };
  }
  if (phase === 'connecting' && answeredBy) {
    return { ...w, detail: `${answeredBy} answered. Joining the call now.` };
  }
  return w;
};

// CallWaitingScreen stands in for the call until Bison Relay has joined us:
// there is no audio yet, so it shows the wait for what it is.
export const CallWaitingScreen = ({
  phase,
  answeredBy,
  waitedTooLong,
  err,
  rv,
  peer,
  roomName,
  onJoin,
  onAction,
}: {
  phase: CallPhase;
  answeredBy: string | null;
  waitedTooLong: boolean;
  err: string | null;
  rv: string;
  peer: CallPeer | null;
  roomName?: string;
  onJoin: () => void;
  // onAction hangs up, leaves, or goes back, as the phase's button says.
  onAction: () => void;
}) => {
  const w = waitingText(phase, answeredBy);
  const back = phase === 'not-joined';
  return (
    <div className="rounded-2xl bg-gradient-card border border-border/50 px-5 py-8 sm:py-12 flex flex-col items-center text-center gap-5">
      <CallFace
        peer={peer}
        roomName={roomName}
        pulse={phase === 'ringing' && !answeredBy}
        icon={<Phone className="h-7 w-7" />}
      />
      <div className="space-y-1.5 max-w-sm">
        <h3 className="text-base font-semibold flex items-center justify-center gap-2">
          <Phone className="h-4 w-4 text-primary animate-pulse" /> {w.title}
        </h3>
        <p className="text-xs text-muted-foreground">{w.detail}</p>
      </div>
      {waitedTooLong && (
        <div className="w-full max-w-md">
          <Alert tone="warning" size="sm">
            {phase === 'joining'
              ? 'Still joining. The room is reachable but has not let us in yet.'
              : 'No answer yet. Bison Relay delivers invitations when the other side is online, so this can still connect later.'}
          </Alert>
        </div>
      )}
      {err && (
        <div className="w-full max-w-md text-left">
          <Alert tone="error" className="break-words">{err}</Alert>
        </div>
      )}
      <div className="flex flex-wrap items-center justify-center gap-3">
        {back && (
          <button
            type="button"
            onClick={onJoin}
            className={btn.primary}
          >
            <Phone className="h-4 w-4" /> Join
          </button>
        )}
        <button
          type="button"
          onClick={onAction}
          className={back ? btn.secondary : btn.danger}
        >
          {!back && <PhoneOff className="h-4 w-4" />}
          {w.action}
        </button>
      </div>
      <p className="max-w-full text-[10px] text-muted-foreground font-mono break-all">{rv}</p>
    </div>
  );
};
