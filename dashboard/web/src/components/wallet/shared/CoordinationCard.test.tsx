import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { MsigManualFrame, MsigWallet } from '../../../services/msigApi';

let frames: MsigManualFrame[] = [];

vi.mock('../../bisonrelay/BisonrelayLiveProvider', () => ({
  useBisonrelayLive: () => ({ addListener: () => () => {} }),
}));

vi.mock('../../../services/msigApi', async (importOriginal) => {
  const mod = await importOriginal<typeof import('../../../services/msigApi')>();
  return {
    ...mod,
    getMsigOutbox: vi.fn(async () => frames),
    importMsigFrame: vi.fn(async () => ({ outcome: 'processed', type: 'ready' })),
  };
});

import { CoordinationCard } from './CoordinationCard';
import { importMsigFrame } from '../../../services/msigApi';

afterEach(() => {
  cleanup();
  frames = [];
});

const now = Math.floor(Date.now() / 1000);
const bob = 'bb'.repeat(32);
const carol = 'cc'.repeat(32);

const wallet: MsigWallet = {
  tempId: 'round', label: 'household', m: 2, n: 3, network: 'mainnet', role: 'initiator',
  status: 'activating', transport: 'manual', createdAt: now, updatedAt: now,
  peers: [
    { uid: bob, nick: 'bob', state: 'roster_sent', xpub: 'dpubBob' },
    { uid: carol, nick: 'carol', state: 'ready', xpub: 'dpubCarol', attestSig: 'sigCarol' },
  ],
};

describe('CoordinationCard', () => {
  it('names each message to hand over and offers to mark it handed over', async () => {
    frames = [{ mid: 'm1', toUid: bob, toNick: 'bob', type: 'attest_set', body: '--msig[v=1]--e30=', ts: now }];
    render(<CoordinationCard wallet={wallet} onChanged={() => {}} />);
    expect(await screen.findByText("Everyone's confirmations")).toBeTruthy();
    expect(screen.getByText(/Hand to bob/)).toBeTruthy();
    expect(screen.getByRole('button', { name: /Mark as handed over/ })).toBeTruthy();
  });

  it('lists what it waits for and from whom', async () => {
    render(<CoordinationCard wallet={wallet} onChanged={() => {}} />);
    expect(await screen.findByText('Waiting for')).toBeTruthy();
    const entries = screen.getAllByRole('listitem').map((li) => li.textContent);
    expect(entries).toContain('bob: their key set confirmation');
    expect(entries.some((e) => e?.startsWith('carol'))).toBe(false);
  });
});

describe('CoordinationCard importing', () => {
  it('takes a message from the cosigner named and asks again for the next one', async () => {
    render(<CoordinationCard wallet={wallet} onChanged={() => {}} />);
    const importButton = screen.getByRole('button', { name: 'Import' }) as HTMLButtonElement;
    fireEvent.change(screen.getByLabelText('Coordination message'), { target: { value: '--msig[v=1]--e30=' } });
    expect(importButton.disabled).toBe(true);
    fireEvent.change(screen.getByLabelText('Who handed you this message'), { target: { value: bob } });
    fireEvent.click(importButton);
    expect(await screen.findByText('Imported the key set confirmation from bob.')).toBeTruthy();
    expect(importMsigFrame).toHaveBeenCalledWith({ body: '--msig[v=1]--e30=', id: 'round', fromUid: bob });
    await waitFor(() => expect((screen.getByLabelText('Who handed you this message') as HTMLSelectElement).value).toBe(''));
  });
});
