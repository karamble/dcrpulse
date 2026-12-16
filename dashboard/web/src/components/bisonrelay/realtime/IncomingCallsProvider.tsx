// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { createContext, useContext, useEffect, useRef, ReactNode } from 'react';
import {
  IncomingCallsState,
  useIncomingCallsState,
} from '../../../hooks/useIncomingCalls';
import { useBrNotifPrefs } from '../brNotifPrefs';
import { INCOMING_RING, startRinger } from './ringer';
import { shorten } from '../../../utils/text';

const IncomingCallsContext = createContext<IncomingCallsState | null>(null);

// IncomingCallsProvider holds the one list of calls waiting to be answered. The
// pill and the Realtime tab's banner both offer the same invitations, so they
// have to answer and decline from the same state; separate copies left one of
// them advertising a call the user had already taken. It sits around the
// whole app, so the ring and the desktop notification reach every page.
export const IncomingCallsProvider = ({ children }: { children: ReactNode }) => {
  const state = useIncomingCallsState();
  const prefs = useBrNotifPrefs();
  const ringing = prefs.callRing && state.calls.some((c) => c.isInstant && !c.missed);

  useEffect(() => {
    if (!ringing) return undefined;
    return startRinger(INCOMING_RING, 2000);
  }, [ringing]);

  // One notification per call. The session tag makes every open tab's copy
  // collapse into one, and a click brings the tab with the call card forward.
  const notified = useRef<Set<string>>(new Set());
  useEffect(() => {
    if (!prefs.callDesktop || typeof Notification === 'undefined') return;
    if (Notification.permission !== 'granted') return;
    for (const c of state.calls) {
      if (!c.isInstant || c.missed || notified.current.has(c.sessRV)) continue;
      notified.current.add(c.sessRV);
      const n = new Notification('Incoming call', {
        body: `${c.inviterNick || `${shorten(c.inviter)}`} is calling`,
        tag: c.sessRV,
      });
      n.onclick = () => {
        window.focus();
        n.close();
      };
    }
  }, [state.calls, prefs.callDesktop]);

  return (
    <IncomingCallsContext.Provider value={state}>
      {children}
    </IncomingCallsContext.Provider>
  );
};

export const useIncomingCalls = (): IncomingCallsState => {
  const ctx = useContext(IncomingCallsContext);
  if (!ctx) {
    throw new Error('useIncomingCalls must be used inside IncomingCallsProvider');
  }
  return ctx;
};
