// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

const pending: { args: any; resolve: (r: any) => void }[] = [];
const sign = vi.fn(async (..._a: any[]) => ({ txHash: 'ff'.repeat(32) }));
const nextAddress = vi.fn(async (..._a: any[]) => ({ address: 'DsUNMIXED', accountNumber: 5 }));

vi.mock('../../services/api', () => ({
  getAccounts: async () => [
    { accountName: 'default', accountNumber: 0, spendableBalance: 10, totalBalance: 10, sharedWallet: false },
  ],
  getNextAddress: (...a: any[]) => nextAddress(...a),
  constructTransaction: (args: any) => new Promise((resolve) => pending.push({ args, resolve })),
  signPublishTransaction: (...a: any[]) => sign(...a),
}));

import { SendToUnmixedCard } from './SendToUnmixedCard';

// built pays `payment` atoms; the rest of the outputs is change.
const built = (payment: number) => ({
  unsignedTxHex: `HEX_${payment}`,
  inputsTotalAtoms: 900000000,
  outputsTotalAtoms: 899999000,
  changeAtoms: 899999000 - payment,
  feeAtoms: 1000,
  totalDebitedAtoms: payment + 1000,
  estimatedSignedSize: 300,
});

beforeEach(() => {
  pending.length = 0;
});
afterEach(cleanup);

const sendButton = () => screen.getByRole('button', { name: /Send to unmixed/ }) as HTMLButtonElement;
// The card starts collapsed; open it to reach the form.
const open = () => fireEvent.click(screen.getByRole('button', { name: /Send funds to the unmixed account/ }));

it('starts collapsed and derives no address until opened', async () => {
  render(<SendToUnmixedCard changeAccount={7} />);
  const toggle = screen.getByRole('button', { name: /Send funds to the unmixed account/ });
  expect(toggle.getAttribute('aria-expanded')).toBe('false');
  expect(screen.queryByPlaceholderText('0.00000000')).toBeNull();
  expect(nextAddress).not.toHaveBeenCalled();
  open();
  expect(toggle.getAttribute('aria-expanded')).toBe('true');
  await screen.findByPlaceholderText('0.00000000');
  expect(nextAddress).toHaveBeenCalledWith(7);
});

it('does not offer a build for an amount other than the one typed', async () => {
  render(<SendToUnmixedCard changeAccount={5} />);
  open();
  const amount = await screen.findByPlaceholderText('0.00000000');
  fireEvent.change(amount, { target: { value: '1' } });
  await waitFor(() => expect(pending.length).toBe(1), { timeout: 4000 });
  await act(async () => pending[0].resolve(built(100000000)));
  expect(sendButton().disabled).toBe(false);

  fireEvent.change(amount, { target: { value: '5' } });
  expect(sendButton().disabled).toBe(true);
});

// FEMONEY-3: the older build landing last must not replace the newer one.
it('signs the build for the latest amount and shows that amount', async () => {
  render(<SendToUnmixedCard changeAccount={5} />);
  open();
  const amount = await screen.findByPlaceholderText('0.00000000');
  fireEvent.change(amount, { target: { value: '1' } });
  await waitFor(() => expect(pending.length).toBe(1), { timeout: 4000 });
  fireEvent.change(amount, { target: { value: '5' } });
  await waitFor(() => expect(pending.length).toBe(2), { timeout: 4000 });
  await act(async () => pending[1].resolve(built(500000000)));
  await act(async () => pending[0].resolve(built(100000000)));

  fireEvent.click(sendButton());
  expect(screen.queryByText('5.00000000 DCR')).not.toBeNull();
  fireEvent.change(screen.getByLabelText('Wallet passphrase'), { target: { value: 'pw' } });
  fireEvent.click(screen.getByRole('button', { name: /Confirm & Send/ }));
  await waitFor(() => expect(sign).toHaveBeenCalled());
  expect(sign.mock.calls[0][1]).toBe('HEX_500000000');
});

it('derives a fresh unmixed address after completing a send and clicking Send another', async () => {
  nextAddress.mockClear();
  nextAddress
    .mockResolvedValueOnce({ address: 'DsUNMIXED_FIRST', accountNumber: 9 })
    .mockResolvedValueOnce({ address: 'DsUNMIXED_SECOND', accountNumber: 9 });

  render(<SendToUnmixedCard changeAccount={9} />);
  open();

  const amount = await screen.findByPlaceholderText('0.00000000');
  fireEvent.change(amount, { target: { value: '1' } });
  await waitFor(() => expect(pending.length).toBe(1), { timeout: 4000 });
  expect(pending[0].args.address).toBe('DsUNMIXED_FIRST');
  await act(async () => pending[0].resolve(built(100000000)));

  fireEvent.click(sendButton());
  fireEvent.change(screen.getByLabelText('Wallet passphrase'), { target: { value: 'pw' } });
  fireEvent.click(screen.getByRole('button', { name: /Confirm & Send/ }));

  const anotherBtn = await screen.findByRole('button', { name: 'Send another' });
  fireEvent.click(anotherBtn);

  const amount2 = await screen.findByPlaceholderText('0.00000000');
  fireEvent.change(amount2, { target: { value: '2' } });
  await waitFor(() => expect(pending.length).toBe(2), { timeout: 4000 });
  expect(nextAddress).toHaveBeenCalledTimes(2);
  expect(pending[1].args.address).toBe('DsUNMIXED_SECOND');
});
