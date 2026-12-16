// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { act, renderHook, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { BisonrelayLiveEvent, RTDTInvite } from '../services/bisonrelayApi';
import {
  createInstantRTDTSession,
  declineRTDTSession,
  getBisonrelayContacts,
  listRTDTInvites,
} from '../services/bisonrelayApi';
import { MISSED_AFTER_MS, useIncomingCallsState } from './useIncomingCalls';

const listeners = new Set<(e: BisonrelayLiveEvent) => void>();
vi.mock('../components/bisonrelay/BisonrelayLiveProvider', () => ({
  useBisonrelayLive: () => ({
    addListener: (fn: (e: BisonrelayLiveEvent) => void) => {
      listeners.add(fn);
      return () => listeners.delete(fn);
    },
  }),
}));
vi.mock('../services/bisonrelayApi', async (original) => ({
  ...(await original<typeof import('../services/bisonrelayApi')>()),
  listRTDTInvites: vi.fn(),
  declineRTDTSession: vi.fn(),
  acceptRTDTSession: vi.fn(),
  createInstantRTDTSession: vi.fn(),
  getBisonrelayContacts: vi.fn(),
}));

const invite = (rv: string, receivedMs: number, isInstant = true): RTDTInvite => ({
  sess_rv: rv,
  inviter: `u-${rv}`,
  inviter_nick: `nick-${rv}`,
  size: 2,
  description: '',
  as_publisher: true,
  peer_id: 1,
  is_instant: isInstant,
  received_ms: receivedMs,
});

const fire = (type: string, payload: Record<string, unknown>) =>
  act(() => {
    for (const fn of [...listeners]) fn({ type, payload } as BisonrelayLiveEvent);
  });

let t = 0;
const clock = () => t;

beforeEach(() => {
  t = Date.now();
  listeners.clear();
  vi.mocked(listRTDTInvites).mockReset().mockResolvedValue([]);
  vi.mocked(declineRTDTSession).mockReset().mockResolvedValue();
  vi.mocked(createInstantRTDTSession).mockReset();
  vi.mocked(getBisonrelayContacts).mockReset().mockResolvedValue([]);
});
afterEach(() => vi.useRealTimers());

describe('useIncomingCallsState', () => {
  it('declines a call through Bison Relay and drops it', async () => {
    vi.mocked(listRTDTInvites).mockResolvedValue([invite('aa', t)]);
    const { result } = renderHook(() => useIncomingCallsState(clock));
    await waitFor(() => expect(result.current.calls).toHaveLength(1));

    let ok = false;
    await act(async () => {
      ok = await result.current.decline(result.current.calls[0]);
    });
    expect(ok).toBe(true);
    expect(declineRTDTSession).toHaveBeenCalledWith('aa', 'u-aa');
    expect(result.current.calls).toHaveLength(0);
  });

  it('drops a call answered or declined in another tab', async () => {
    vi.mocked(listRTDTInvites).mockResolvedValue([invite('aa', t), invite('bb', t)]);
    const { result } = renderHook(() => useIncomingCallsState(clock));
    await waitFor(() => expect(result.current.calls).toHaveLength(2));
    fire('rtdt-invite-removed', { sessRV: 'aa', reason: 'accepted' });
    expect(result.current.calls.map((c) => c.sessRV)).toEqual(['bb']);
  });

  it('turns an unanswered instant call into a missed one after a minute', async () => {
    vi.useFakeTimers();
    vi.mocked(listRTDTInvites).mockResolvedValue([invite('aa', t), invite('room', t, false)]);
    const { result } = renderHook(() => useIncomingCallsState(clock));
    await act(async () => {});
    expect(result.current.calls).toHaveLength(2);

    t += MISSED_AFTER_MS - 1;
    await act(async () => vi.advanceTimersByTime(1000));
    expect(result.current.calls.find((c) => c.sessRV === 'aa')?.missed).toBe(false);

    t += 1;
    await act(async () => vi.advanceTimersByTime(1000));
    expect(result.current.calls.find((c) => c.sessRV === 'aa')?.missed).toBe(true);
    // A room invitation does not ring, so it is never missed.
    expect(result.current.calls.find((c) => c.sessRV === 'room')?.missed).toBe(false);
  });

  it('calls back by clearing the missed call and ringing its caller', async () => {
    vi.mocked(listRTDTInvites).mockResolvedValue([invite('aa', t - MISSED_AFTER_MS)]);
    vi.mocked(createInstantRTDTSession).mockResolvedValue({ rv: 'new' } as never);
    const { result } = renderHook(() => useIncomingCallsState(clock));
    await waitFor(() => expect(result.current.calls[0]?.missed).toBe(true));

    let rv: string | null = null;
    await act(async () => {
      rv = await result.current.callBack(result.current.calls[0]);
    });
    expect(rv).toBe('new');
    expect(declineRTDTSession).toHaveBeenCalledWith('aa', 'u-aa');
    expect(createInstantRTDTSession).toHaveBeenCalledWith(['u-aa']);
    expect(result.current.calls).toHaveLength(0);
  });

  it("shows the caller's avatar from the contact list and looks each caller up once", async () => {
    vi.mocked(listRTDTInvites).mockResolvedValue([invite('aa', t)]);
    vi.mocked(getBisonrelayContacts).mockResolvedValue([
      { id: { identity: 'u-aa', avatar: 'AVATAR' } },
      { id: { identity: 'u-other', avatar: 'OTHER' } },
    ] as never);
    const { result } = renderHook(() => useIncomingCallsState(clock));
    await waitFor(() => expect(result.current.calls[0]?.avatarB64).toBe('AVATAR'));

    // Another call from the same caller needs no second lookup.
    fire('rtdt-invited', { sessRV: 'bb', inviter: 'u-aa', inviterNick: 'nick-aa', isInstant: true });
    await waitFor(() => expect(result.current.calls).toHaveLength(2));
    expect(result.current.calls[1].avatarB64).toBe('AVATAR');
    expect(getBisonrelayContacts).toHaveBeenCalledTimes(1);

    // A new caller is looked up; a call going away needs no lookup at all.
    fire('rtdt-invited', { sessRV: 'cc', inviter: 'u-other', inviterNick: 'other', isInstant: true });
    await waitFor(() => expect(result.current.calls[2]?.avatarB64).toBe('OTHER'));
    expect(getBisonrelayContacts).toHaveBeenCalledTimes(2);
    fire('rtdt-invite-removed', { sessRV: 'cc' });
    await waitFor(() => expect(result.current.calls).toHaveLength(2));
    expect(getBisonrelayContacts).toHaveBeenCalledTimes(2);
  });
});
