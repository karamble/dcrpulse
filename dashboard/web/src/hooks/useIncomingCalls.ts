// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  acceptRTDTSession,
  createInstantRTDTSession,
  declineRTDTSession,
  getBisonrelayContacts,
  listRTDTInvites,
} from '../services/bisonrelayApi';
import { apiError } from '../utils/apiError';
import { useBisonrelayLive } from '../components/bisonrelay/BisonrelayLiveProvider';

export interface IncomingCall {
  sessRV: string;
  inviter: string;
  inviterNick: string;
  size: number;
  description: string;
  asPublisher: boolean;
  isInstant: boolean;
  receivedMs: number;
}

export interface IncomingCallView extends IncomingCall {
  missed: boolean;
  // avatarB64 is the caller's avatar from the contact list, when they set one.
  avatarB64?: string;
}

// MISSED_AFTER_MS is how long an instant call rings before it counts as
// missed. The caller's side gives up after the same minute.
export const MISSED_AFTER_MS = 60_000;

// isMissed holds only for instant calls: a room invitation does not ring and
// stays open until it is answered or declined.
export const isMissed = (call: IncomingCall, now: number): boolean =>
  call.isInstant && now - call.receivedMs >= MISSED_AFTER_MS;

// A live rtdt-invited event and the stored invite describe the same thing in
// different shapes, so both are normalised to one.
const fromEvent = (p: Record<string, unknown>, receivedMs: number): IncomingCall => ({
  sessRV: String(p.sessRV ?? ''),
  inviter: String(p.inviter ?? ''),
  inviterNick: String(p.inviterNick ?? ''),
  size: Number(p.size ?? 0),
  description: String(p.description ?? ''),
  asPublisher: Boolean(p.asPublisher),
  isInstant: Boolean(p.isInstant),
  receivedMs,
});

// useIncomingCallsState tracks the calls waiting to be answered. It loads the
// outstanding ones rather than only listening for new events, because an
// invitation that arrived while this page was closed would otherwise never be
// seen: the event is gone and Bison Relay cannot list its own stored invites.
//
// Call it once, from IncomingCallsProvider. Two copies of this state would each
// answer only for themselves, leaving the other surface offering a call that
// has already been taken.
export const useIncomingCallsState = (clock: () => number = Date.now) => {
  const [calls, setCalls] = useState<IncomingCall[]>([]);
  const [busyRV, setBusyRV] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [now, setNow] = useState(clock);
  // Callers' avatars by uid; an empty string means looked up, none set.
  const [avatars, setAvatars] = useState<Record<string, string>>({});
  const { addListener } = useBisonrelayLive();

  const drop = useCallback((rv: string) => {
    setCalls((prev) => prev.filter((c) => c.sessRV !== rv));
  }, []);

  const reload = useCallback(async () => {
    try {
      const rows = await listRTDTInvites();
      setCalls(
        rows
          .map((r) => ({
            sessRV: r.sess_rv,
            inviter: r.inviter,
            inviterNick: r.inviter_nick,
            size: r.size,
            description: r.description,
            asPublisher: r.as_publisher,
            isInstant: r.is_instant,
            receivedMs: r.received_ms,
          }))
          .filter((c) => c.sessRV && c.inviter),
      );
    } catch {
      // A call we cannot list is not worth an error banner; the live event
      // still delivers anything that arrives from now on.
    }
  }, []);

  useEffect(() => {
    void reload();
  }, [reload]);

  useEffect(() => {
    return addListener((evt) => {
      if (evt.type === 'rtdt-invited') {
        const call = fromEvent((evt.payload ?? {}) as Record<string, unknown>, clock());
        if (!call.sessRV || !call.inviter) return;
        setCalls((prev) =>
          prev.some((c) => c.sessRV === call.sessRV) ? prev : [...prev, call],
        );
        return;
      }
      // rtdt-invite-removed is our own answer or decline, possibly from
      // another tab; the others are the caller ending the call.
      if (
        evt.type === 'rtdt-invite-removed' ||
        evt.type === 'rtdt-invite-canceled' ||
        evt.type === 'rtdt-dissolved'
      ) {
        const rv = String(((evt.payload ?? {}) as Record<string, unknown>).sessRV ?? '');
        if (rv) drop(rv);
      }
    });
  }, [addListener, clock, drop]);

  // A call turns missed a minute after it arrived. The clock only ticks while
  // one is still ringing, so an idle dashboard does no work.
  useEffect(() => setNow(clock()), [calls, clock]);
  const ringing = calls.some((c) => c.isInstant && !isMissed(c, now));
  useEffect(() => {
    if (!ringing) return undefined;
    const id = setInterval(() => setNow(clock()), 1000);
    return () => clearInterval(id);
  }, [ringing, clock]);

  // The call card shows the caller's avatar. Only the contact list carries
  // avatars, so it is fetched once whenever a caller we have not looked up
  // appears, and only the callers' entries are kept.
  const unknown = [...new Set(calls.map((c) => c.inviter))].filter((uid) => !(uid in avatars)).join(',');
  useEffect(() => {
    if (!unknown) return undefined;
    let alive = true;
    const want = unknown.split(',');
    const settle = (found: Record<string, string>) => {
      if (!alive) return;
      setAvatars((prev) => {
        const next = { ...prev };
        for (const uid of want) next[uid] = found[uid] ?? '';
        return next;
      });
    };
    getBisonrelayContacts()
      .then((list) => {
        const found: Record<string, string> = {};
        for (const c of list) {
          const uid = c.id?.identity;
          if (uid) found[uid] = c.id?.avatar ?? '';
        }
        settle(found);
      })
      .catch(() => settle({}));
    return () => {
      alive = false;
    };
  }, [unknown]);

  const view = useMemo<IncomingCallView[]>(
    () =>
      calls.map((c) => ({ ...c, missed: isMissed(c, now), avatarB64: avatars[c.inviter] || undefined })),
    [calls, now, avatars],
  );

  // act runs one answer to a call at a time, with the busy and error state
  // the pill and the banner both show.
  const act = useCallback(
    async <T>(call: IncomingCall, failure: string, fn: () => Promise<T>): Promise<T | null> => {
      if (busyRV) return null;
      setBusyRV(call.sessRV);
      setError(null);
      try {
        return await fn();
      } catch (e: any) {
        setError(apiError(e, failure));
        return null;
      } finally {
        setBusyRV(null);
      }
    },
    [busyRV],
  );

  const accept = useCallback(
    async (call: IncomingCall): Promise<boolean> =>
      (await act(call, 'Could not answer the call', async () => {
        // Accepting is the whole job. Bison Relay joins us once the caller's
        // session update lands, which is also when we gain the key to decrypt
        // them; joining ourselves first would cache them as unkeyed for good.
        await acceptRTDTSession(call.sessRV, call.inviter, call.asPublisher);
        drop(call.sessRV);
        return true;
      })) === true,
    [act, drop],
  );

  // decline turns the call down for good: Bison Relay tells the caller and
  // forgets the invite, so it does not come back on the next load.
  const decline = useCallback(
    async (call: IncomingCall): Promise<boolean> =>
      (await act(call, 'Could not decline the call', async () => {
        await declineRTDTSession(call.sessRV, call.inviter);
        drop(call.sessRV);
        return true;
      })) === true,
    [act, drop],
  );

  // callBack clears a missed call and rings its caller; it resolves to the
  // new call's session, or null when it could not be placed.
  const callBack = useCallback(
    (call: IncomingCall): Promise<string | null> =>
      act(call, 'Could not call back', async () => {
        await declineRTDTSession(call.sessRV, call.inviter);
        drop(call.sessRV);
        const sess = await createInstantRTDTSession([call.inviter]);
        return sess.rv;
      }),
    [act, drop],
  );

  return { calls: view, accept, decline, callBack, reload, busyRV, error };
};

export type IncomingCallsState = ReturnType<typeof useIncomingCallsState>;
