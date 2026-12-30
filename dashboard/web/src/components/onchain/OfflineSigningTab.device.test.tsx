// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as api from '../../services/api';
import { refreshWalletReady, useWalletReady } from '../../hooks/useWalletReady';
import { downloadBlob } from '../../utils/files';
import { OfflineSigningTab } from './OfflineSigningTab';

vi.mock('../../services/api', async (original) => ({
  ...(await original<typeof import('../../services/api')>()),
  getAccounts: vi.fn(),
  buildSignRequest: vi.fn(),
  fetchDeviceBalance: vi.fn(),
  decodeSignedTransaction: vi.fn(),
  broadcastSignedTransaction: vi.fn(),
  setSigningDevice: vi.fn(),
}));
vi.mock('../../hooks/useWalletReady', () => ({ useWalletReady: vi.fn(), refreshWalletReady: vi.fn() }));
vi.mock('../../utils/files', () => ({ downloadBlob: vi.fn() }));
vi.mock('../airgap/QrScanner', () => ({
  QrScanner: ({ label = 'Scan with the camera' }: { label?: string }) => <button>{label}</button>,
}));

const PARTS = ['ur:dcr-sign-request/1-2/aaaa', 'ur:dcr-sign-request/2-2/bbbb'];

const wallet = (signingDevice: string) =>
  vi.mocked(useWalletReady).mockReturnValue({ isWatchOnly: true, signingDevice } as never);

const renderTab = () =>
  render(
    <MemoryRouter>
      <OfflineSigningTab />
    </MemoryRouter>,
  );

const build = async (device: string) => {
  vi.mocked(api.getAccounts).mockResolvedValue([
    { accountName: 'default', accountNumber: 0, spendableBalance: 1, sharedWallet: false },
  ] as never);
  vi.mocked(api.buildSignRequest).mockResolvedValue({
    device,
    signRequestB64: 'UkVRVUVTVA==',
    signRequestParts: PARTS,
    accountFp: '34038f53',
    inputsTotalAtoms: 100_000_000,
    outputsTotalAtoms: 99_990_000,
    changeAtoms: 0,
    feeAtoms: 10_000,
    totalDebitedAtoms: 100_000_000,
    estimatedSignedSize: 215,
  } as never);
  const view = renderTab();
  fireEvent.change(await screen.findByPlaceholderText('DsXXXX… or TsXXXX…'), { target: { value: 'DsRecipient001' } });
  fireEvent.change(screen.getByPlaceholderText('Amount (DCR) - 0.00000000'), { target: { value: '0.9999' } });
  fireEvent.click(screen.getByRole('button', { name: 'Build transaction' }));
  await waitFor(() => expect(api.buildSignRequest).toHaveBeenCalled());
  await screen.findByText('Check the signed transaction against the transaction built in step 1').catch(() => null);
  return view;
};

beforeEach(() => {
  vi.mocked(api.fetchDeviceBalance).mockResolvedValue({ accounts: [], fileName: 'balance.dcr' } as never);
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe('OfflineSigningTab with a Keystone', () => {
  it('names the device and offers no file, no file import and no balance', async () => {
    wallet('keystone');
    await build('keystone');
    expect(screen.getByRole('heading', { name: 'Sign with a Keystone 3 Pro' })).toBeTruthy();
    expect((screen.getByAltText('Keystone') as HTMLImageElement).getAttribute('src')).toBe('/images/keystone.webp');
    await screen.findByRole('button', { name: 'Download code (.ur)' });
    expect(screen.queryByRole('button', { name: 'Download transaction.dcrtx' })).toBeNull();
    expect(screen.queryByText(/Airlock/)).toBeNull();
    expect(screen.queryByText(/Drop the signed file here/)).toBeNull();
    expect(screen.queryByText('Show the balance on the device')).toBeNull();
    expect(api.fetchDeviceBalance).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: 'Scan the signed transaction with the camera' })).toBeTruthy();
  });

  it('saves the code as text, one part per line', async () => {
    wallet('keystone');
    await build('keystone');
    fireEvent.click(await screen.findByRole('button', { name: 'Download code (.ur)' }));
    expect(downloadBlob).toHaveBeenCalledWith(
      'UR:DCR-SIGN-REQUEST/1-2/AAAA\nUR:DCR-SIGN-REQUEST/2-2/BBBB\n',
      'transaction.ur',
      'text/plain',
    );
  });

  it('does not take a transaction built for another device to this one', async () => {
    wallet('keystone');
    await build('passport');
    expect(screen.queryByRole('button', { name: 'Download code (.ur)' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Download transaction.dcrtx' })).toBeNull();
    expect(screen.getByText('Build the transaction in step 1 first.')).toBeTruthy();
  });
});

describe('OfflineSigningTab with a Passport Prime', () => {
  it('keeps the file, the file import and the balance', async () => {
    wallet('');
    await build('passport');
    expect(screen.getByRole('heading', { name: 'Sign with a Foundation Passport Prime' })).toBeTruthy();
    expect((screen.getByAltText('Foundation') as HTMLImageElement).getAttribute('src')).toBe('/images/foundation.svg');
    await screen.findByRole('button', { name: 'Download transaction.dcrtx' });
    expect(screen.queryByRole('button', { name: 'Download code (.ur)' })).toBeNull();
    expect(screen.getByText(/Drop the signed file here/)).toBeTruthy();
    expect(screen.getByText('Show the balance on the device')).toBeTruthy();
  });
});

describe('OfflineSigningTab signing device', () => {
  it('changes the device of the wallet and asks for the new state', async () => {
    wallet('passport');
    vi.mocked(api.getAccounts).mockResolvedValue([] as never);
    vi.mocked(api.setSigningDevice).mockResolvedValue(undefined);
    renderTab();
    expect(screen.getByText('Signing device of this wallet:').parentElement!.textContent).toContain('Passport Prime');
    fireEvent.click(screen.getByRole('button', { name: 'Change' }));
    const dialog = screen.getByRole('dialog');
    expect((dialog.querySelector('input[value="passport"]') as HTMLInputElement).checked).toBe(true);
    fireEvent.click(dialog.querySelector('input[value="keystone"]') as HTMLInputElement);
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(api.setSigningDevice).toHaveBeenCalledWith('keystone'));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(refreshWalletReady).toHaveBeenCalled();
  });

  it('saves nothing when the device stays the same', async () => {
    wallet('keystone');
    vi.mocked(api.getAccounts).mockResolvedValue([] as never);
    renderTab();
    fireEvent.click(screen.getByRole('button', { name: 'Change' }));
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(api.setSigningDevice).not.toHaveBeenCalled();
  });

  it('shows why a change was refused and keeps the dialog', async () => {
    wallet('passport');
    vi.mocked(api.getAccounts).mockResolvedValue([] as never);
    vi.mocked(api.setSigningDevice).mockRejectedValue(
      Object.assign(new Error('failed'), { response: { data: 'the active wallet is not a watch-only wallet' } }),
    );
    renderTab();
    fireEvent.click(screen.getByRole('button', { name: 'Change' }));
    fireEvent.click(screen.getByRole('dialog').querySelector('input[value="keystone"]') as HTMLInputElement);
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    expect(await screen.findByText('the active wallet is not a watch-only wallet')).toBeTruthy();
    expect(screen.getByRole('dialog')).toBeTruthy();
    expect(refreshWalletReady).not.toHaveBeenCalled();
  });
});
