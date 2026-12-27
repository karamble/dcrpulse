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

    expect(screen.queryByLabelText('Pairing code')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Paste a code instead' }));
    const read = screen.getByRole('button', { name: 'Read code' }) as HTMLButtonElement;
    expect(read.disabled).toBe(true);
    fireEvent.change(screen.getByLabelText('Pairing code'), { target: { value: '  UR:DCR-ACCOUNT/ABCD  ' } });
    fireEvent.click(read);

    await waitFor(() => expect(parseAccountExport).toHaveBeenCalledWith({ text: 'UR:DCR-ACCOUNT/ABCD' }, true));
    const fp = await screen.findByText('6ebc8332');
    expect(fp.className).toContain('text-foreground');
    expect(fp.className).not.toContain('text-muted-foreground');
    expect(screen.getByText('Fingerprint')).toBeTruthy();
    expect(onSelectionChange).toHaveBeenLastCalledWith([{ ...entry, editedName: 'Savings' }]);
    expect(screen.queryByText('Passphrase wallet')).toBeNull();
    expect((screen.getByLabelText('Pairing code') as HTMLInputElement).value).toBe('');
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
    fireEvent.click(screen.getByRole('button', { name: 'Scan the pairing code with the camera' }));
    expect(screen.getByRole('status').textContent).toBe('Reading the code…');
    await waitFor(() => expect(parseAccountExport).toHaveBeenCalledWith({ text: 'UR:DCR-ACCOUNT/SCANNED' }, false));
    expect(await screen.findByText('6ebc8332')).toBeTruthy();
    expect(screen.queryByRole('status')).toBeNull();
  });

  it('shows why an export was refused and selects nothing', async () => {
    vi.mocked(parseAccountExport).mockRejectedValue({ response: { data: 'account 0: fingerprint does not match its key' } });
    const onSelectionChange = vi.fn();
    render(<AccountExportPicker onSelectionChange={onSelectionChange} />);

    fireEvent.click(screen.getByRole('button', { name: 'Paste a code instead' }));
    fireEvent.change(screen.getByLabelText('Pairing code'), { target: { value: 'UR:DCR-ACCOUNT/XX' } });
    fireEvent.click(screen.getByRole('button', { name: 'Read code' }));

    expect(await screen.findByText(/fingerprint does not match/)).toBeTruthy();
    expect(onSelectionChange).toHaveBeenLastCalledWith([]);
  });

  // before reports whether a comes ahead of b in the document.
  const before = (a: Element, b: Element) => !!(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING);

  it('gives the instruction first, then the file, then the camera', () => {
    render(<AccountExportPicker onSelectionChange={() => {}} />);
    const instruction = screen.getByText(/choose "Pair Koban"/);
    expect(instruction.textContent).toContain('Where the device says "Koban", use this dashboard.');
    const file = screen.getByRole('button', { name: 'Load account file (.dcracct)' });
    const scan = screen.getByRole('button', { name: 'Scan the pairing code with the camera' });
    expect(before(instruction, file)).toBe(true);
    expect(before(file, scan)).toBe(true);
    expect(screen.queryByRole('button', { name: 'Import from file (.dcracct)' })).toBeNull();
  });

  it('asks for the fingerprint comparison above the accounts and names the device below them', async () => {
    vi.mocked(parseAccountExport).mockResolvedValue([entry]);
    render(<AccountExportPicker onSelectionChange={() => {}} />);
    fireEvent.click(screen.getByRole('button', { name: 'Scan the pairing code with the camera' }));

    const box = (await screen.findByLabelText('Import Savings')) as HTMLInputElement;
    expect(box.checked).toBe(true);
    expect(screen.getByLabelText('Name for account 2')).toBeTruthy();
    expect(screen.getByText('1 account read from the device')).toBeTruthy();
    const compare = screen.getByText(/Compare each fingerprint with the device before you import/);
    const recovery = screen.getByText(/Passport Prime/);
    expect(before(compare, box)).toBe(true);
    expect(before(box, recovery)).toBe(true);
    expect(recovery.contains(compare)).toBe(false);
    expect(screen.queryByText(/\bfp\b/)).toBeNull();
  });

  it('clears what was read and the selection', async () => {
    vi.mocked(parseAccountExport).mockResolvedValue([entry, { ...entry, account: 3, name: 'Spending' }]);
    const onSelectionChange = vi.fn();
    render(<AccountExportPicker onSelectionChange={onSelectionChange} />);
    fireEvent.click(screen.getByRole('button', { name: 'Scan the pairing code with the camera' }));
    expect(await screen.findByText('2 accounts read from the device')).toBeTruthy();
    expect(onSelectionChange.mock.lastCall![0]).toHaveLength(2);

    fireEvent.click(screen.getByRole('button', { name: 'Clear' }));
    expect(screen.queryByRole('checkbox')).toBeNull();
    expect(screen.queryByText(/read from the device/)).toBeNull();
    expect(onSelectionChange).toHaveBeenLastCalledWith([]);
  });

  it('says so when every account is already in the wallet', async () => {
    vi.mocked(parseAccountExport).mockResolvedValue([{ ...entry, alreadyImported: true }]);
    const onSelectionChange = vi.fn();
    render(<AccountExportPicker onSelectionChange={onSelectionChange} />);
    fireEvent.click(screen.getByRole('button', { name: 'Scan the pairing code with the camera' }));

    expect(await screen.findByText(/already in this wallet\. Nothing to import\./)).toBeTruthy();
    expect(screen.queryByRole('checkbox')).toBeNull();
    expect(onSelectionChange).toHaveBeenLastCalledWith([]);
  });

  it('points at the rows when a conflict leaves nothing to import', async () => {
    vi.mocked(parseAccountExport).mockResolvedValue([{ ...entry, conflict: 'index 2 holds another key' }]);
    const onSelectionChange = vi.fn();
    render(<AccountExportPicker onSelectionChange={onSelectionChange} />);
    fireEvent.click(screen.getByRole('button', { name: 'Scan the pairing code with the camera' }));

    expect(await screen.findByText('No account in this export can be imported. See the reason on each row.')).toBeTruthy();
    expect(screen.getByText('index 2 holds another key')).toBeTruthy();
    expect(onSelectionChange).toHaveBeenLastCalledWith([]);
  });
});
