// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ImportXpubModal } from './ImportXpubModal';
import { importXpub } from '../services/api';
import { useWalletReady } from '../hooks/useWalletReady';

vi.mock('../services/api', () => ({ importXpub: vi.fn(), getAccounts: vi.fn().mockResolvedValue([]) }));
vi.mock('../hooks/useWalletReady', () => ({ useWalletReady: vi.fn() }));

const selected = [0, 1, 2].map((account) => ({
  account,
  name: `acct${account}`,
  editedName: `acct${account}`,
  dpub: `dpub${account}` + 'a'.repeat(100),
  fp: '6ebc8332',
}));

vi.mock('./AccountExportPicker', () => ({
  AccountExportPicker: ({ onSelectionChange }: { onSelectionChange: (s: unknown[]) => void }) => (
    <button type="button" onClick={() => onSelectionChange(selected)}>
      pick
    </button>
  ),
}));

const seconds = async (n: number) => {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(n * 1000);
  });
};

describe('ImportXpubModal device import', () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.mocked(importXpub).mockReset();
    vi.mocked(useWalletReady).mockReturnValue({ isWatchOnly: true } as never);
  });
  afterEach(() => {
    cleanup();
    vi.useRealTimers();
  });

  const start = async (onSuccess = vi.fn()) => {
    render(<ImportXpubModal isOpen onClose={() => {}} onSuccess={onSuccess} />);
    await seconds(0);
    fireEvent.click(screen.getByRole('button', { name: 'pick' }));
    expect(screen.getByRole('button', { name: 'Cancel' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Import 3 accounts' }));
    await seconds(0);
    return onSuccess;
  };

  it('counts down between imports and reports a partial result', async () => {
    vi.mocked(importXpub)
      .mockResolvedValueOnce({ success: true } as never)
      .mockRejectedValueOnce({ response: { data: 'account name taken' } })
      .mockResolvedValueOnce({ success: true } as never);
    const onSuccess = await start();

    expect(importXpub).toHaveBeenCalledTimes(1);
    expect(importXpub).toHaveBeenLastCalledWith(selected[0].dpub, 'acct0', 0, true);
    expect(screen.getByText('imported').className).toContain('text-success');
    expect(screen.getByText('next import in 31 s')).toBeTruthy();
    expect(screen.getByText('waiting')).toBeTruthy();
    await seconds(1);
    expect(screen.getByText('next import in 30 s')).toBeTruthy();
    await seconds(29);
    expect(importXpub).toHaveBeenCalledTimes(1);
    await seconds(1);
    expect(importXpub).toHaveBeenCalledTimes(2);
    expect(screen.getByText('account name taken').className).toContain('text-destructive');
    await seconds(31);
    expect(importXpub).toHaveBeenCalledTimes(3);
    expect(importXpub).toHaveBeenLastCalledWith(selected[2].dpub, 'acct2', 2, true);

    expect(screen.getByText('2 of 3 accounts imported')).toBeTruthy();
    expect(screen.getByText(/1 failed\. Close this window and load the export again to retry\./)).toBeTruthy();
    expect(screen.queryByText('Import Successful!')).toBeNull();
    expect(screen.getAllByRole('button', { name: 'Close' }).length).toBe(2);
    expect(screen.queryByRole('button', { name: 'Cancel' })).toBeNull();
    expect(onSuccess).toHaveBeenCalledTimes(1);
  });

  it('reports a full result', async () => {
    vi.mocked(importXpub).mockResolvedValue({ success: true } as never);
    await start();
    await seconds(62);
    expect(screen.getByText('3 of 3 accounts imported')).toBeTruthy();
    expect(screen.getByText('The wallet now rescans the chain to find their transactions.')).toBeTruthy();
  });

  it('says so when no account was imported', async () => {
    vi.mocked(importXpub).mockResolvedValue({ success: false, message: 'wallet is locked' } as never);
    const onSuccess = await start();
    await seconds(62);
    expect(screen.getByRole('alert').textContent).toContain('No accounts were imported. See the reason on each row.');
    expect(screen.getAllByText('wallet is locked')).toHaveLength(3);
    expect(onSuccess).not.toHaveBeenCalled();
  });

  it('names the Offline signing tab only in a watch-only wallet', async () => {
    vi.mocked(useWalletReady).mockReturnValue({ isWatchOnly: false } as never);
    render(<ImportXpubModal isOpen onClose={() => {}} onSuccess={() => {}} />);
    await seconds(0);
    expect(screen.getByText(/This wallet cannot sign for it\./)).toBeTruthy();
    expect(screen.queryByText(/Offline signing tab/)).toBeNull();
    cleanup();
    vi.mocked(useWalletReady).mockReturnValue({ isWatchOnly: true } as never);
    render(<ImportXpubModal isOpen onClose={() => {}} onSuccess={() => {}} />);
    await seconds(0);
    expect(screen.getByText(/spends through the Offline signing tab\./)).toBeTruthy();
  });
});
