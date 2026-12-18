import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom';
import type { MsigPendingItem } from '../../../services/msigApi';

let items: MsigPendingItem[] = [];

vi.mock('../../bisonrelay/BisonrelayLiveProvider', () => ({
  useBisonrelayLive: () => ({ addListener: () => () => {} }),
}));

vi.mock('../../../services/msigApi', async (importOriginal) => {
  const mod = await importOriginal<typeof import('../../../services/msigApi')>();
  return {
    ...mod,
    getMsigPending: vi.fn(async () => items),
    acceptMsigInvite: vi.fn(async () => {}),
    declineMsigInvite: vi.fn(async () => {}),
  };
});

import { IncomingInviteBanner } from './IncomingInviteBanner';
import { acceptMsigInvite } from '../../../services/msigApi';

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  items = [];
});

const item = (over: Partial<MsigPendingItem>): MsigPendingItem => ({
  walletName: 'savings', tempId: 'round-1', label: 'household', m: 2, n: 3, status: 'invited',
  initiatorNick: 'alice', needsSwitch: false, kind: 'invite', ...over,
});

const Where = () => {
  const loc = useLocation();
  return <p data-testid="where">{loc.pathname + loc.hash}</p>;
};

const show = async (it: MsigPendingItem) => {
  items = [it];
  render(
    <MemoryRouter initialEntries={['/wallet/shared']}>
      <Routes>
        <Route
          path="*"
          element={
            <>
              <IncomingInviteBanner onChanged={() => {}} />
              <Where />
            </>
          }
        />
      </Routes>
    </MemoryRouter>,
  );
  const el = (await screen.findByText(/household/)).closest('.rounded-xl') as HTMLElement;
  return Object.assign(within(el), { el });
};

describe('IncomingInviteBanner per kind', () => {
  it('offers to answer an invitation', async () => {
    const card = await show(item({}));
    expect(card.getByText(/alice invited you to/)).toBeTruthy();
    expect(card.getByText(/Any 2 of 3 members can spend\./)).toBeTruthy();
    expect(card.getByRole('button', { name: 'Accept' })).toBeTruthy();
    expect(card.getByRole('button', { name: 'Decline' })).toBeTruthy();
    expect(card.el.querySelector('svg')?.getAttribute('class')).toContain('lucide-user-plus');
  });

  it('sends an invitation for another wallet to the wallet switch', async () => {
    const card = await show(item({ needsSwitch: true }));
    expect(card.getByText(/This invitation belongs to wallet savings\. Switch to it to answer\./)).toBeTruthy();
    expect(card.getByRole('link', { name: 'Switch wallet' }).getAttribute('href')).toBe('/wallet/select');
    expect(card.queryByRole('button', { name: 'Accept' })).toBeNull();
  });

  it('sends the initiator to check the keys', async () => {
    const card = await show(item({ kind: 'activate', status: 'reviewing' }));
    expect(card.getByText(/Everyone joined/)).toBeTruthy();
    expect(card.getByRole('link', { name: 'Review and sign' }).getAttribute('href')).toBe('/wallet/shared/round-1');
    expect(card.el.querySelector('svg')?.getAttribute('class')).toContain('lucide-shield-check');
  });

  it('sends a cosigner to compare the words', async () => {
    const card = await show(item({ kind: 'confirm', status: 'confirming' }));
    expect(card.getByText(/is ready for your check/)).toBeTruthy();
    expect(card.getByText('Compare the 16-word fingerprint with your cosigners, then confirm.')).toBeTruthy();
    expect(card.getByRole('link', { name: 'Compare and confirm' }).getAttribute('href')).toBe('/wallet/shared/round-1');
  });

  it('asks for a wallet switch before a check that needs it', async () => {
    const card = await show(item({ kind: 'confirm', status: 'confirming', needsSwitch: true }));
    expect(card.getByRole('link', { name: 'Switch wallet' })).toBeTruthy();
    expect(card.queryByRole('link', { name: 'Compare and confirm' })).toBeNull();
  });

  it('says a setup on this wallet finishes by itself', async () => {
    const card = await show(item({ kind: 'resume', status: 'pending_import' }));
    expect(card.getByText(/Finishing/)).toBeTruthy();
    expect(card.getByText('Importing its addresses. No action needed.')).toBeTruthy();
    expect(card.queryByRole('link')).toBeNull();
    expect(card.queryByRole('button')).toBeNull();
  });

  it('asks for the switch that finishes a setup on another wallet', async () => {
    const card = await show(item({ kind: 'resume', status: 'pending_import', needsSwitch: true }));
    expect(card.getByText(/is verified/)).toBeTruthy();
    expect(card.getByText('Switch to wallet savings to finish setting it up.')).toBeTruthy();
    expect(card.getByRole('link', { name: 'Switch wallet' })).toBeTruthy();
  });
});

describe('IncomingInviteBanner accepting', () => {
  const accept = async (transport: '' | 'manual') => {
    const card = await show(item({ transport }));
    fireEvent.click(card.getByRole('button', { name: 'Accept' }));
    fireEvent.change(screen.getByLabelText('Wallet passphrase'), { target: { value: 'pass' } });
    fireEvent.click(screen.getByRole('button', { name: 'Accept invitation' }));
    await waitFor(() => expect(acceptMsigInvite).toHaveBeenCalledWith('round-1', 'pass'));
  };

  it('lands a manual invitation on the Coordination card, where the acceptance waits', async () => {
    await accept('manual');
    await waitFor(() =>
      expect(screen.getByTestId('where').textContent).toBe('/wallet/shared/round-1#coordination'),
    );
  });

  it('stays put for an invitation that travels over Bison Relay', async () => {
    await accept('');
    expect(screen.getByTestId('where').textContent).toBe('/wallet/shared');
  });
});
