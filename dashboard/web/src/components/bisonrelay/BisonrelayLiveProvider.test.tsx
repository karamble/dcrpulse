// Copyright (c) 2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { act, cleanup, render, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { BisonrelayLiveProvider, useBisonrelayLive } from './BisonrelayLiveProvider';
import * as api from '../../services/bisonrelayApi';

vi.mock('../../hooks/useWalletReady', () => ({ useWalletReady: () => ({ isWatchOnly: false }) }));
vi.mock('../../services/bisonrelayApi', async (original) => ({
  ...(await original<typeof import('../../services/bisonrelayApi')>()),
  getBisonrelayContactGroups: vi.fn(),
  getBisonrelayUnread: vi.fn(),
  markBisonrelayRead: vi.fn(async () => {}),
}));

class FakeWS {
  static last: FakeWS | null = null;
  constructor() {
    FakeWS.last = this;
  }
  onopen: unknown;
  onmessage: unknown;
  onclose: unknown;
  onerror: unknown;
  close() {}
}
(globalThis as any).WebSocket = FakeWS;

const A = 'aa'.repeat(32);
const B = 'bb'.repeat(32);
const G = 'cc'.repeat(32);

let visibility: DocumentVisibilityState = 'visible';
Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => visibility });

let live: ReturnType<typeof useBisonrelayLive>;
const Probe = () => {
  live = useBisonrelayLive();
  return null;
};

const send = (type: string, payload: unknown) =>
  act(async () => {
    (FakeWS.last as any).onmessage({ data: JSON.stringify({ type, payload }) });
  });

const start = async (counts: api.BisonrelayUnread, archived: string[] = []) => {
  vi.mocked(api.getBisonrelayContactGroups).mockResolvedValue({
    groups: [],
    contacts: Object.fromEntries(archived.map((uid) => [uid, { group: api.ARCHIVED_GROUP_ID }])),
  } as any);
  vi.mocked(api.getBisonrelayUnread).mockResolvedValue(counts);
  render(
    <BisonrelayLiveProvider>
      <Probe />
    </BisonrelayLiveProvider>,
  );
  await act(async () => {
    (FakeWS.last as any).onopen();
  });
};

beforeEach(() => {
  visibility = 'visible';
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

it('shows the counts Bison Relay keeps as soon as the socket opens', async () => {
  await start({ pm: { [A]: 2 }, gc: { [G]: 3 } });
  expect(api.getBisonrelayUnread).toHaveBeenCalledWith();
  await waitFor(() => expect(live.totalUnread).toBe(2));
  expect(live.unread[A]).toBe(2);
  expect(live.totalGCUnread).toBe(3);
});

it('refreshes only the chat a message arrived in, adding live daemon lines on top', async () => {
  await start({ pm: {}, gc: {} });
  await send('invoice-gen-failed', { uid: B });
  vi.mocked(api.getBisonrelayUnread).mockResolvedValue({ pm: { [B]: 4 }, gc: {} });
  await send('pm', { from: B });
  await waitFor(() => expect(live.unread[B]).toBe(5));
  expect(api.getBisonrelayUnread).toHaveBeenLastCalledWith({ uid: B });

  vi.mocked(api.getBisonrelayUnread).mockResolvedValue({ pm: {}, gc: { [G]: 1 } });
  await send('gc-message', { gcid: G });
  await waitFor(() => expect(live.gcUnread[G]).toBe(1));
  expect(api.getBisonrelayUnread).toHaveBeenLastCalledWith({ gcid: G });
  expect(api.markBisonrelayRead).not.toHaveBeenCalled();
});

it('marks the open chat read instead of counting its messages', async () => {
  await start({ pm: { [A]: 2 }, gc: {} });
  await waitFor(() => expect(live.unread[A]).toBe(2));
  act(() => live.setActiveUid(A));
  expect(live.unread[A]).toBeUndefined();
  await waitFor(() => expect(api.markBisonrelayRead).toHaveBeenCalledWith({ uid: A }));

  vi.mocked(api.getBisonrelayUnread).mockClear();
  vi.mocked(api.markBisonrelayRead).mockClear();
  await send('pm', { from: A });
  await waitFor(() => expect(api.markBisonrelayRead).toHaveBeenCalledWith({ uid: A }), { timeout: 2500 });
  expect(api.getBisonrelayUnread).not.toHaveBeenCalled();
  expect(live.totalUnread).toBe(0);
});

it('counts the open chat while the tab is hidden and reads it on return', async () => {
  await start({ pm: {}, gc: {} });
  visibility = 'hidden';
  act(() => live.setActiveUid(A));
  vi.mocked(api.getBisonrelayUnread).mockResolvedValue({ pm: { [A]: 1 }, gc: {} });
  await send('pm', { from: A });
  await waitFor(() => expect(live.unread[A]).toBe(1));
  expect(api.markBisonrelayRead).not.toHaveBeenCalled();

  vi.mocked(api.getBisonrelayUnread).mockClear();
  visibility = 'visible';
  await act(async () => {
    document.dispatchEvent(new Event('visibilitychange'));
  });
  expect(live.unread[A]).toBeUndefined();
  await waitFor(() => expect(api.markBisonrelayRead).toHaveBeenCalledWith({ uid: A }));
  // The return also reloads every count, and the open chat stays clear.
  expect(api.getBisonrelayUnread).toHaveBeenCalledWith();
  await act(async () => {});
  expect(live.unread[A]).toBeUndefined();
});

it('clears a chat read in another tab', async () => {
  await start({ pm: { [A]: 2 }, gc: { [G]: 1 } });
  await waitFor(() => expect(live.totalUnread).toBe(2));
  await send('chat-read', { uid: A });
  expect(live.totalUnread).toBe(0);
  await send('chat-read', { gcid: G });
  expect(live.totalGCUnread).toBe(0);
});

it('never badges an archived contact', async () => {
  await start({ pm: { [A]: 2, [B]: 1 }, gc: {} }, [A]);
  await waitFor(() => expect(live.totalUnread).toBe(1));
  expect(live.unread[A]).toBeUndefined();
  expect(live.unread[B]).toBe(1);
});

it('drops a count that arrives after its chat was opened', async () => {
  await start({ pm: {}, gc: {} });
  let answer: (u: api.BisonrelayUnread) => void = () => {};
  vi.mocked(api.getBisonrelayUnread).mockImplementation(
    () => new Promise((resolve) => {
      answer = resolve;
    }),
  );
  await send('pm', { from: A });
  await waitFor(() => expect(api.getBisonrelayUnread).toHaveBeenLastCalledWith({ uid: A }));
  act(() => live.setActiveUid(A));
  await act(async () => answer({ pm: { [A]: 1 }, gc: {} }));
  expect(live.unread[A]).toBeUndefined();
});
