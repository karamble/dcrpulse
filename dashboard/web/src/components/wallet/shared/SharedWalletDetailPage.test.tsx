import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import type { MsigDetail, MsigWallet } from '../../../services/msigApi';
import type { BisonrelayStage } from '../../../services/bisonrelayApi';

let detail: MsigDetail;
let relayStage: BisonrelayStage = 'ready';

vi.mock('../../bisonrelay/BisonrelayLiveProvider', () => ({
  useBisonrelayLive: () => ({ addListener: () => () => {} }),
}));

vi.mock('../../../services/msigApi', async (importOriginal) => {
  const mod = await importOriginal<typeof import('../../../services/msigApi')>();
  return {
    ...mod,
    getMsigDetail: vi.fn(async () => detail),
    getMsigOutbox: vi.fn(async () => []),
    refreshMsig: vi.fn(async () => {}),
    cancelMsigRound: vi.fn(async () => {}),
    getMsigBackup: vi.fn(async () => ({ cardVersion: 3, record: {} })),
  };
});

vi.mock('../../../services/bisonrelayApi', async (importOriginal) => {
  const mod = await importOriginal<typeof import('../../../services/bisonrelayApi')>();
  return {
    ...mod,
    getBisonrelayStatus: vi.fn(async () => ({ stage: relayStage, lastUpdated: new Date().toISOString() })),
  };
});

vi.mock('./useMsigEvents', async (importOriginal) => {
  const mod = await importOriginal<typeof import('./useMsigEvents')>();
  return { ...mod, useMsigEvents: vi.fn(mod.useMsigEvents) };
});

vi.mock('../../../utils/files', async (importOriginal) => {
  const mod = await importOriginal<typeof import('../../../utils/files')>();
  return { ...mod, downloadBlob: vi.fn() };
});

import { SharedWalletDetailPage, backupFileName } from './SharedWalletDetailPage';
import { downloadBlob } from '../../../utils/files';
import { DialogProvider } from '../../common/DialogProvider';
import { useMsigEvents } from './useMsigEvents';
import { cancelMsigRound, getMsigDetail, getMsigOutbox, refreshMsig } from '../../../services/msigApi';
import { getBisonrelayStatus } from '../../../services/bisonrelayApi';
import { toYMDTime } from '../../../utils/date';

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  relayStage = 'ready';
});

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

const show = (
  status: string,
  isActiveWallet: boolean,
  transport: '' | 'manual' = '',
  extra: Partial<MsigDetail> = {},
  recordOver: Partial<MsigWallet> = {},
) => {
  detail = {
    record: { ...record(status), transport, ...recordOver }, walletName: 'savings', isActiveWallet, balanceAtoms: 0,
    keySetFingerprint: words, ...extra,
  };
  render(
    <DialogProvider>
      <MemoryRouter initialEntries={['/wallet/shared/round-1']}>
        <Routes>
          <Route path="/wallet/shared/:id" element={<SharedWalletDetailPage />} />
        </Routes>
      </MemoryRouter>
    </DialogProvider>,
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

  it('keeps the words on screen once signed, to compare while the setup finishes', async () => {
    show('attested', true);
    expect(
      await screen.findByText('Compare these words with every cosigner now. They must match word for word.'),
    ).toBeTruthy();
    expect(screen.getByText('artist')).toBeTruthy();
  });

  it('asks the initiator to compare the words right after signing', async () => {
    show('activating', true);
    expect(
      await screen.findByText('Compare these words with every cosigner now. They must match word for word.'),
    ).toBeTruthy();
  });

  it('keeps the words to read out once the wallet is active', async () => {
    show('active', true);
    expect(await screen.findByText('Read these words out when a cosigner asks to compare.')).toBeTruthy();
    expect(screen.queryByText(/Compare these words with every cosigner now/)).toBeNull();
  });
});

describe('SharedWalletDetailPage and Bison Relay', () => {
  const offline = /Bison Relay is not connected\. Messages to your cosigners wait until it is\./;

  it('warns while the relay is not ready and links to it', async () => {
    relayStage = 'needs-identity';
    show('active', true);
    expect(await screen.findByText(offline)).toBeTruthy();
    expect(screen.getByRole('link', { name: 'Open Bison Relay' }).getAttribute('href')).toBe('/br');
  });

  it('stays quiet while the relay is ready', async () => {
    show('active', true);
    await waitFor(() => expect(getBisonrelayStatus).toHaveBeenCalled());
    expect(screen.queryByText(offline)).toBeNull();
  });

  it('does not ask about the relay for a wallet coordinated by hand', async () => {
    relayStage = 'needs-identity';
    show('active', true, 'manual');
    expect(await screen.findByText('household')).toBeTruthy();
    expect(getBisonrelayStatus).not.toHaveBeenCalled();
    expect(screen.queryByText(offline)).toBeNull();
  });

  it('does not ask about the relay while another wallet is active', async () => {
    relayStage = 'needs-identity';
    show('active', false);
    expect(await screen.findByText('This shared wallet belongs to wallet savings')).toBeTruthy();
    expect(getBisonrelayStatus).not.toHaveBeenCalled();
  });
});

describe('SharedWalletDetailPage refresh', () => {
  it('asks the engine to catch up, then reloads the wallet and its hand-over list', async () => {
    show('active', true, 'manual');
    const button = await screen.findByRole('button', { name: 'Refresh' });
    await waitFor(() => expect(getMsigOutbox).toHaveBeenCalled());
    const details = vi.mocked(getMsigDetail).mock.calls.length;
    const outboxes = vi.mocked(getMsigOutbox).mock.calls.length;
    fireEvent.click(button);
    await waitFor(() => expect(refreshMsig).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(vi.mocked(getMsigDetail).mock.calls.length).toBe(details + 1));
    await waitFor(() => expect(vi.mocked(getMsigOutbox).mock.calls.length).toBeGreaterThan(outboxes));
  });
});

describe('SharedWalletDetailPage live data', () => {
  it('polls the wallet and its hand-over list every 30 seconds', async () => {
    show('active', true, 'manual');
    expect(await screen.findByText('household')).toBeTruthy();
    await waitFor(() => expect(getMsigOutbox).toHaveBeenCalled());
    const polling = vi.mocked(useMsigEvents).mock.calls.filter(([, opts]) => opts?.pollMs === 30_000);
    const loads = new Set(polling.map(([load]) => load));
    expect(loads.size).toBeGreaterThanOrEqual(2);
  });
});

describe('SharedWalletDetailPage setup', () => {
  it('shows the steps, the deadline and the answer to an invitation', async () => {
    const expires = Math.floor(Date.now() / 1000) + 3 * 86400;
    show('invited', true, '', { setupExpiresAt: expires });
    expect(await screen.findByRole('heading', { name: 'Setup' })).toBeTruthy();
    expect(screen.getByRole('listitem', { current: 'step' }).textContent).toContain('You join');
    expect(screen.getByRole('button', { name: 'Accept' })).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Decline' })).toBeTruthy();
    expect(screen.getByText(`Setup must finish by ${toYMDTime(expires * 1000)}.`)).toBeTruthy();
    expect(screen.getByText(/Do not\s+send funds before then\./)).toBeTruthy();
  });

  it('offers no answer to an invitation while another wallet is active', async () => {
    show('invited', false);
    expect(await screen.findByRole('heading', { name: 'Setup' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Accept' })).toBeNull();
  });

  it('says how far each member is', async () => {
    show('attested', true);
    const card = (await screen.findByRole('heading', { name: 'Cosigners' })).closest('.rounded-xl') as HTMLElement;
    expect(card.textContent).toContain('alice');
    expect(card.textContent).toContain('Joined');
    expect(card.textContent).toContain('Invited');
  });
});

describe('SharedWalletDetailPage payments', () => {
  it('pins a request waiting for approval to the top', async () => {
    show('active', true);
    const pinned = await screen.findByText('A payment needs your approval');
    const alert = pinned.closest('[class*="border"]') as HTMLElement;
    expect(within(alert).getByRole('link', { name: 'Review' }).getAttribute('href')).toContain('#payments');
    expect(document.getElementById('payments')).toBeTruthy();
  });

  it('does not pin a request this wallet cannot answer now', async () => {
    show('active', false);
    expect(await screen.findByText('This shared wallet belongs to wallet savings')).toBeTruthy();
    expect(screen.queryByText('A payment needs your approval')).toBeNull();
  });

  it('offers the balance not committed to a pending payment', async () => {
    show('active', true, '', {
      balanceAtoms: 500_000_000,
      utxos: [
        { txid: 'aa'.repeat(32), vout: 0, tree: 0, atoms: 300_000_000, confirmations: 6 },
        { txid: 'bb'.repeat(32), vout: 0, tree: 0, atoms: 200_000_000, confirmations: 6, locked: true },
      ],
    });
    expect(await screen.findByText('Available: 3.00000000 DCR')).toBeTruthy();
  });
});

describe('SharedWalletDetailPage cancel setup', () => {
  it('asks before cancelling and keeps waiting when told to', async () => {
    show('inviting', true, '', {}, { role: 'initiator' });
    const button = await screen.findByRole('button', { name: /Cancel setup/ });
    fireEvent.click(button);
    const dialog = within(screen.getByRole('dialog', { name: 'Cancel the setup of household?' }));
    expect(dialog.getByText(/Every invited cosigner is told it is cancelled/)).toBeTruthy();
    fireEvent.click(dialog.getByRole('button', { name: 'Keep waiting' }));
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Cancel the setup of household?' })).toBeNull());
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(cancelMsigRound).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole('button', { name: /Cancel setup/ }));
    fireEvent.click(within(screen.getByRole('dialog', { name: 'Cancel the setup of household?' })).getByRole('button', { name: 'Cancel setup' }));
    await waitFor(() => expect(cancelMsigRound).toHaveBeenCalledWith('round-1'));
  });
});

describe('SharedWalletDetailPage backup', () => {
  const reminder = 'Download the backup card';

  it('reminds an active wallet to take its card until it has', async () => {
    show('active', true);
    const alert = (await screen.findByText(reminder)).closest('[class*="border"]') as HTMLElement;
    expect(alert.textContent).toContain('Your seed alone cannot recover this shared wallet.');
    expect(alert.textContent).toContain('It cannot spend');
    const loads = vi.mocked(getMsigDetail).mock.calls.length;
    fireEvent.click(within(alert).getByRole('button', { name: 'Download backup card' }));
    await waitFor(() => expect(downloadBlob).toHaveBeenCalled());
    expect(vi.mocked(downloadBlob).mock.calls[0][1]).toBe('shared-wallet-household-backup-card.json');
    // The page reloads, so the reminder goes once the backend notes the export.
    await waitFor(() => expect(vi.mocked(getMsigDetail).mock.calls.length).toBeGreaterThan(loads));
  });

  it('stops reminding once the card was taken', async () => {
    show('active', true, '', {}, { backupExportedAt: Math.floor(Date.now() / 1000) - 3600 });
    expect(await screen.findByRole('button', { name: /Download backup card/ })).toBeTruthy();
    expect(screen.queryByText(reminder)).toBeNull();
  });

  it('does not remind a wallet that cannot take the card now', async () => {
    show('active', false);
    expect(await screen.findByText('This shared wallet belongs to wallet savings')).toBeTruthy();
    expect(screen.queryByText(reminder)).toBeNull();
  });

  it('names the card file after the wallet, safely', () => {
    expect(backupFileName('Team Treasury / 2nd')).toBe('shared-wallet-team-treasury-2nd-backup-card.json');
    expect(backupFileName('***')).toBe('shared-wallet-wallet-backup-card.json');
  });

  it('says the chain is being searched after a restore', async () => {
    show('active', true, '', {}, { pendingRescan: { from: 100, requestedAt: Date.now() * 1e6 } });
    expect(await screen.findByText(/Searching the chain for this wallet's payments\./)).toBeTruthy();
  });
});
