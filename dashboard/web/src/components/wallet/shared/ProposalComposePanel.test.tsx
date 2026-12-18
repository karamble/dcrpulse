import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { MsigWallet } from '../../../services/msigApi';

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
    proposeMsigSpend: vi.fn(async () => ({})),
  };
});

import { ProposalComposePanel } from './ProposalComposePanel';
import { previewMsigSpend, proposeMsigSpend } from '../../../services/msigApi';
import { formatDuration } from '../../../utils/date';

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const payee = 'DsPayeeAddressForTheComposeTest';
const now = Math.floor(Date.now() / 1000);
const wallet = (transport: '' | 'manual'): MsigWallet => ({
  tempId: 'w1', label: 'shared', m: 2, n: 2, network: 'mainnet', role: 'initiator',
  status: 'active', transport, createdAt: now, updatedAt: now,
  peers: [{ uid: 'aa'.repeat(32), nick: 'bob', state: 'ready' }],
});
const expiry = { blocks: 288, blockSeconds: 300 };
const slow = { timeout: 3000 };

const compose = (transport: '' | 'manual' = '') => {
  const onProposed = vi.fn();
  render(<ProposalComposePanel wallet={wallet(transport)} spendableAtoms={250_000_000} expiry={expiry} onProposed={onProposed} />);
  return onProposed;
};

const fill = async (address = payee, amount = '1') => {
  fireEvent.change(screen.getByLabelText('To address'), { target: { value: address } });
  fireEvent.change(screen.getByLabelText('Amount (DCR)'), { target: { value: amount } });
};

const readyToSign = async () => {
  await fill();
  await waitFor(() => expect(screen.getByText('Total from the shared funds')).toBeTruthy(), slow);
  const button = screen.getByRole('button', { name: 'Review and sign' }) as HTMLButtonElement;
  await waitFor(() => expect(button.disabled).toBe(false));
  fireEvent.click(button);
  return within(screen.getByRole('dialog', { name: 'Sign this payment' }));
};

const signWith = (pass: string) => {
  fireEvent.change(screen.getByLabelText('Wallet passphrase'), { target: { value: pass } });
  fireEvent.click(screen.getByRole('button', { name: 'Sign and send' }));
};

describe('ProposalComposePanel request lifetime', () => {
  it('offers 15 minutes, 1 hour and 6 hours, starting at 6 hours', () => {
    compose();
    const options = screen.getAllByRole('option') as HTMLOptionElement[];
    expect(options.map((o) => [o.textContent, Number(o.value)])).toEqual([
      ['15 minutes', 900],
      ['1 hour', 3600],
      ['6 hours', 21600],
    ]);
    expect((options[0].closest('select') as HTMLSelectElement).value).toBe('21600');
  });

  it('says how long a request lives, from the network block time', () => {
    compose();
    expect(screen.getByText(`A payment request expires about ${formatDuration(288 * 300)} after you create it. If it has not collected 2 signatures by then, create it again.`)).toBeTruthy();
    cleanup();
    compose('manual');
    expect(screen.getByText(`Hand the request over and import the answers within about ${formatDuration(288 * 300)}, or it expires.`)).toBeTruthy();
  });
});

describe('ProposalComposePanel form', () => {
  it('checks the address and says which kinds work', async () => {
    compose();
    expect(screen.getByText('Plain Ds or Dc addresses only.')).toBeTruthy();
    expect((screen.getByLabelText('To address') as HTMLInputElement).placeholder).toBe('Ds... or Dc...');
    fireEvent.change(screen.getByLabelText('To address'), { target: { value: 'Xnotanaddress' } });
    expect(await screen.findByText('Not a Decred address for this network', {}, slow)).toBeTruthy();
    fireEvent.change(screen.getByLabelText('To address'), { target: { value: payee } });
    expect(await screen.findByText('Valid address', {}, slow)).toBeTruthy();
  });

  it('shows what is available and what send all does', () => {
    compose();
    expect(screen.getByText('Available: 2.50000000 DCR')).toBeTruthy();
    fireEvent.click(screen.getByLabelText('Send all'));
    expect(screen.getByText('Sends everything not already committed to a pending payment, minus the fee.')).toBeTruthy();
  });

  it('shows the fee and total before signing', async () => {
    compose();
    expect((screen.getByRole('button', { name: 'Review and sign' }) as HTMLButtonElement).disabled).toBe(true);
    await fill();
    expect(await screen.findByText('Total from the shared funds', {}, slow)).toBeTruthy();
    expect(screen.getByText('0.00004000 DCR')).toBeTruthy();
    expect(screen.getByText('1.00004000 DCR')).toBeTruthy();
    expect(previewMsigSpend).toHaveBeenCalledWith('w1', [{ address: payee, amountAtoms: 100_000_000 }], false);
  });

  it('sums up the payment in the passphrase dialog', async () => {
    compose();
    const dialog = await readyToSign();
    expect(dialog.getByLabelText(payee)).toBeTruthy();
    expect(dialog.getByText('bob')).toBeTruthy();
    expect(dialog.getByText('6 hours to answer')).toBeTruthy();
    expect(dialog.getByText('0.00004000 DCR')).toBeTruthy();
  });
});

describe('ProposalComposePanel preview failures', () => {
  it('says why the payment cannot be built and keeps it from being signed', async () => {
    vi.mocked(previewMsigSpend).mockRejectedValueOnce({ response: { status: 400, data: 'insufficient funds: have 2.5 DCR, need 3 DCR plus fees' } });
    compose();
    await fill(payee, '3');
    expect(await screen.findByText(/insufficient funds: have 2\.5 DCR/, {}, slow)).toBeTruthy();
    expect((screen.getByRole('button', { name: 'Review and sign' }) as HTMLButtonElement).disabled).toBe(true);
  });
});

describe('ProposalComposePanel signing', () => {
  it('keeps the dialog open on a wrong passphrase', async () => {
    vi.mocked(proposeMsigSpend).mockRejectedValueOnce({ response: { status: 401, data: 'Wrong passphrase' } });
    compose();
    await readyToSign();
    signWith('nope');
    expect(await screen.findByText('Wrong passphrase')).toBeTruthy();
    expect(screen.getByRole('dialog', { name: 'Sign this payment' })).toBeTruthy();
  });

  it('closes the dialog and shows any other failure on the panel', async () => {
    vi.mocked(proposeMsigSpend).mockRejectedValueOnce({ response: { status: 400, data: 'insufficient funds' } });
    compose();
    await readyToSign();
    signWith('pass');
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Sign this payment' })).toBeNull());
    expect(screen.getByRole('alert').textContent).toContain('insufficient funds');
  });

  it('says where the new payment went', async () => {
    const onProposed = compose();
    await readyToSign();
    signWith('pass');
    expect(await screen.findByText('Payment created. It went to bob for approval.')).toBeTruthy();
    expect(onProposed).toHaveBeenCalled();
  });
});
