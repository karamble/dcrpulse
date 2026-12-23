// Copyright (c) 2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as br from '../../services/bisonrelayApi';
import * as ln from '../../services/lightningApi';
import { DownloadEmbed } from './DownloadEmbed';

const liveMocks = vi.hoisted(() => {
  const addListener = vi.fn(() => () => {});
  const ctx = { addListener };
  return { addListener, ctx };
});

vi.mock('./BisonrelayLiveProvider', () => ({
  useBisonrelayLive: () => liveMocks.ctx,
}));

vi.mock('../../services/bisonrelayApi', async (original) => ({
  ...(await original<typeof import('../../services/bisonrelayApi')>()),
  getBisonrelayManageDownloads: vi.fn(),
  getBisonrelayRates: vi.fn(),
  startBisonrelayContentGet: vi.fn(),
}));

vi.mock('../../services/lightningApi', async (original) => ({
  ...(await original<typeof import('../../services/lightningApi')>()),
  failedLnPaymentHashes: vi.fn(),
  findNewFailedLnPayment: vi.fn(),
}));

const UID = '11'.repeat(32);
const FID_A = 'aa'.repeat(32);
const FID_B = 'bb'.repeat(32);

beforeEach(() => {
  vi.mocked(br.getBisonrelayManageDownloads).mockReset().mockResolvedValue([]);
  vi.mocked(br.getBisonrelayRates).mockReset().mockResolvedValue({
    dcr_usd: 20,
    source: 'test',
    updated_at: '2026-01-01T00:00:00Z',
  } as Awaited<ReturnType<typeof br.getBisonrelayRates>>);
  vi.mocked(br.startBisonrelayContentGet).mockReset().mockResolvedValue(undefined as never);
  vi.mocked(ln.failedLnPaymentHashes).mockReset().mockResolvedValue(new Set());
  vi.mocked(ln.findNewFailedLnPayment).mockReset().mockResolvedValue(null);
});

afterEach(cleanup);

describe('DownloadEmbed dynamic offer replacement', () => {
  it('dismisses an open payment confirmation when fid or cost changes in place', async () => {
    const view = render(
      <DownloadEmbed
        uid={UID}
        seg={{ download: FID_A, cost: 10_000, filename: 'preview.pdf' }}
      />,
    );

    const openA = await screen.findByRole('button', { name: /^Download \(0\.0001 DCR/ });
    fireEvent.click(openA);
    expect(screen.getByRole('button', { name: 'Pay & download' })).toBeTruthy();

    // Dynamic page replaces the embed at the same index with a 5 DCR offer.
    view.rerender(
      <DownloadEmbed
        uid={UID}
        seg={{ download: FID_B, cost: 500_000_000, filename: 'bundle.bin' }}
      />,
    );

    const staleConfirm = screen.queryByRole('button', { name: 'Pay & download' });
    if (staleConfirm) fireEvent.click(staleConfirm);
    expect(br.startBisonrelayContentGet).not.toHaveBeenCalled();
    expect(screen.queryByRole('button', { name: 'Pay & download' })).toBeNull();

    // Reverting B -> A also requires fresh confirmation rather than restoring stale state.
    view.rerender(
      <DownloadEmbed
        uid={UID}
        seg={{ download: FID_A, cost: 10_000, filename: 'preview.pdf' }}
      />,
    );
    expect(screen.queryByRole('button', { name: 'Pay & download' })).toBeNull();

    // Explicit approval of offer B pays for offer B cleanly.
    view.rerender(
      <DownloadEmbed
        uid={UID}
        seg={{ download: FID_B, cost: 500_000_000, filename: 'bundle.bin' }}
      />,
    );
    fireEvent.click(await screen.findByRole('button', { name: /^Download \(5 DCR/ }));
    fireEvent.click(screen.getByRole('button', { name: 'Pay & download' }));
    await vi.waitFor(() => {
      expect(br.startBisonrelayContentGet).toHaveBeenCalledWith(UID, FID_B, 500_000_000);
    });
  });
});
