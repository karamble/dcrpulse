// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useEffect, useState } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import { Loader2, Phone, PhoneMissed, PhoneOff } from 'lucide-react';
import { useIncomingCalls } from './IncomingCallsProvider';
import { callTime } from './callTime';
import { AuthorAvatar } from '../AuthorAvatar';
import { shorten } from '../../../utils/text';

// IncomingCallPill is the only place an incoming call is visible from anywhere
// in the dashboard. It sits above the alerts pill, shows nothing while nobody
// is calling, and answers the newest call in place so the user does not have to
// find the Realtime tab first.
// openRoom is the room the user is currently looking at, read from the hash the
// Realtime tab navigates with. An invitation to that room is already answered,
// so offering it again would be noise.
const openRoom = (): string | null => {
  const m = window.location.hash
    .replace(/^#/, '')
    .match(/^realtime\/room\/([0-9a-fA-F]{64})$/);
  return m ? m[1] : null;
};

export const IncomingCallPill = () => {
  const { calls, accept, decline, callBack, busyRV, error } = useIncomingCalls();
  const navigate = useNavigate();
  const { pathname } = useLocation();
  const [active, setActive] = useState<string | null>(openRoom);

  useEffect(() => {
    const onHashChange = () => setActive(openRoom());
    window.addEventListener('hashchange', onHashChange);
    return () => window.removeEventListener('hashchange', onHashChange);
  }, []);

  const waiting = calls.filter((c) => c.sessRV !== active);
  // A call that still rings outranks one that was missed.
  const live = waiting.filter((c) => !c.missed);
  const call = live[live.length - 1] ?? waiting[waiting.length - 1];
  if (!call) return null;

  const who = call.inviterNick || `${shorten(call.inviter)}`;
  const busy = busyRV === call.sessRV;

  // The call only runs, microphone included, in the Realtime room view, so
  // answering takes the user there from whatever page they are on. On the
  // Bison Relay page itself only the hash changes, which it listens for.
  const openCall = (rv: string) => {
    const hash = `#realtime/room/${rv}`;
    if (pathname === '/br') window.location.hash = hash;
    else navigate(`/br${hash}`);
  };
  const answer = async () => {
    if (await accept(call)) openCall(call.sessRV);
  };
  const ringBack = async () => {
    const rv = await callBack(call);
    if (rv) openCall(rv);
  };

  return (
    <div className="fixed bottom-20 inset-x-3 z-40 overflow-hidden rounded-2xl bg-card text-card-foreground shadow-2xl ring-2 ring-primary/60 sm:inset-x-auto sm:right-4 sm:w-80">
      <div
        className={`flex items-center gap-2 px-4 py-2.5 ${
          call.missed ? 'bg-muted text-foreground' : 'bg-primary text-primary-foreground'
        }`}
      >
        {call.missed ? <PhoneMissed className="h-4 w-4" /> : <Phone className="h-4 w-4 animate-pulse" />}
        <span className="text-xs font-semibold">
          {call.missed ? 'Missed call' : call.isInstant ? 'Incoming call' : 'Call invitation'}
        </span>
        {waiting.length > 1 && (
          <span className="ml-auto text-[11px] opacity-80">+{waiting.length - 1} waiting</span>
        )}
      </div>

      <div className="px-4 py-3 space-y-3">
        <div className="flex items-center gap-3">
          <div className="relative shrink-0">
            {!call.missed && (
              <span className="absolute inset-0 rounded-full bg-primary/30 animate-ping" aria-hidden />
            )}
            <span className="relative block">
              <AuthorAvatar uid={call.inviter} nick={who} avatarB64={call.avatarB64} size="md" />
            </span>
          </div>
          <div className="min-w-0">
            <p className="text-sm font-semibold truncate" title={call.inviter}>
              {who}
            </p>
            <p className="text-[11px] text-muted-foreground">
              {call.missed ? 'Called at' : 'Received at'} {callTime(call.receivedMs)}
            </p>
          </div>
        </div>
        {call.description && (
          <p className="text-xs text-muted-foreground line-clamp-2">{call.description}</p>
        )}
        {error && <p className="text-xs text-destructive">{error}</p>}

        <div className="grid grid-cols-2 gap-2">
          <button
            type="button"
            onClick={() => void decline(call)}
            disabled={busy}
            className="inline-flex min-h-[44px] items-center justify-center gap-1.5 rounded-full border border-border/60 px-3 text-sm text-foreground transition-colors hover:bg-muted/30 disabled:opacity-60"
          >
            <PhoneOff className="h-4 w-4" />
            {call.missed ? 'Dismiss' : 'Decline'}
          </button>
          <button
            type="button"
            onClick={call.missed ? ringBack : answer}
            disabled={busy}
            className="inline-flex min-h-[44px] items-center justify-center gap-1.5 rounded-full bg-primary px-3 text-sm font-semibold text-primary-foreground transition-opacity hover:opacity-90 disabled:opacity-60"
          >
            {busy ? <Loader2 className="h-4 w-4 animate-spin" /> : <Phone className="h-4 w-4" />}
            {call.missed ? 'Call back' : 'Answer'}
          </button>
        </div>
      </div>
    </div>
  );
};
