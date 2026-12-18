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

const ownUid = 'bb'.repeat(32);

vi.mock('../../../services/bisonrelayApi', async (importOriginal) => {
  const mod = await importOriginal<typeof import('../../../services/bisonrelayApi')>();
  return { ...mod, getBisonrelayIdentity: vi.fn(async () => ({ identity: ownUid, nick: 'bob' })) };
});

import { IncomingInviteBanner } from './IncomingInviteBanner';
import { acceptMsigInvite, declineMsigInvite } from '../../../services/msigApi';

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

describe('IncomingInviteBanner declining', () => {
  it('asks first and sends the reason to the sender', async () => {
    const card = await show(item({}));
    fireEvent.click(card.getByRole('button', { name: 'Decline' }));
    const dialog = within(screen.getByRole('dialog', { name: 'Decline this invitation?' }));
    expect(dialog.getByText(/This ends the setup of household for everyone\. alice would have to start again\./)).toBeTruthy();
    const reason = dialog.getByLabelText('Reason, sent to alice (optional)') as HTMLInputElement;
    expect(reason.maxLength).toBe(200);
    fireEvent.click(dialog.getByRole('button', { name: 'Cancel' }));
    expect(declineMsigInvite).not.toHaveBeenCalled();

    fireEvent.click(card.getByRole('button', { name: 'Decline' }));
    const again = within(screen.getByRole('dialog', { name: 'Decline this invitation?' }));
    fireEvent.change(again.getByLabelText('Reason, sent to alice (optional)'), { target: { value: 'not now' } });
    fireEvent.click(again.getByRole('button', { name: 'Decline invitation' }));
    await waitFor(() => expect(declineMsigInvite).toHaveBeenCalledWith('round-1', 'not now'));
  });
});

describe('IncomingInviteBanner accept failures', () => {
  const tryAccept = async () => {
    const card = await show(item({}));
    fireEvent.click(card.getByRole('button', { name: 'Accept' }));
    fireEvent.change(screen.getByLabelText('Wallet passphrase'), { target: { value: 'pass' } });
    fireEvent.click(screen.getByRole('button', { name: 'Accept invitation' }));
    return card;
  };

  it('keeps the dialog open on a wrong passphrase', async () => {
    vi.mocked(acceptMsigInvite).mockRejectedValueOnce({ response: { status: 401, data: 'Wrong passphrase' } });
    await tryAccept();
    expect(await screen.findByText('Wrong passphrase')).toBeTruthy();
    expect(screen.getByRole('dialog', { name: 'Join the shared wallet' })).toBeTruthy();
  });

  it('closes the dialog and shows any other failure in the banner', async () => {
    vi.mocked(acceptMsigInvite).mockRejectedValueOnce({ response: { status: 400, data: 'this invite can no longer be accepted' } });
    const card = await tryAccept();
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Join the shared wallet' })).toBeNull());
    expect(card.getByRole('alert').textContent).toContain('this invite can no longer be accepted');
  });
});

describe('IncomingInviteBanner member list', () => {
  const proposedPeers = [
    { uid: ownUid, nick: 'bobby' },
    { uid: 'cc'.repeat(32), nick: 'carol' },
  ];

  it('marks this user in the list of cosigners', async () => {
    const card = await show(item({ proposedPeers }));
    await waitFor(() => expect(card.getByText(/Says the cosigners are:/).textContent).toContain('you, carol'));
  });

  it('marks nobody in an invitation for another wallet, whose identity differs', async () => {
    items = [
      item({ proposedPeers }),
      item({ tempId: 'round-2', label: 'elsewhere', walletName: 'other', proposedPeers, needsSwitch: true }),
    ];
    render(
      <MemoryRouter>
        <IncomingInviteBanner onChanged={() => {}} />
      </MemoryRouter>,
    );
    const here = within((await screen.findByText(/household/)).closest('.rounded-xl') as HTMLElement);
    await waitFor(() => expect(here.getByText(/Says the cosigners are:/).textContent).toContain('you, carol'));
    const there = within(screen.getByText(/elsewhere/).closest('.rounded-xl') as HTMLElement);
    expect(there.getByText(/Says the cosigners are:/).textContent).toContain('bobby, carol');
  });
});
