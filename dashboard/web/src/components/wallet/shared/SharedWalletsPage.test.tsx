import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter } from 'react-router-dom';
import type { MsigWallet } from '../../../services/msigApi';

const wallets: MsigWallet[] = [];

vi.mock('../../bisonrelay/BisonrelayLiveProvider', () => ({
  useBisonrelayLive: () => ({ addListener: () => () => {} }),
}));

vi.mock('../../../services/msigApi', async (importOriginal) => {
  const mod = await importOriginal<typeof import('../../../services/msigApi')>();
  return {
    ...mod,
    listMsigWallets: vi.fn(async () => ({ walletName: 'main', wallets })),
    getMsigPending: vi.fn(async () => []),
    hideMsigWallet: vi.fn(async () => {}),
  };
});

import { SharedWalletsPage } from './SharedWalletsPage';
import { hideMsigWallet } from '../../../services/msigApi';

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  wallets.length = 0;
});

const now = Math.floor(Date.now() / 1000);
const shared = (status: string, label: string, over: Partial<MsigWallet> = {}): MsigWallet => ({
  tempId: `round-${label}`, label, m: 2, n: 3, network: 'mainnet', role: 'cosigner',
  status, address: `DcIdentityAddressOf${label}`, peers: [], createdAt: now, updatedAt: now,
  ...over,
});

const renderPage = () =>
  render(
    <MemoryRouter>
      <SharedWalletsPage />
    </MemoryRouter>,
  );

const section = (title: string) => {
  const heading = screen.getByRole('heading', { name: title });
  return within(heading.closest('section') as HTMLElement);
};

describe('SharedWalletsPage cards', () => {
  it('shows the balance of an active wallet, not its identity address', async () => {
    wallets.push(shared('active', 'live', { balanceAtoms: 150_000_000 }));
    renderPage();
    expect(await screen.findByText('1.50000000 DCR')).toBeTruthy();
    expect(screen.queryByText('DcIdentityAddressOflive')).toBeNull();
    expect(screen.queryByText(/Address appears once every cosigner confirms/)).toBeNull();
  });

  it('keeps the address hidden until every cosigner confirmed', async () => {
    wallets.push(shared('attested', 'pending'));
    renderPage();
    expect(await screen.findByText('pending')).toBeTruthy();
    expect(screen.queryByText('DcIdentityAddressOfpending')).toBeNull();
    expect(screen.getByText(/Address appears once every cosigner confirms/)).toBeTruthy();
  });

  it('names the wallet the list belongs to and reads a setup being finished plainly', async () => {
    wallets.push(shared('pending_import', 'importing'));
    renderPage();
    expect((await screen.findByText(/Shared wallets of wallet/)).textContent).toBe('Shared wallets of wallet main.');
    expect(screen.getByText('Finishing setup')).toBeTruthy();
  });
});

describe('SharedWalletsPage sections', () => {
  it('groups wallets by what they need', async () => {
    wallets.push(
      shared('confirming', 'check-me'),
      shared('active', 'approve-me', {
        proposals: {
          tx: {
            txid: 'ab'.repeat(32), role: 'cosigner', status: 'incoming', rawTx: '', sigCount: 1,
            inputs: [], outputs: [], feeAtoms: 0, createdAt: now, updatedAt: now,
          },
        },
      }),
      shared('active', 'running'),
      shared('inviting', 'starting', { role: 'initiator' }),
      shared('failed', 'gone', { failReason: 'cancelled locally' }),
    );
    renderPage();
    await screen.findByText('check-me');
    expect(section('Needs you').getByText('check-me')).toBeTruthy();
    expect(section('Needs you').getByText('approve-me')).toBeTruthy();
    expect(section('Active').getByText('running')).toBeTruthy();
    expect(section('Active').queryByText('approve-me')).toBeNull();
    expect(section('Setting up').getByText('starting')).toBeTruthy();
    const ended = screen.getByText('Ended (1)').closest('details') as HTMLElement;
    expect(ended.hasAttribute('open')).toBe(false);
    expect(within(ended).getByText('gone')).toBeTruthy();
    expect(within(ended).getByText('You cancelled this setup.')).toBeTruthy();
  });

  it('clears an ended setup and keeps cleared ones out until asked', async () => {
    wallets.push(shared('declined', 'said-no'), shared('failed', 'cleared-one', { hidden: true }));
    renderPage();
    const ended = (await screen.findByText('Ended (1)')).closest('details') as HTMLElement;
    expect(within(ended).queryByText('cleared-one')).toBeNull();

    fireEvent.click(within(ended).getByRole('button', { name: 'Clear said-no from the list' }));
    await waitFor(() => expect(hideMsigWallet).toHaveBeenCalledWith('round-said-no', true));

    fireEvent.click(within(ended).getByLabelText('Show cleared (1)'));
    expect(within(ended).getByText('cleared-one')).toBeTruthy();
    fireEvent.click(within(ended).getByRole('button', { name: 'Restore cleared-one to the list' }));
    await waitFor(() => expect(hideMsigWallet).toHaveBeenCalledWith('round-cleared-one', false));
  });
});
