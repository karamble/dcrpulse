// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { AccountExportPicker } from './AccountExportPicker';
import { parseAccountExport } from '../services/api';

vi.mock('../services/api', () => ({ parseAccountExport: vi.fn() }));

vi.mock('./airgap/QrScanner', () => ({
  QrScanner: ({ onResult, label = 'Scan with the camera' }: { onResult: (text: string) => void; label?: string }) => (
    <button onClick={() => onResult('UR:DCR-ACCOUNT/SCANNED')}>{label}</button>
  ),
}));

const entry = { account: 2, name: 'Savings', dpub: 'dpub' + 'a'.repeat(100), fp: '6ebc8332' };

describe('AccountExportPicker', () => {
  beforeEach(() => {
    vi.mocked(parseAccountExport).mockReset();
  });
  afterEach(cleanup);

  it('sends a pasted pairing code as text and selects the account it holds', async () => {
    vi.mocked(parseAccountExport).mockResolvedValue([entry]);
    const onSelectionChange = vi.fn();
    render(<AccountExportPicker onSelectionChange={onSelectionChange} newWallet />);

    const read = screen.getByRole('button', { name: 'Read code' }) as HTMLButtonElement;
    expect(read.disabled).toBe(true);
    fireEvent.change(screen.getByLabelText('Pairing code'), { target: { value: '  UR:DCR-ACCOUNT/ABCD  ' } });
    fireEvent.click(read);

    await waitFor(() => expect(parseAccountExport).toHaveBeenCalledWith({ text: 'UR:DCR-ACCOUNT/ABCD' }, true));
    expect(await screen.findByText(/fp 6ebc8332/)).toBeTruthy();
    expect(onSelectionChange).toHaveBeenLastCalledWith([{ ...entry, editedName: 'Savings' }]);
    expect(screen.queryByText('Passphrase wallet')).toBeNull();
  });

  it('sends a file as base64 and marks the account of a passphrase wallet', async () => {
    vi.mocked(parseAccountExport).mockResolvedValue([{ ...entry, passphraseActive: true }]);
    const { container } = render(<AccountExportPicker onSelectionChange={() => {}} />);

    const file = { name: 'passport.dcracct', arrayBuffer: async () => new Uint8Array([123, 125]).buffer } as unknown as File;
    fireEvent.change(container.querySelector('input[type="file"]') as HTMLInputElement, { target: { files: [file] } });

    await waitFor(() => expect(parseAccountExport).toHaveBeenCalledWith({ fileB64: 'e30=' }, false));
    expect(await screen.findByText('Passphrase wallet')).toBeTruthy();
  });

  it('sends a scanned pairing code as text', async () => {
    vi.mocked(parseAccountExport).mockResolvedValue([entry]);
    render(<AccountExportPicker onSelectionChange={() => {}} />);
    fireEvent.click(screen.getByRole('button', { name: 'Scan with the camera' }));
    await waitFor(() => expect(parseAccountExport).toHaveBeenCalledWith({ text: 'UR:DCR-ACCOUNT/SCANNED' }, false));
    expect(await screen.findByText(/fp 6ebc8332/)).toBeTruthy();
  });

  it('shows why an export was refused and selects nothing', async () => {
    vi.mocked(parseAccountExport).mockRejectedValue({ response: { data: 'account 0: fingerprint does not match its key' } });
    const onSelectionChange = vi.fn();
    render(<AccountExportPicker onSelectionChange={onSelectionChange} />);

    fireEvent.change(screen.getByLabelText('Pairing code'), { target: { value: 'UR:DCR-ACCOUNT/XX' } });
    fireEvent.click(screen.getByRole('button', { name: 'Read code' }));

    expect(await screen.findByText(/fingerprint does not match/)).toBeTruthy();
    expect(onSelectionChange).toHaveBeenLastCalledWith([]);
  });
});
