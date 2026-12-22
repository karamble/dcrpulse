// Copyright (c) 2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as api from '../../services/api';
import { OfflineSigningTab } from './OfflineSigningTab';

vi.mock('../../services/api', async (original) => ({
  ...(await original<typeof import('../../services/api')>()),
  getAccounts: vi.fn(),
  fetchDeviceBalance: vi.fn(),
  decodeSignedTransaction: vi.fn(),
  broadcastSignedTransaction: vi.fn(),
}));

beforeEach(() => {
  vi.mocked(api.getAccounts).mockReset().mockResolvedValue([]);
  vi.mocked(api.fetchDeviceBalance).mockReset().mockResolvedValue({
    balanceB64: '',
    balanceUR: '',
    accounts: [],
  } as any);
  vi.mocked(api.decodeSignedTransaction).mockReset();
  vi.mocked(api.broadcastSignedTransaction).mockReset();
});

afterEach(cleanup);

describe('ImportSignedPanel change and script disclosure', () => {
  it('does not disguise non-change multisig/script outputs with isMine=true as wallet change', async () => {
    vi.mocked(api.decodeSignedTransaction).mockResolvedValue({
      txid: 'aa'.repeat(32),
      sizeBytes: 250,
      inputsTotalAtoms: 1_000_000_000,
      outputsTotalAtoms: 999_900_000,
      feeAtoms: 100_000,
      feeKnown: true,
      txHex: '01000000',
      outputs: [
        {
          index: 0,
          address: 'DsMineAddr0001',
          amountAtoms: 999_900_000,
          scriptClass: 'MULTISIG',
          isMine: true,
        },
      ],
    });

    render(
      <MemoryRouter>
        <OfflineSigningTab />
      </MemoryRouter>,
    );

    const textarea = screen.getByPlaceholderText('0100000001…');
    fireEvent.change(textarea, { target: { value: '01000000' } });
    fireEvent.click(screen.getByRole('button', { name: /Decode & verify/i }));

    await screen.findByText('aa'.repeat(32));

    expect(screen.queryByText(/Change - comes back to your wallet/)).toBeNull();
    expect(screen.getByText(/MULTISIG/)).toBeTruthy();
    const externalRow = screen.getByText('Leaving wallet (external)').parentElement!;
    expect(externalRow.textContent).toContain('9.99900000 DCR');
  });

  it('renders all addresses on multi-address outputs and labels only verified isChange outputs as change', async () => {
    vi.mocked(api.decodeSignedTransaction).mockResolvedValue({
      txid: 'bb'.repeat(32),
      sizeBytes: 310,
      inputsTotalAtoms: 2_000_000_000,
      outputsTotalAtoms: 1_999_900_000,
      feeAtoms: 100_000,
      feeKnown: true,
      txHex: '01000000',
      outputs: [
        {
          index: 0,
          addresses: ['DsMineAddr0001', 'DsAttacker9999'],
          amountAtoms: 1_000_000_000,
          scriptClass: 'MULTISIG',
          isMine: false,
          isChange: false,
        },
        {
          index: 1,
          address: 'DsInternalChg1',
          addresses: ['DsInternalChg1'],
          amountAtoms: 999_900_000,
          scriptClass: 'PUBKEYHASH',
          isMine: true,
          isChange: true,
        },
      ],
    });

    render(
      <MemoryRouter>
        <OfflineSigningTab />
      </MemoryRouter>,
    );

    const textarea = screen.getByPlaceholderText('0100000001…');
    fireEvent.change(textarea, { target: { value: '01000000' } });
    fireEvent.click(screen.getByRole('button', { name: /Decode & verify/i }));

    await screen.findByText('bb'.repeat(32));

    // AddressGroups inserts spaces every 4 chars, so check stripped textContent.
    const normalizedText = (document.body.textContent || '').replace(/\s+/g, '');
    expect(normalizedText).toContain('DsMineAddr0001');
    expect(normalizedText).toContain('DsAttacker9999');
    expect(normalizedText).toContain('DsInternalChg1');
    expect(screen.getAllByText(/Change - comes back to your wallet/)).toHaveLength(1);
    const externalRow = screen.getByText('Leaving wallet (external)').parentElement!;
    expect(externalRow.textContent).toContain('10.00000000 DCR');
  });
});
