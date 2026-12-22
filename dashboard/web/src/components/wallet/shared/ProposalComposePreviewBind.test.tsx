import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { MsigWallet } from '../../../services/msigApi';

const payee = 'DsPayeeAddressForPreviewBindTest';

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
      outputs: [{ address: payee, atoms: 99_996_000, isChange: false }],
      feeAtoms: 4_000,
      totalAtoms: 100_000_000,
    })),
    proposeMsigSpend: vi.fn(async () => ({ status: 'collecting' } as any)),
  };
});

import { ProposalComposePanel } from './ProposalComposePanel';
import { previewMsigSpend, proposeMsigSpend } from '../../../services/msigApi';

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const twoOfTwoWallet = (): MsigWallet => {
  const now = Math.floor(Date.now() / 1000);
  return {
    tempId: 'w-bind',
    label: 'shared-bind',
    m: 2,
    n: 2,
    network: 'mainnet',
    role: 'initiator',
    status: 'active',
    transport: '',
    createdAt: now,
    updatedAt: now,
    peers: [{ uid: 'aa'.repeat(32), nick: 'bob', state: 'ready' }],
  };
};

describe('ProposalComposePanel preview snapshot binding', () => {
  it('keeps the confirmed preview frozen in PassphraseModal and binds proposeMsigSpend to expectedTotalAtoms and expectedFeeAtoms', async () => {
    const onProposed = vi.fn();
    const w = twoOfTwoWallet();
    const { rerender } = render(
      <ProposalComposePanel wallet={w} spendableAtoms={100_000_000} expiry={{ blocks: 288, blockSeconds: 300 }} onProposed={onProposed} />,
    );

    fireEvent.change(screen.getByLabelText('To address'), { target: { value: payee } });
    fireEvent.click(screen.getByLabelText('Send all'));

    await waitFor(() => expect(screen.getByText('Total from the shared funds')).toBeTruthy(), { timeout: 3000 });
    const reviewBtn = screen.getByRole('button', { name: 'Review and sign' }) as HTMLButtonElement;
    await waitFor(() => expect(reviewBtn.disabled).toBe(false));
    fireEvent.click(reviewBtn);

    // Simulate spendableAtoms changing while PassphraseModal is open (e.g. an aborted lock or new deposit).
    vi.mocked(previewMsigSpend).mockImplementationOnce(() => new Promise(() => {}));
    rerender(
      <ProposalComposePanel wallet={w} spendableAtoms={10_100_000_000} expiry={{ blocks: 288, blockSeconds: 300 }} onProposed={onProposed} />,
    );

    const dialog = within(screen.getByRole('dialog', { name: 'Sign this payment' }));
    // The confirmed summary inside PassphraseModal must remain visible and frozen to the 1 DCR snapshot.
    expect(dialog.getByText('Total from the shared funds')).toBeTruthy();
    expect(dialog.getByText('Everything available (0.99996000 DCR)')).toBeTruthy();

    fireEvent.change(screen.getByLabelText('Wallet passphrase'), { target: { value: 'secret' } });
    fireEvent.click(screen.getByRole('button', { name: 'Sign and send' }));

    await waitFor(() => expect(proposeMsigSpend).toHaveBeenCalled());
    expect(proposeMsigSpend).toHaveBeenCalledWith(
      'w-bind',
      [{ address: payee, amountAtoms: 0 }],
      true,
      ['aa'.repeat(32)],
      '',
      21600,
      'secret',
      { expectedTotalAtoms: 100_000_000, expectedFeeAtoms: 4_000 },
    );
  });
});
