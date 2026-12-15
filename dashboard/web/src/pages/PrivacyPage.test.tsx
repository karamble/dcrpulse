// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import type { AccountInfo, MixpoolSnapshot } from '../services/api';
import { clockTime } from '../components/privacy/format';

const api = vi.hoisted(() => ({
  getPrivacyStatus: vi.fn(),
  getAccounts: vi.fn(),
  getAutobuyerStatus: vi.fn(),
  stopAutobuyer: vi.fn(),
  getMixpool: vi.fn(),
  getMixpoolHistory: vi.fn(),
  subscribeMixerEvents: vi.fn(() => () => {}),
  startMixer: vi.fn(),
  stopMixer: vi.fn(),
}));

vi.mock('../services/api', () => api);
vi.mock('../hooks/useWalletReady', () => ({
  useWalletReady: () => ({ ready: true, message: '', progress: 0, loading: false, isWatchOnly: false, version: '' }),
}));

import { PrivacyPage } from './PrivacyPage';

const acct = (accountNumber: number, accountName: string, spendable: number, total: number): AccountInfo => ({
  accountName,
  accountNumber,
  totalBalance: total,
  spendableBalance: spendable,
  immatureBalance: 0,
  unconfirmedBalance: total - spendable,
  lockedByTickets: 0,
  votingAuthority: 0,
  immatureCoinbaseRewards: 0,
  immatureStakeGeneration: 0,
  accountEncrypted: true,
  accountUnlocked: false,
});

const tally = (requests: number) => ({ requests, outputs: requests, input: requests });

const pool = (over: Partial<MixpoolSnapshot> = {}): MixpoolSnapshot => ({
  available: true,
  updatedAt: new Date().toISOString(),
  epochSeconds: 600,
  nextEpoch: Math.floor(Date.now() / 1000) + 240,
  minPeers: 4,
  groups: [],
  totals: tally(0),
  mine: tally(0),
  requests: [],
  ...over,
});

beforeEach(() => {
  api.getPrivacyStatus.mockResolvedValue({ configured: true, mixedAccount: 3, changeAccount: 4, mixerRunning: false });
  api.getAccounts.mockResolvedValue([acct(0, 'default', 1, 1), acct(3, 'mixed', 20, 25), acct(4, 'unmixed', 10.5, 12)]);
  api.getAutobuyerStatus.mockResolvedValue({ running: false, lastError: '', settings: null });
  api.stopAutobuyer.mockResolvedValue(undefined);
  api.getMixpool.mockResolvedValue(pool());
  api.getMixpoolHistory.mockResolvedValue([]);
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

const mount = () =>
  render(
    <MemoryRouter>
      <PrivacyPage />
    </MemoryRouter>,
  );

it('uses the spendable balance for both the unmixed and the mixed card', async () => {
  mount();
  const unmixed = await screen.findByTestId('balance-unmixed');
  await waitFor(() => expect(unmixed.textContent).toContain('10.50000000 DCR'));
  expect(unmixed.textContent).not.toContain('12.00000000');
  expect(screen.getByTestId('balance-mixed').textContent).toContain('20.00000000 DCR');
});

it('offers to stop the autobuyer inline and refreshes after stopping it', async () => {
  api.getAutobuyerStatus.mockResolvedValueOnce({ running: true, lastError: '', settings: null });
  mount();
  const stop = await screen.findByRole('button', { name: 'Stop autobuyer' });
  expect((screen.getByRole('button', { name: /Start mixer/ }) as HTMLButtonElement).disabled).toBe(true);
  expect(screen.getByTestId('mixer-status').textContent).toBe('Autobuyer running');
  const statusCalls = api.getPrivacyStatus.mock.calls.length;

  fireEvent.click(stop);
  await waitFor(() => expect(api.stopAutobuyer).toHaveBeenCalledTimes(1));
  await waitFor(() => expect(screen.queryByRole('button', { name: 'Stop autobuyer' })).toBeNull());
  expect(api.getPrivacyStatus.mock.calls.length).toBeGreaterThan(statusCalls);
  expect((screen.getByRole('button', { name: /Start mixer/ }) as HTMLButtonElement).disabled).toBe(false);
  expect(screen.getByTestId('mixer-status').textContent).toBe('Stopped');
});

it('shows the queued state from the mixpool while the mixer runs', async () => {
  api.getPrivacyStatus.mockResolvedValue({ configured: true, mixedAccount: 3, changeAccount: 4, mixerRunning: true });
  const snap = pool({
    groups: [
      {
        mixAmount: 2.68435456,
        scriptClass: 'P2PKH-secp256k1-v0',
        txVersion: 1,
        lockTime: 0,
        pairingFlags: 0,
        requests: 5,
        outputs: 5,
        input: 5,
        mine: tally(1),
        enoughPeers: true,
      },
    ],
    totals: tally(5),
    mine: tally(1),
  });
  api.getMixpool.mockResolvedValue(snap);
  mount();
  await waitFor(() => expect(screen.getByTestId('mixer-status').textContent).toBe('Queued'));
  expect(screen.getByTestId('mixer-summary').textContent).toBe(
    `Queued for the ${clockTime(snap.nextEpoch)} round. Your coins have enough peers.`,
  );
});

it('hides round history and notes dcrd 2.2 when the mixpool RPC is missing', async () => {
  api.getMixpool.mockResolvedValue(
    pool({ available: false, reason: 'unsupported', epochSeconds: 0, nextEpoch: 0, minPeers: 0, requests: undefined }),
  );
  mount();
  await screen.findByText('Mixing queue details need dcrd 2.2.');
  expect(screen.queryByRole('heading', { name: 'Recent rounds' })).toBeNull();
});

it('shows round history once the mixpool is available', async () => {
  mount();
  await screen.findByRole('heading', { name: 'Recent rounds' });
  await screen.findByTestId('history-empty');
});

it('refetches round history as soon as a new round starts', async () => {
  const first = pool();
  const next = pool({ nextEpoch: first.nextEpoch + first.epochSeconds });
  api.getMixpool.mockResolvedValueOnce(first).mockResolvedValue(next);
  vi.useFakeTimers();
  mount();
  await act(async () => {
    await vi.advanceTimersByTimeAsync(0);
  });
  expect(api.getMixpoolHistory).toHaveBeenCalledTimes(1);

  // The next pool poll sees the new round and pulls the closed one in.
  await act(async () => {
    await vi.advanceTimersByTimeAsync(10000);
  });
  expect(api.getMixpool).toHaveBeenCalledTimes(2);
  expect(api.getMixpoolHistory).toHaveBeenCalledTimes(2);

  // Same round again: nothing new to fetch.
  await act(async () => {
    await vi.advanceTimersByTimeAsync(10000);
  });
  expect(api.getMixpool).toHaveBeenCalledTimes(3);
  expect(api.getMixpoolHistory).toHaveBeenCalledTimes(2);
});
