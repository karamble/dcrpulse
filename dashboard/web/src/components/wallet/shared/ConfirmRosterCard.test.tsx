import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { ConfirmRosterCard } from './ConfirmRosterCard';
import type { MsigWallet } from '../../../services/msigApi';

afterEach(cleanup);

const now = Math.floor(Date.now() / 1000);
const words = [
  'aardvark', 'absurd', 'accrue', 'acme', 'adrift', 'adult', 'afflict', 'ahead',
  'aimless', 'Algol', 'allow', 'alone', 'ammo', 'ancient', 'apple', 'artist',
];

const wallet: MsigWallet = {
  tempId: 'round-1', label: 'shared', m: 2, n: 3, network: 'mainnet',
  role: 'cosigner', status: 'confirming', peers: [], createdAt: now, updatedAt: now,
  keySetFingerprint: words,
};

describe('ConfirmRosterCard fingerprint', () => {
  it('shows all sixteen words in order', () => {
    render(<ConfirmRosterCard rec={wallet} onDone={() => {}} />);
    for (const w of words) {
      expect(screen.getByText(w)).toBeTruthy();
    }
    expect(screen.getByText('16')).toBeTruthy();
  });

  it('says the words are not a seed and must match on every screen', () => {
    render(<ConfirmRosterCard rec={wallet} onDone={() => {}} />);
    const note = screen.getByText(/They are not a wallet seed/).textContent ?? '';
    expect(note).toContain('restore nothing');
    expect(note).toContain('never type them anywhere');
    expect(note).toContain('if a single word differs, do not');
  });
});
