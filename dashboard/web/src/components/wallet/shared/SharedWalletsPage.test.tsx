import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter } from 'react-router-dom';
import type { MsigWallet } from '../../../services/msigApi';

const wallets: MsigWallet[] = [];

vi.mock('../../bisonrelay/BisonrelayLiveProvider', () => ({
  useBisonrelayLive: () => ({ addListener: () => () => {} }),
}));

vi.mock('../../../services/msigApi', async (importOriginal) => {
  const mod = await importOriginal<typeof import('../../../services/msigApi')>();
  return { ...mod, listMsigWallets: vi.fn(async () => ({ walletName: 'w', wallets })) };
});

import { SharedWalletsPage } from './SharedWalletsPage';

afterEach(() => {
  cleanup();
  wallets.length = 0;
});

const now = Math.floor(Date.now() / 1000);
const shared = (status: string, address: string, label: string): MsigWallet => ({
  tempId: `round-${label}`, label, m: 2, n: 3, network: 'mainnet', role: 'cosigner',
  status, address, peers: [], createdAt: now, updatedAt: now,
});

describe('SharedWalletsPage addresses', () => {
  it('shows the address of an active wallet', async () => {
    wallets.push(shared('active', 'DcActiveSharedAddress', 'live'));
    render(<MemoryRouter><SharedWalletsPage /></MemoryRouter>);
    expect(await screen.findByText('DcActiveSharedAddress')).toBeTruthy();
  });

  it('keeps the address hidden until every cosigner confirmed', async () => {
    wallets.push(shared('confirming', 'DcUnconfirmedSharedAddress', 'pending'));
    render(<MemoryRouter><SharedWalletsPage /></MemoryRouter>);
    expect(await screen.findByText('pending')).toBeTruthy();
    expect(screen.queryByText('DcUnconfirmedSharedAddress')).toBeNull();
    expect(screen.getByText(/Address appears once every cosigner confirms/)).toBeTruthy();
  });
});
