import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import type { MsigDetail, MsigWallet } from '../../../services/msigApi';

let detail: MsigDetail;

vi.mock('../../bisonrelay/BisonrelayLiveProvider', () => ({
  useBisonrelayLive: () => ({ addListener: () => () => {} }),
}));

vi.mock('../../../services/msigApi', async (importOriginal) => {
  const mod = await importOriginal<typeof import('../../../services/msigApi')>();
  return { ...mod, getMsigDetail: vi.fn(async () => detail) };
});

import { SharedWalletDetailPage } from './SharedWalletDetailPage';

afterEach(cleanup);

const now = Math.floor(Date.now() / 1000);
const words = [
  'aardvark', 'absurd', 'accrue', 'acme', 'adrift', 'adult', 'afflict', 'ahead',
  'aimless', 'Algol', 'allow', 'alone', 'ammo', 'ancient', 'apple', 'artist',
];

const record = (status: string): MsigWallet => ({
  tempId: 'round-1', label: 'household', m: 2, n: 2, network: 'mainnet', role: 'cosigner',
  status, address: 'DcSharedWalletIdentityAddress', createdAt: now, updatedAt: now,
  peers: [{ uid: 'aa'.repeat(32), nick: 'alice', state: 'accepted', xpub: 'dpubAliceKey' }],
  proposals: {
    tx1: {
      txid: 'ab'.repeat(32), role: 'cosigner', status: 'incoming', rawTx: '', sigCount: 1,
      inputs: [], outputs: [{ address: 'DsRecipientOfTheRequest', atoms: 100_000_000, isChange: false }],
      feeAtoms: 10_000, fromNick: 'alice', createdAt: now, updatedAt: now,
    },
  },
});

const show = (status: string, isActiveWallet: boolean) => {
  detail = {
    record: record(status), walletName: 'savings', isActiveWallet, balanceAtoms: 0,
    keySetFingerprint: words,
  };
  render(
    <MemoryRouter initialEntries={['/wallet/shared/round-1']}>
      <Routes>
        <Route path="/wallet/shared/:id" element={<SharedWalletDetailPage />} />
      </Routes>
    </MemoryRouter>,
  );
};

describe('SharedWalletDetailPage while another wallet is active', () => {
  it('points to the wallet switch and hides every action', async () => {
    show('active', false);
    expect(await screen.findByText('This shared wallet belongs to wallet savings')).toBeTruthy();
    expect(screen.getByRole('link', { name: 'Switch wallet' }).getAttribute('href')).toBe('/wallet/select');
    expect(screen.queryByRole('button', { name: 'Approve' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Decline' })).toBeNull();
    expect(screen.queryByRole('button', { name: /Backup card/ })).toBeNull();
    expect(screen.queryByText(/Switch to wallet savings to/)).toBeNull();
  });

  it('shows the words of a pending confirmation but no way to sign', async () => {
    show('confirming', false);
    expect(await screen.findByText('aardvark')).toBeTruthy();
    expect(screen.getByRole('link', { name: 'Switch wallet' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Confirm and sign' })).toBeNull();
  });
});

describe('SharedWalletDetailPage on its own wallet', () => {
  it('hands the fingerprint to the confirm step', async () => {
    show('confirming', true);
    expect(await screen.findByRole('button', { name: 'Confirm and sign' })).toBeTruthy();
    for (const w of words) {
      expect(screen.getByText(w)).toBeTruthy();
    }
    expect(screen.queryByText(/fingerprint did not load/)).toBeNull();
    expect(screen.queryByRole('link', { name: 'Switch wallet' })).toBeNull();
  });

  it('keeps the words on screen once signed, for cosigners still comparing', async () => {
    show('attested', true);
    expect(await screen.findByText('Read these words out when a cosigner asks to compare.')).toBeTruthy();
    expect(screen.getByText('artist')).toBeTruthy();
  });
});
