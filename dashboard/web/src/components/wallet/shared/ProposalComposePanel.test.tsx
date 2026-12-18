import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { ProposalComposePanel } from './ProposalComposePanel';
import type { MsigWallet } from '../../../services/msigApi';

afterEach(cleanup);

const now = Math.floor(Date.now() / 1000);
const wallet = (transport: '' | 'manual'): MsigWallet => ({
  tempId: 'w1', label: 'shared', m: 2, n: 2, network: 'mainnet', role: 'initiator',
  status: 'active', transport, createdAt: now, updatedAt: now,
  peers: [{ uid: 'aa'.repeat(32), nick: 'bob', state: 'ready' }],
});

describe('ProposalComposePanel request lifetime', () => {
  it('offers no cosigner window longer than the request lives', () => {
    render(<ProposalComposePanel wallet={wallet('')} onProposed={() => {}} />);
    const options = screen.getAllByRole('option').map((o) => Number((o as HTMLOptionElement).value));
    expect(options.length).toBeGreaterThan(0);
    for (const secs of options) {
      expect(secs).toBeLessThanOrEqual(86400);
    }
  });

  it('says a request expires after 288 blocks on both transports', () => {
    for (const t of ['', 'manual'] as const) {
      render(<ProposalComposePanel wallet={wallet(t)} onProposed={() => {}} />);
      expect(screen.getByText(/expires after 288 blocks \(about 24 hours\)/)).toBeTruthy();
      cleanup();
    }
  });
});
