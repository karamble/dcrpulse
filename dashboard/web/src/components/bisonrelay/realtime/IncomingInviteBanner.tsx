// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { Loader2, Phone, PhoneMissed, PhoneOff } from 'lucide-react';
import { useIncomingCalls } from './IncomingCallsProvider';
import { Alert } from '../../common/Alert';
import { callTime } from './callTime';
import { AuthorAvatar } from '../AuthorAvatar';

// IncomingInviteBanner stacks the waiting calls at the top of the Realtime tab.
// It shares useIncomingCalls with the global pill, so a call that arrived while
// this page was closed is listed here too rather than only one that happened to
// ring while the tab was mounted.
export const IncomingInviteBanner = ({
  activeRV,
  onAccepted,
}: {
  activeRV: string | null;
  onAccepted: (rv: string) => void;
}) => {
  const { calls, accept, decline, callBack, busyRV, error: err } = useIncomingCalls();

  const handleAccept = async (inv: (typeof calls)[number]) => {
    if (await accept(inv)) onAccepted(inv.sessRV);
  };
  const handleCallBack = async (inv: (typeof calls)[number]) => {
    const rv = await callBack(inv);
    if (rv) onAccepted(rv);
  };

  // Filter out invites for the room we're currently in.
  const visible = calls.filter((i) => i.sessRV !== activeRV);
  if (visible.length === 0 && !err) return null;

  return (
    <div className="space-y-2">
      {err && (
        <Alert tone="error" icon={null} className="break-words">{err}</Alert>
      )}
      {visible.map((inv) => (
        <div
          key={inv.sessRV}
          className="rounded-xl bg-gradient-card border border-primary/40 p-4 flex items-center gap-3"
        >
          <div className="relative shrink-0">
            <AuthorAvatar
              uid={inv.inviter}
              nick={inv.inviterNick || inv.inviter}
              avatarB64={inv.avatarB64}
              size="md"
            />
            <span className="absolute -bottom-1 -right-1 h-5 w-5 rounded-full bg-card border border-border/50 flex items-center justify-center">
              {inv.missed ? (
                <PhoneMissed className="h-3 w-3 text-muted-foreground" />
              ) : (
                <Phone className="h-3 w-3 text-primary" />
              )}
            </span>
          </div>
          <div className="flex-1 min-w-0">
            <div className="text-sm font-medium truncate">
              {inv.missed ? 'Missed call' : 'Incoming call'} from{' '}
              {inv.inviterNick || inv.inviter.slice(0, 12)}
            </div>
            <div className="text-[11px] text-muted-foreground truncate">
              {inv.isInstant ? '1:1 instant call' : `Group room (cap ${inv.size})`}
              {` · ${inv.missed ? 'called' : 'received'} at ${callTime(inv.receivedMs)}`}
              {inv.description ? ` · ${inv.description}` : ''}
            </div>
          </div>
          <button
            type="button"
            onClick={() => void decline(inv)}
            disabled={busyRV === inv.sessRV}
            className="px-2.5 py-1.5 rounded-md text-xs border border-border/50 text-muted-foreground hover:text-foreground hover:bg-muted/30 inline-flex items-center gap-1.5 disabled:opacity-50"
            title={inv.missed ? 'Clear this missed call' : 'Decline; the caller is told'}
          >
            <PhoneOff className="h-3 w-3" /> {inv.missed ? 'Dismiss' : 'Decline'}
          </button>
          <button
            type="button"
            onClick={() => (inv.missed ? handleCallBack(inv) : handleAccept(inv))}
            disabled={busyRV === inv.sessRV}
            className="px-3 py-1.5 rounded-md text-xs bg-gradient-primary text-white font-semibold inline-flex items-center gap-1.5 disabled:opacity-50"
          >
            {busyRV === inv.sessRV ? (
              <Loader2 className="h-3 w-3 animate-spin" />
            ) : (
              <Phone className="h-3 w-3" />
            )}
            {inv.missed ? 'Call back' : 'Accept'}
          </button>
        </div>
      ))}
    </div>
  );
};
