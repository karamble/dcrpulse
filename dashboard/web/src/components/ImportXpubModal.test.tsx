// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ImportXpubModal } from './ImportXpubModal';
import { importAccounts, importXpub } from '../services/api';
import { useWalletReady } from '../hooks/useWalletReady';

vi.mock('../services/api', () => ({
  importAccounts: vi.fn(),
  importXpub: vi.fn(),
  getAccounts: vi.fn().mockResolvedValue([]),
}));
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

// added answers for every selected account as imported.
const added = selected.map((en) => ({ accountName: en.editedName, accountIndex: en.account, imported: true }));

describe('ImportXpubModal device import', () => {
  beforeEach(() => {
    vi.mocked(importAccounts).mockReset();
    vi.mocked(importXpub).mockReset();
    vi.mocked(useWalletReady).mockReturnValue({ isWatchOnly: true } as never);
  });
  afterEach(cleanup);

  const start = async (onSuccess = vi.fn()) => {
    render(<ImportXpubModal isOpen onClose={() => {}} onSuccess={onSuccess} />);
    fireEvent.click(screen.getByRole('button', { name: 'pick' }));
    expect(screen.getByRole('button', { name: 'Cancel' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Import 3 accounts' }));
    return onSuccess;
  };

  it('adds the selection in one request, says to wait meanwhile and reports a partial result', async () => {
    let finish: (results: unknown) => void = () => {};
    vi.mocked(importAccounts).mockReturnValue(new Promise((resolve) => { finish = resolve as never; }) as never);
    const onSuccess = await start();

    expect(await screen.findByText('Please wait, creating accounts')).toBeTruthy();
    expect(screen.getByText(/Adding 3 accounts of the device to the\s+wallet\. Keep this window open\./)).toBeTruthy();
    expect(screen.getAllByText('importing…')).toHaveLength(3);
    expect(importAccounts).toHaveBeenCalledTimes(1);
    expect(vi.mocked(importAccounts).mock.calls[0][0]).toEqual([
      { xpub: selected[0].dpub, accountName: 'acct0', accountIndex: 0 },
      { xpub: selected[1].dpub, accountName: 'acct1', accountIndex: 1 },
      { xpub: selected[2].dpub, accountName: 'acct2', accountIndex: 2 },
    ]);
    expect(importXpub).not.toHaveBeenCalled();
    expect(onSuccess).not.toHaveBeenCalled();
    expect(screen.queryByText(/accounts imported/)).toBeNull();

    finish([
      { accountName: 'acct0', accountIndex: 0, imported: true },
      { accountName: 'acct1', accountIndex: 1, imported: false, error: 'account name taken' },
      { accountName: 'acct2', accountIndex: 2, imported: true },
    ]);
    expect(await screen.findByText('2 of 3 accounts imported')).toBeTruthy();
    expect(screen.queryByText('Please wait, creating accounts')).toBeNull();
    const done = screen.getAllByText('imported');
    expect(done).toHaveLength(2);
    expect(done[0].className).toContain('text-success');
    // The reason stands on the row of the account it belongs to.
    const reason = screen.getByText('account name taken');
    expect(reason.className).toContain('text-destructive');
    expect(reason.parentElement!.textContent).toContain("acct1 (m/44'/42'/1')");
    expect(screen.getByText(/1 failed\. Close this window and load the export again to retry\./)).toBeTruthy();
    expect(screen.queryByText('Import Successful!')).toBeNull();
    expect(screen.getAllByRole('button', { name: 'Close' }).length).toBe(2);
    expect(screen.queryByRole('button', { name: 'Cancel' })).toBeNull();
    expect(onSuccess).toHaveBeenCalledTimes(1);
  });

  it('reports a full result', async () => {
    vi.mocked(importAccounts).mockResolvedValue(added);
    await start();
    expect(await screen.findByText('3 of 3 accounts imported')).toBeTruthy();
    expect(screen.getByText('The wallet now rescans the chain to find their transactions.')).toBeTruthy();
    expect(screen.getAllByText('imported')).toHaveLength(3);
  });

  it('counts an account as failed when it is in the wallet without its device index', async () => {
    vi.mocked(importAccounts).mockResolvedValue([
      added[0],
      { ...added[1], error: 'account imported, its device index was not recorded: no config' },
      added[2],
    ]);
    await start();
    expect(await screen.findByText('2 of 3 accounts imported')).toBeTruthy();
    expect(screen.getByText(/its device index was not recorded/).className).toContain('text-destructive');
  });

  it('says so when no account was imported', async () => {
    vi.mocked(importAccounts).mockResolvedValue(
      added.map((r) => ({ ...r, imported: false, error: 'wallet is locked' })),
    );
    const onSuccess = await start();
    await waitFor(() =>
      expect(screen.getByRole('alert').textContent).toContain('No accounts were imported. See the reason on each row.'),
    );
    expect(screen.getAllByText('wallet is locked')).toHaveLength(3);
    expect(onSuccess).not.toHaveBeenCalled();
  });

  it('shows why the request was refused on every row', async () => {
    vi.mocked(importAccounts).mockRejectedValue({ response: { data: 'Too many requests' } });
    const onSuccess = await start();
    await waitFor(() => expect(screen.getAllByText('Too many requests')).toHaveLength(3));
    expect(screen.getByRole('alert').textContent).toContain('No accounts were imported.');
    expect(screen.queryByText('Please wait, creating accounts')).toBeNull();
    expect(onSuccess).not.toHaveBeenCalled();
  });

  it('marks an account the answer leaves out as not imported', async () => {
    vi.mocked(importAccounts).mockResolvedValue(added.slice(0, 2));
    await start();
    expect(await screen.findByText('2 of 3 accounts imported')).toBeTruthy();
    expect(screen.getByText('not imported').parentElement!.textContent).toContain('acct2');
  });

  it('names the Offline signing tab only in a watch-only wallet', async () => {
    vi.mocked(useWalletReady).mockReturnValue({ isWatchOnly: false } as never);
    render(<ImportXpubModal isOpen onClose={() => {}} onSuccess={() => {}} />);
    expect(screen.getByText(/This wallet cannot sign for it\./)).toBeTruthy();
    expect(screen.queryByText(/Offline signing tab/)).toBeNull();
    cleanup();
    vi.mocked(useWalletReady).mockReturnValue({ isWatchOnly: true } as never);
    render(<ImportXpubModal isOpen onClose={() => {}} onSuccess={() => {}} />);
    expect(screen.getByText(/spends through the Offline signing tab\./)).toBeTruthy();
  });
});

describe('ImportXpubModal typed key', () => {
  beforeEach(() => {
    vi.mocked(importAccounts).mockReset();
    vi.mocked(importXpub).mockReset();
    vi.mocked(useWalletReady).mockReturnValue({ isWatchOnly: true } as never);
  });
  afterEach(cleanup);

  it('still imports one typed key through the single import', async () => {
    vi.mocked(importXpub).mockResolvedValue({ success: true } as never);
    const key = 'dpub' + 'z'.repeat(100);
    render(<ImportXpubModal isOpen onClose={() => {}} onSuccess={() => {}} />);
    fireEvent.change(screen.getByPlaceholderText('dpub...'), { target: { value: key } });
    fireEvent.change(screen.getByLabelText(/Account Name/), { target: { value: 'spending' } });
    fireEvent.click(screen.getByRole('button', { name: 'Import Xpub' }));
    await waitFor(() => expect(importXpub).toHaveBeenCalledTimes(1));
    expect(vi.mocked(importXpub).mock.calls[0].slice(0, 2)).toEqual([key, 'spending']);
    expect(importAccounts).not.toHaveBeenCalled();
  });
});
