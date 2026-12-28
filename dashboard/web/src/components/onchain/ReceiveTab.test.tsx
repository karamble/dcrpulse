// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ReceiveTab } from './ReceiveTab';
import { getAccounts, getNextAddress } from '../../services/api';

vi.mock('../../services/api', () => ({ getAccounts: vi.fn(), getNextAddress: vi.fn() }));
vi.mock('../../hooks/useWalletReady', () => ({ useWalletReady: () => ({ isWatchOnly: true }) }));

const account = (accountNumber: number, accountName: string) =>
  ({ accountNumber, accountName, totalBalance: 0 }) as Awaited<ReturnType<typeof getAccounts>>[number];

beforeEach(() => {
  vi.mocked(getAccounts).mockReset().mockResolvedValue([account(0, 'default'), account(1, 'savings')]);
  vi.mocked(getNextAddress).mockReset();
});

afterEach(cleanup);

describe('ReceiveTab', () => {
  it('shows the number of the address, as a hardware wallet names it', async () => {
    vi.mocked(getNextAddress).mockResolvedValue({ address: 'DsAddrThree', accountNumber: 0, index: 3 });
    render(<ReceiveTab />);
    fireEvent.click(await screen.findByRole('button', { name: /Generate new address/ }));
    expect(await screen.findByText('Address #3')).toBeTruthy();
    expect(getNextAddress).toHaveBeenCalledWith(0);

    // Index 0 is a number too, and each new address brings its own.
    vi.mocked(getNextAddress).mockResolvedValue({ address: 'DsAddrZero', accountNumber: 0, index: 0 });
    fireEvent.click(screen.getByRole('button', { name: /New address/ }));
    expect(await screen.findByText('Address #0')).toBeTruthy();
    expect(screen.queryByText('Address #3')).toBeNull();
  });

  it('shows the plain label when the wallet reports no number', async () => {
    vi.mocked(getNextAddress).mockResolvedValue({ address: 'DsAddrPlain', accountNumber: 0 });
    render(<ReceiveTab />);
    fireEvent.click(await screen.findByRole('button', { name: /Generate new address/ }));
    expect(await screen.findByText('Address')).toBeTruthy();
    expect(screen.queryByText(/Address #/)).toBeNull();
  });

  it('drops the number with the address when the account changes', async () => {
    vi.mocked(getNextAddress).mockResolvedValue({ address: 'DsAddrThree', accountNumber: 0, index: 3 });
    render(<ReceiveTab />);
    fireEvent.click(await screen.findByRole('button', { name: /Generate new address/ }));
    expect(await screen.findByText('Address #3')).toBeTruthy();
    fireEvent.change(screen.getByRole('combobox'), { target: { value: '1' } });
    expect(screen.queryByText(/Address #/)).toBeNull();

    // An address without a number for the other account shows none.
    vi.mocked(getNextAddress).mockResolvedValue({ address: 'DsAddrOther', accountNumber: 1 });
    fireEvent.click(screen.getByRole('button', { name: /Generate new address/ }));
    expect(await screen.findByText('Address')).toBeTruthy();
    expect(screen.queryByText(/Address #/)).toBeNull();
    expect(getNextAddress).toHaveBeenLastCalledWith(1);
  });
});
