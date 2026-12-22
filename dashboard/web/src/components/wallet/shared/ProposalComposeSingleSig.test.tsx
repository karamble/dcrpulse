import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { MsigWallet } from '../../../services/msigApi';

const payee = 'DsPayeeAddressForSingleSigComposeTest';

vi.mock('../../../services/api', async (importOriginal) => {
  const mod = await importOriginal<typeof import('../../../services/api')>();
  return { ...mod, validateAddress: vi.fn(async (a: string) => ({ isValid: a.startsWith('Ds'), isMine: false })) };
});

vi.mock('../../../services/msigApi', async (importOriginal) => {
  const mod = await importOriginal<typeof import('../../../services/msigApi')>();
  return {
    ...mod,
    previewMsigSpend: vi.fn(async () => ({
      inputs: [],
      outputs: [{ address: payee, atoms: 100_000_000, isChange: false }],
      feeAtoms: 4_000,
      totalAtoms: 100_004_000,
    })),
    proposeMsigSpend: vi.fn(async () => ({ status: 'broadcast' } as any)),
  };
});

import { ProposalComposePanel } from './ProposalComposePanel';
import { proposeMsigSpend } from '../../../services/msigApi';

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const singleSigWallet = (): MsigWallet => {
  const now = Math.floor(Date.now() / 1000);
  return {
    tempId: 'w-1of2',
    label: 'solo-shared',
    m: 1,
    n: 2,
    network: 'mainnet',
    role: 'initiator',
    status: 'active',
    transport: '',
    createdAt: now,
    updatedAt: now,
    peers: [{ uid: 'bb'.repeat(32), nick: 'bob', state: 'ready' }],
  };
};

describe('ProposalComposePanel 1-of-N shared wallet', () => {
  it('hides cosigner queue controls, warns signing broadcasts immediately, and reports broadcast without undefined', async () => {
    const onProposed = vi.fn();
    render(
      <ProposalComposePanel
        wallet={singleSigWallet()}
        spendableAtoms={250_000_000}
        expiry={{ blocks: 288, blockSeconds: 300 }}
        onProposed={onProposed}
      />,
    );

    expect(screen.queryByText('Who to ask, in order')).toBeNull();
    expect(screen.queryByLabelText('Time each cosigner has to answer')).toBeNull();

    fireEvent.change(screen.getByLabelText('To address'), { target: { value: payee } });
    fireEvent.change(screen.getByLabelText('Amount (DCR)'), { target: { value: '1' } });

    await waitFor(() => expect(screen.getByText('Total from the shared funds')).toBeTruthy(), { timeout: 3000 });
    const reviewBtn = screen.getByRole('button', { name: 'Review and sign' }) as HTMLButtonElement;
    await waitFor(() => expect(reviewBtn.disabled).toBe(false));
    fireEvent.click(reviewBtn);

    const dialog = within(screen.getByRole('dialog', { name: 'Sign this payment' }));
    expect(
      dialog.getByText(/signing broadcasts this payment immediately without cosigner approval/i),
    ).toBeTruthy();
    expect(dialog.queryByText('Asked in order')).toBeNull();

    fireEvent.change(screen.getByLabelText('Wallet passphrase'), { target: { value: 'pass' } });
    fireEvent.click(screen.getByRole('button', { name: 'Sign and send' }));

    expect(await screen.findByText('Payment signed and broadcast.')).toBeTruthy();
    expect(screen.queryByText(/undefined/)).toBeNull();
    expect(proposeMsigSpend).toHaveBeenCalledWith(
      'w-1of2',
      [{ address: payee, amountAtoms: 100_000_000 }],
      false,
      [],
      '',
      0,
      'pass',
      { expectedTotalAtoms: 100_004_000, expectedFeeAtoms: 4_000 },
    );
    expect(onProposed).toHaveBeenCalled();
  });
});
