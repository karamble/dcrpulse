import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { MsigWallet } from '../../../services/msigApi';

vi.mock('../../../services/msigApi', async (importOriginal) => {
  const mod = await importOriginal<typeof import('../../../services/msigApi')>();
  return { ...mod, confirmMsigRoster: vi.fn(async () => {}), activateMsigRound: vi.fn(async () => {}) };
});

import { ConfirmRosterCard } from './ConfirmRosterCard';
import { confirmMsigRoster } from '../../../services/msigApi';

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const now = Math.floor(Date.now() / 1000);
const words = [
  'aardvark', 'absurd', 'accrue', 'acme', 'adrift', 'adult', 'afflict', 'ahead',
  'aimless', 'Algol', 'allow', 'alone', 'ammo', 'ancient', 'apple', 'artist',
];

const wallet = (status: 'confirming' | 'reviewing'): MsigWallet => ({
  tempId: 'round-1', label: 'shared', m: 2, n: 3, network: 'mainnet',
  role: status === 'reviewing' ? 'initiator' : 'cosigner', status, createdAt: now, updatedAt: now,
  initiatorUid: 'aa'.repeat(32),
  peers: [{ uid: 'aa'.repeat(32), nick: 'alice', state: 'accepted', xpub: 'dpubAliceKey' }],
});

const renderCard = (status: 'confirming' | 'reviewing', fingerprint: string[] | undefined, canAct = true) =>
  render(<ConfirmRosterCard rec={wallet(status)} fingerprint={fingerprint} canAct={canAct} onDone={() => {}} />);

describe('ConfirmRosterCard fingerprint', () => {
  it('shows all sixteen words in order, in four groups of four', () => {
    const { container } = renderCard('confirming', words);
    for (const w of words) {
      expect(screen.getByText(w)).toBeTruthy();
    }
    const groups = Array.from(container.querySelectorAll('ol'));
    expect(groups.map((g) => g.getAttribute('start'))).toEqual(['1', '5', '9', '13']);
    expect(groups.map((g) => g.textContent?.replace(/\d+/g, ' ').trim().split(/\s+/))).toEqual([
      words.slice(0, 4), words.slice(4, 8), words.slice(8, 12), words.slice(12, 16),
    ]);
  });

  it('refuses to confirm without the words', () => {
    renderCard('confirming', undefined);
    expect(screen.getByText(/fingerprint did not load/).textContent).toContain('Refresh the page');
    expect(screen.queryByRole('checkbox')).toBeNull();
    const button = screen.getByRole('button', { name: 'Confirm and sign' }) as HTMLButtonElement;
    expect(button.disabled).toBe(true);
  });

  it('keeps the confirm button shut until the comparison is ticked', () => {
    renderCard('confirming', words);
    const button = screen.getByRole('button', { name: 'Confirm and sign' }) as HTMLButtonElement;
    expect(button.disabled).toBe(true);
    fireEvent.click(screen.getByLabelText('I compared all 16 words with every cosigner, and they match.'));
    expect(button.disabled).toBe(false);
    fireEvent.click(button);
    expect(screen.getByRole('dialog').textContent).toContain('Confirm the key set');
  });
});

describe('ConfirmRosterCard copy per role', () => {
  it('asks a cosigner to compare the words with everyone but the initiator', () => {
    renderCard('confirming', words);
    expect(screen.getByText('Check who holds the keys')).toBeTruthy();
    const note = screen.getByText(/read these 16 words to each other/).textContent ?? '';
    expect(note).toContain('not through alice');
    expect(note).toContain('They must match word for word');
    expect(note).toContain('The words are not a seed. Never type them anywhere.');
  });

  it('lets the initiator sign at once, since cosigners get the words only after it signs', () => {
    renderCard('reviewing', words);
    expect(screen.getByText(/Your cosigners get it once you sign, and everyone then compares/)).toBeTruthy();
    expect(screen.queryByText('aardvark')).toBeNull();
    expect(screen.queryByRole('checkbox')).toBeNull();
    const button = screen.getByRole('button', { name: 'Sign the key set' }) as HTMLButtonElement;
    expect(button.disabled).toBe(false);
    fireEvent.click(button);
    expect(screen.getByRole('dialog', { name: 'Sign the key set' })).toBeTruthy();
  });

  it('does not hold the initiator back when the words are missing', () => {
    renderCard('reviewing', undefined);
    expect(screen.queryByText(/fingerprint did not load/)).toBeNull();
    expect((screen.getByRole('button', { name: 'Sign the key set' }) as HTMLButtonElement).disabled).toBe(false);
  });

  it('shows the words but no way to sign while another wallet is active', () => {
    renderCard('confirming', words, false);
    expect(screen.getByText('aardvark')).toBeTruthy();
    expect(screen.queryByRole('checkbox')).toBeNull();
    expect(screen.queryByRole('button', { name: 'Confirm and sign' })).toBeNull();
  });
});

describe('ConfirmRosterCard signing failures', () => {
  const sign = () => {
    renderCard('confirming', words);
    fireEvent.click(screen.getByLabelText('I compared all 16 words with every cosigner, and they match.'));
    fireEvent.click(screen.getByRole('button', { name: 'Confirm and sign' }));
    fireEvent.change(screen.getByLabelText('Wallet passphrase'), { target: { value: 'pass' } });
    const buttons = screen.getAllByRole('button', { name: 'Confirm and sign' });
    fireEvent.click(buttons[buttons.length - 1]);
  };

  it('keeps the dialog open on a wrong passphrase', async () => {
    vi.mocked(confirmMsigRoster).mockRejectedValueOnce({ response: { status: 401, data: 'Wrong passphrase' } });
    sign();
    expect(await screen.findByText('Wrong passphrase')).toBeTruthy();
    expect(screen.getByRole('dialog', { name: 'Confirm the key set' })).toBeTruthy();
  });

  it('closes the dialog and shows any other failure on the card', async () => {
    vi.mocked(confirmMsigRoster).mockRejectedValueOnce({ response: { status: 400, data: 'this wallet is not waiting to be confirmed' } });
    sign();
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Confirm the key set' })).toBeNull());
    expect(screen.getByRole('alert').textContent).toContain('this wallet is not waiting to be confirmed');
  });
});
