// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, render } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { IncomingCallView } from '../../../hooks/useIncomingCalls';
import { IncomingCallsProvider } from './IncomingCallsProvider';
import { startRinger } from './ringer';

const state = vi.hoisted(() => ({
  calls: [] as IncomingCallView[],
  prefs: { callRing: true, callDesktop: false },
  stop: vi.fn(),
}));
vi.mock('../../../hooks/useIncomingCalls', () => ({
  useIncomingCallsState: () => ({ calls: state.calls }),
}));
vi.mock('../brNotifPrefs', () => ({ useBrNotifPrefs: () => state.prefs }));
vi.mock('./ringer', () => ({ INCOMING_RING: 'ring.mp3', startRinger: vi.fn(() => state.stop) }));

const call = (rv: string, over: Partial<IncomingCallView> = {}): IncomingCallView => ({
  sessRV: rv,
  inviter: `u-${rv}`,
  inviterNick: `nick-${rv}`,
  size: 2,
  description: '',
  asPublisher: true,
  isInstant: true,
  receivedMs: Date.now(),
  missed: false,
  ...over,
});

const notes: { title: string; opts: NotificationOptions }[] = [];

beforeEach(() => {
  state.calls = [];
  state.prefs = { callRing: true, callDesktop: false };
  state.stop.mockReset();
  vi.mocked(startRinger).mockClear();
  notes.length = 0;
  vi.stubGlobal(
    'Notification',
    Object.assign(
      vi.fn(function (this: unknown, title: string, opts: NotificationOptions) {
        notes.push({ title, opts });
        return { close: vi.fn(), onclick: null };
      }),
      { permission: 'granted' },
    ),
  );
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const mount = () => render(<IncomingCallsProvider>{null}</IncomingCallsProvider>);

describe('IncomingCallsProvider', () => {
  it('rings while an instant call waits and stops once it is gone', () => {
    state.calls = [call('aa')];
    const { rerender } = mount();
    expect(startRinger).toHaveBeenCalledWith('ring.mp3', 2000);

    state.calls = [];
    rerender(<IncomingCallsProvider>{null}</IncomingCallsProvider>);
    expect(state.stop).toHaveBeenCalled();
  });

  it('stays silent with the switch off, for missed calls and for room invitations', () => {
    state.prefs = { callRing: false, callDesktop: false };
    state.calls = [call('aa')];
    mount();
    cleanup();
    state.prefs = { callRing: true, callDesktop: false };
    state.calls = [call('bb', { missed: true }), call('room', { isInstant: false })];
    mount();
    expect(startRinger).not.toHaveBeenCalled();
  });

  it('posts one desktop notification per call, tagged with its session', () => {
    state.prefs = { callRing: false, callDesktop: true };
    state.calls = [call('aa')];
    const { rerender } = mount();
    // A new list holding the same call must not notify again.
    state.calls = [...state.calls];
    rerender(<IncomingCallsProvider>{null}</IncomingCallsProvider>);
    expect(notes).toHaveLength(1);
    expect(notes[0].opts.tag).toBe('aa');
    expect(notes[0].opts.body).toBe('nick-aa is calling');
  });

  it('posts nothing without the switch or the permission', () => {
    state.calls = [call('aa')];
    mount();
    cleanup();
    state.prefs = { callRing: false, callDesktop: true };
    (Notification as unknown as { permission: string }).permission = 'denied';
    mount();
    expect(notes).toHaveLength(0);
  });
});
