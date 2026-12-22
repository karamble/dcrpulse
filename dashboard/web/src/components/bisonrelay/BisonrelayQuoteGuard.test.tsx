// Copyright (c) 2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { BisonrelayLiveProvider } from './BisonrelayLiveProvider';
import { BisonrelayMessagingPage } from './BisonrelayMessagingPage';
import * as api from '../../services/bisonrelayApi';

vi.mock('../../hooks/useWalletReady', () => ({ useWalletReady: () => ({ isWatchOnly: false }) }));
vi.mock('../../services/bisonrelayApi', async (original) => ({
  ...(await original<typeof import('../../services/bisonrelayApi')>()),
  getBisonrelayContacts: vi.fn(),
  listBisonrelayGCs: vi.fn(async () => []),
  listBisonrelayGCInvites: vi.fn(async () => ({ invites: [], blocked_reinvites: [] })),
  getBisonrelayIdentity: vi.fn(async () => ({ identity: 'ee'.repeat(32), nick: 'me' })),
  getCommunityJoin: vi.fn(async () => null),
  getBisonrelayMessages: vi.fn(),
  getBisonrelayContactGroups: vi.fn(async () => ({ groups: [], contacts: {} })),
  sendBisonrelayPM: vi.fn(async () => ({ body: '' })),
  getBisonrelayUnread: vi.fn(async () => ({ pm: {}, gc: {} })),
  markBisonrelayRead: vi.fn(async () => {}),
}));

class FakeWS {
  onopen: unknown;
  onmessage: unknown;
  onclose: unknown;
  onerror: unknown;
  close() {}
}
(globalThis as any).WebSocket = FakeWS;
(Element.prototype as any).scrollIntoView = () => {};
const mem: Record<string, string> = {};
Object.defineProperty(globalThis, 'localStorage', {
  configurable: true,
  value: {
    getItem: (k: string) => mem[k] ?? null,
    setItem: (k: string, v: string) => {
      mem[k] = v;
    },
    removeItem: (k: string) => {
      delete mem[k];
    },
  },
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const A = 'aa'.repeat(32);
const B = 'bb'.repeat(32);
const contact = (uid: string, nick: string) => ({ id: { identity: uid, nick } });

it('drops in-flight quoteReplyTo and send completions after switching conversations', async () => {
  vi.mocked(api.getBisonrelayContacts).mockResolvedValue([
    contact(A, 'alice'),
    contact(B, 'bob'),
  ] as any);
  vi.mocked(api.getBisonrelayMessages).mockImplementation(async (uid: string) => ({
    uid,
    page: 0,
    page_size: 100,
    entries:
      uid === A
        ? [
            {
              message: 'CONFIDENTIAL-DM --embed[type=image/png,localfilename=embeds/aaaaaaaaaaaaaaaa/secret.png]--',
              from: 'alice',
              timestamp: 1,
              internal: false,
            },
          ]
        : [{ message: 'BOB-THREAD', from: 'bob', timestamp: 2, internal: false }],
  }));

  let resolveFetch!: (r: any) => void;
  vi.stubGlobal(
    'fetch',
    vi.fn(
      () =>
        new Promise((res) => {
          resolveFetch = res;
        }),
    ),
  );

  render(
    <BisonrelayLiveProvider>
      <BisonrelayMessagingPage ownNick="me" />
    </BisonrelayLiveProvider>,
  );
  await act(async () => {});

  // Open Alice's chat and start an async quote reply that waits on embed fetch.
  fireEvent.click(await screen.findByText('alice'));
  await screen.findByText('CONFIDENTIAL-DM');
  fireEvent.click(screen.getByRole('button', { name: 'Quote reply' }));

  // Switch to Bob's chat before Alice's embed fetch resolves.
  fireEvent.click(screen.getByText('bob'));
  await screen.findByText('BOB-THREAD');

  await act(async () => {
    resolveFetch({ ok: false });
  });

  // Alice's confidential quote must never appear in Bob's composer.
  expect(screen.queryByText(/Replying to alice/)).toBeNull();

  // Also verify an in-flight PM send started in Alice's chat does not echo into Bob's thread.
  fireEvent.click(screen.getByText('alice'));
  await screen.findByText('CONFIDENTIAL-DM');
  let resolveSend!: (v: any) => void;
  vi.mocked(api.sendBisonrelayPM).mockImplementationOnce(
    () =>
      new Promise((res) => {
        resolveSend = res;
      }),
  );
  fireEvent.change(screen.getByPlaceholderText('Message alice…'), {
    target: { value: 'ONLY-FOR-ALICE' },
  });
  fireEvent.click(screen.getByRole('button', { name: 'Send' }));

  fireEvent.click(screen.getByText('bob'));
  await screen.findByText('BOB-THREAD');

  await act(async () => {
    resolveSend({ body: 'ONLY-FOR-ALICE' });
  });
  expect(screen.queryByText('ONLY-FOR-ALICE')).toBeNull();
});
