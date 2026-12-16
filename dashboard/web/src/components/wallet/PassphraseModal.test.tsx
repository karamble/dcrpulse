// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { PassphraseModal } from './PassphraseModal';

afterEach(cleanup);

const open = (props: Partial<Parameters<typeof PassphraseModal>[0]> = {}) => {
  const onClose = vi.fn();
  const onSubmit = vi.fn(async () => {});
  render(
    <PassphraseModal isOpen title="Confirm" submitLabel="Go" onSubmit={onSubmit} onClose={onClose} {...props} />,
  );
  return { onClose, onSubmit };
};

it('labels the field, defaulting to the wallet passphrase', () => {
  open();
  expect(screen.getByLabelText('Wallet passphrase')).toBeTruthy();
  cleanup();
  open({ label: 'DCRDEX app password' });
  expect(screen.getByLabelText('DCRDEX app password')).toBeTruthy();
});

it('renders children above the field', () => {
  open({ children: <p>Send 1 DCR to Ds123</p> });
  const summary = screen.getByText('Send 1 DCR to Ds123');
  const field = screen.getByLabelText('Wallet passphrase');
  expect(summary.compareDocumentPosition(field) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
});

it('submits the typed secret', async () => {
  const { onSubmit } = open();
  fireEvent.change(screen.getByLabelText('Wallet passphrase'), { target: { value: 'pw' } });
  await act(async () => {
    fireEvent.click(screen.getByRole('button', { name: 'Go' }));
  });
  expect(onSubmit).toHaveBeenCalledWith('pw');
});

it('shows the error and clears the rejected secret', async () => {
  open({ onSubmit: async () => Promise.reject(new Error('invalid passphrase')) });
  const field = screen.getByLabelText('Wallet passphrase') as HTMLInputElement;
  fireEvent.change(field, { target: { value: 'wrong' } });
  await act(async () => {
    fireEvent.click(screen.getByRole('button', { name: 'Go' }));
  });
  expect(screen.getByText('invalid passphrase')).toBeTruthy();
  expect(field.value).toBe('');
});

it('cannot be closed while submitting', async () => {
  let finish: () => void = () => {};
  const { onClose } = open({ onSubmit: () => new Promise<void>((r) => (finish = r)) });
  fireEvent.change(screen.getByLabelText('Wallet passphrase'), { target: { value: 'pw' } });
  fireEvent.click(screen.getByRole('button', { name: 'Go' }));
  fireEvent.keyDown(window, { key: 'Escape' });
  expect(onClose).not.toHaveBeenCalled();
  await act(async () => finish());
  fireEvent.keyDown(window, { key: 'Escape' });
  expect(onClose).toHaveBeenCalledTimes(1);
});
