// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { WalletSetup } from './WalletSetup';
import { createNamedWallet, generateSeed, importAccounts, listWallets, parseAccountExport } from '../services/api';

vi.mock('../services/api', () => ({
  generateSeed: vi.fn(),
  createNamedWallet: vi.fn(),
  importAccounts: vi.fn(),
  listWallets: vi.fn(),
  parseAccountExport: vi.fn(),
}));

afterEach(() => { cleanup(); vi.restoreAllMocks(); });

const SEED_HEX = 'feedfacecafebeef00seedhexmarker';
const PRIV_PASS = 'privpassmarker42';
const words = Array.from({ length: 33 }, (_, i) => `word${i}`);

describe('wallet create failure', () => {
  it('shows the error without logging the seed or passphrase', async () => {
    const logged = [vi.spyOn(console, 'error'), vi.spyOn(console, 'log'), vi.spyOn(console, 'warn'), vi.spyOn(console, 'debug')];
    logged.forEach((s) => s.mockImplementation(() => {}));
    vi.mocked(listWallets).mockResolvedValue({ wallets: [] } as never);
    vi.mocked(generateSeed).mockResolvedValue({ seedMnemonic: words.join(' '), seedHex: SEED_HEX } as never);
    vi.mocked(createNamedWallet).mockRejectedValue(Object.assign(new Error('Request failed with status code 500'), {
      config: { data: JSON.stringify({ seedHex: SEED_HEX, privatePassphrase: PRIV_PASS }) },
      response: { data: { message: 'wallet already exists' } },
    }));

    render(<WalletSetup />);
    fireEvent.click(await screen.findByRole('button', { name: /Create new wallet/ }));
    fireEvent.click(screen.getByRole('button', { name: 'Create New Wallet' }));
    fireEvent.click(await screen.findByRole('checkbox'));
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
    fireEvent.change(screen.getByPlaceholderText('Enter private passphrase (min 8 chars)'), { target: { value: PRIV_PASS } });
    fireEvent.change(screen.getByPlaceholderText('Confirm private passphrase'), { target: { value: PRIV_PASS } });
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
    for (const input of screen.getAllByPlaceholderText(/^Enter word #\d+$/)) {
      const n = Number(input.getAttribute('placeholder')!.replace('Enter word #', ''));
      fireEvent.change(input, { target: { value: words[n - 1] } });
    }
    fireEvent.click(screen.getByRole('button', { name: 'Create Wallet' }));

    expect(await screen.findByText('wallet already exists')).toBeTruthy();
    expect(createNamedWallet).toHaveBeenCalledTimes(1);
    const dump = (a: unknown) => (a && typeof a === 'object' ? JSON.stringify({ ...a }) : String(a));
    const out = logged.flatMap((s) => s.mock.calls).flat().map(dump).join('\n');
    expect(out).not.toContain(SEED_HEX);
    expect(out).not.toContain(PRIV_PASS);
  });
});

describe('watch-only create failure', () => {
  it('keeps the optional public passphrase so a retry cannot drop it', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    const PUB_PASS = 'pubpassmarker42';
    vi.mocked(listWallets).mockResolvedValue({ wallets: [] } as never);
    vi.mocked(createNamedWallet).mockRejectedValue(
      Object.assign(new Error('Request failed with status code 500'), { response: { data: { message: 'bad xpub' } } }),
    );

    render(<WalletSetup />);
    fireEvent.click(await screen.findByRole('button', { name: /Watch-only wallet/ }));
    fireEvent.change(screen.getByPlaceholderText('dpub...'), { target: { value: 'dpub' + 'x'.repeat(100) } });
    fireEvent.change(screen.getByPlaceholderText('Enter public passphrase (optional)'), { target: { value: PUB_PASS } });
    fireEvent.change(screen.getByPlaceholderText('Confirm public passphrase'), { target: { value: PUB_PASS } });
    // A typed key names no device, so one has to be chosen first.
    const create = screen.getByRole('button', { name: 'Create Watch-only Wallet' }) as HTMLButtonElement;
    expect(create.disabled).toBe(true);
    vi.mocked(createNamedWallet).mockClear();
    fireEvent.click(screen.getByRole('radio', { name: /Passport Prime/ }));
    expect(create.disabled).toBe(false);
    fireEvent.click(create);

    expect(await screen.findByText('bad xpub')).toBeTruthy();
    expect(vi.mocked(createNamedWallet).mock.calls[0][0].signingDevice).toBe('passport');
    expect((screen.getByPlaceholderText('Enter public passphrase (optional)') as HTMLInputElement).value).toBe(PUB_PASS);
    expect((screen.getByPlaceholderText('Confirm public passphrase') as HTMLInputElement).value).toBe(PUB_PASS);
  });

  it('clears the auto-filled non-zero device dpub when all exported accounts are unchecked', async () => {
    const dpub0 = 'dpub0' + 'a'.repeat(100);
    const dpub1 = 'dpub1' + 'b'.repeat(100);
    vi.mocked(listWallets).mockResolvedValue({ wallets: [] } as never);
    vi.mocked(parseAccountExport).mockResolvedValue({
      device: 'passport',
      entries: [
        { account: 0, name: 'default', dpub: dpub0, fp: '11223344' },
        { account: 1, name: 'savings', dpub: dpub1, fp: '11223344' },
      ],
    } as never);

    const { container } = render(<WalletSetup />);
    fireEvent.click(await screen.findByRole('button', { name: /Watch-only wallet/ }));

    const fileInput = container.querySelector('input[type="file"]') as HTMLInputElement;
    const fakeFile = {
      name: 'passport.dcracct',
      arrayBuffer: async () => new Uint8Array([123, 125]).buffer,
    } as unknown as File;
    fireEvent.change(fileInput, { target: { files: [fakeFile] } });

    const boxes = (await screen.findAllByRole('checkbox')) as HTMLInputElement[];
    expect(boxes).toHaveLength(2);
    const textarea = screen.getByPlaceholderText('dpub...') as HTMLTextAreaElement;
    expect(textarea.value).toBe(dpub0);

    // Uncheck account 0 (leaving account 1), then uncheck account 1.
    fireEvent.click(boxes[0]);
    expect(textarea.value).toBe(dpub1);
    fireEvent.click(boxes[1]);

    expect(textarea.value).toBe('');
    expect((screen.getByRole('button', { name: 'Create Watch-only Wallet' }) as HTMLButtonElement).disabled).toBe(true);
    expect(createNamedWallet).not.toHaveBeenCalled();
  });

  it('says where a device key came from and frees the field again on Clear', async () => {
    const dpub0 = 'dpub0' + 'a'.repeat(100);
    vi.mocked(listWallets).mockResolvedValue({ wallets: [] } as never);
    vi.mocked(parseAccountExport).mockResolvedValue({ device: 'passport', entries: [{ account: 0, name: 'default', dpub: dpub0, fp: '11223344' }] } as never);

    const { container } = render(<WalletSetup />);
    fireEvent.click(await screen.findByRole('button', { name: /Watch-only wallet/ }));
    expect(screen.getByText(/cannot sign on its own/)).toBeTruthy();
    const textarea = screen.getByPlaceholderText('dpub...') as HTMLTextAreaElement;
    expect(screen.queryByText(/Filled from the device/)).toBeNull();

    const fakeFile = { name: 'passport.dcracct', arrayBuffer: async () => new Uint8Array([123, 125]).buffer } as unknown as File;
    fireEvent.change(container.querySelector('input[type="file"]') as HTMLInputElement, { target: { files: [fakeFile] } });

    expect(await screen.findByText('Filled from the device. Use Clear above to type a key yourself.')).toBeTruthy();
    expect(textarea.value).toBe(dpub0);
    expect(textarea.disabled).toBe(true);

    fireEvent.click(screen.getByRole('button', { name: 'Clear' }));
    expect(screen.queryByText(/Filled from the device/)).toBeNull();
    expect(textarea.disabled).toBe(false);
    expect(textarea.value).toBe('');
  });

  it('asks for account 0 of the device when only another account is selected', async () => {
    vi.mocked(listWallets).mockResolvedValue({ wallets: [] } as never);
    vi.mocked(parseAccountExport).mockResolvedValue({ device: 'passport', entries: [{ account: 1, name: 'savings', dpub: 'dpub1' + 'b'.repeat(100), fp: '11223344' }] } as never);

    const { container } = render(<WalletSetup />);
    fireEvent.click(await screen.findByRole('button', { name: /Watch-only wallet/ }));
    const fakeFile = { name: 'passport.dcracct', arrayBuffer: async () => new Uint8Array([123, 125]).buffer } as unknown as File;
    fireEvent.change(container.querySelector('input[type="file"]') as HTMLInputElement, { target: { files: [fakeFile] } });

    expect(await screen.findByText(/Account 0 of the device must be selected to create a new wallet\. If it is not listed, pair account 0 on the device first\./)).toBeTruthy();
    expect((screen.getByRole('button', { name: 'Create Watch-only Wallet' }) as HTMLButtonElement).disabled).toBe(true);
  });
});

describe('watch-only signing device', () => {
  const dpub0 = 'dpub0' + 'a'.repeat(100);
  const load = async (device: string) => {
    vi.mocked(createNamedWallet).mockReset();
    vi.mocked(parseAccountExport).mockReset();
    vi.mocked(listWallets).mockResolvedValue({ wallets: [] } as never);
    vi.mocked(createNamedWallet).mockResolvedValue({ success: true } as never);
    vi.mocked(parseAccountExport).mockResolvedValue({
      device,
      entries: [{ account: 0, name: '', dpub: dpub0, fp: '34038f53', device: 'Keystone 3 Pro' }],
    } as never);
    render(<WalletSetup />);
    fireEvent.click(await screen.findByRole('button', { name: /Watch-only wallet/ }));
    fireEvent.click(screen.getByRole('button', { name: 'Paste a code instead' }));
    fireEvent.change(screen.getByLabelText('Pairing code'), { target: { value: 'UR:DCR-ACCOUNTS/1-2/AAUR:DCR-ACCOUNTS/2-2/BB' } });
    fireEvent.click(screen.getByRole('button', { name: 'Read code' }));
    return screen.findByRole('dialog');
  };

  it('names the detected Keystone, selects it and creates the wallet with it', async () => {
    const dialog = await load('keystone');
    expect(dialog.textContent).toContain('Keystone 3 Pro detected');
    // The parts of a series pasted without line breaks are separated again.
    expect(vi.mocked(parseAccountExport).mock.calls[0][0]).toEqual({ text: 'UR:DCR-ACCOUNTS/1-2/AA UR:DCR-ACCOUNTS/2-2/BB' });
    const inDialog = Array.from(dialog.querySelectorAll('input[type="radio"]')) as HTMLInputElement[];
    expect(inDialog.map((r) => [r.value, r.checked])).toEqual([['passport', false], ['keystone', true]]);
    fireEvent.click(screen.getByRole('button', { name: 'Use this device' }));
    expect(screen.queryByRole('dialog')).toBeNull();

    fireEvent.click(screen.getByRole('button', { name: 'Create Watch-only Wallet' }));
    await screen.findByText(/Wallet Created|created/i);
    const sent = vi.mocked(createNamedWallet).mock.calls[0][0];
    expect(sent.signingDevice).toBe('keystone');
    expect(sent.extendedPubKey).toBe(dpub0);
    expect(sent.accountIndex).toBe(0);
  });

  it('lets the user choose the other device than the detected one', async () => {
    const dialog = await load('passport');
    expect(dialog.textContent).toContain('Passport Prime detected');
    fireEvent.click(dialog.querySelector('input[value="keystone"]') as HTMLInputElement);
    fireEvent.click(screen.getByRole('button', { name: 'Use this device' }));
    fireEvent.click(screen.getByRole('button', { name: 'Create Watch-only Wallet' }));
    await screen.findByText(/Wallet Created|created/i);
    expect(vi.mocked(createNamedWallet).mock.calls[0][0].signingDevice).toBe('keystone');
  });

  it('forgets the device with the export', async () => {
    await load('keystone');
    // Closing the dialog keeps the detected device selected below.
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect((screen.getByRole('radio', { name: /Keystone 3 Pro/ }) as HTMLInputElement).checked).toBe(true);
    expect((screen.getByRole('button', { name: 'Create Watch-only Wallet' }) as HTMLButtonElement).disabled).toBe(false);
    fireEvent.click(screen.getByRole('button', { name: 'Clear' }));
    expect(screen.queryByRole('radio')).toBeNull();
    expect((screen.getByRole('button', { name: 'Create Watch-only Wallet' }) as HTMLButtonElement).disabled).toBe(true);
  });
});

describe('watch-only wallet with several device accounts', () => {
  const dpub = (n: number) => `dpub${n}` + 'k'.repeat(100);
  const entries = [0, 1, 2].map((account) => ({ account, name: '', dpub: dpub(account), fp: `0000000${account}` }));

  // create builds the wallet from a Keystone export with all three accounts
  // ticked and returns what the wizard was given to call when it is done.
  const create = async () => {
    vi.mocked(createNamedWallet).mockReset();
    vi.mocked(importAccounts).mockReset();
    vi.mocked(listWallets).mockResolvedValue({ wallets: [] } as never);
    vi.mocked(createNamedWallet).mockResolvedValue({ success: true } as never);
    vi.mocked(parseAccountExport).mockResolvedValue({ device: 'keystone', entries } as never);
    const onComplete = vi.fn();
    const { container } = render(<WalletSetup onComplete={onComplete} />);
    fireEvent.click(await screen.findByRole('button', { name: /Watch-only wallet/ }));
    const fakeFile = { name: 'pairing.dcracct', arrayBuffer: async () => new Uint8Array([123, 125]).buffer } as unknown as File;
    fireEvent.change(container.querySelector('input[type="file"]') as HTMLInputElement, { target: { files: [fakeFile] } });
    await screen.findByRole('dialog');
    fireEvent.click(screen.getByRole('button', { name: 'Use this device' }));
    for (const box of screen.getAllByRole('checkbox') as HTMLInputElement[]) {
      if (!box.checked) fireEvent.click(box);
    }
    return onComplete;
  };

  it('adds the further accounts in one request and says to wait while it runs', async () => {
    let finish: (results: unknown) => void = () => {};
    const onComplete = await create();
    vi.mocked(importAccounts).mockReturnValue(new Promise((resolve) => { finish = resolve as never; }) as never);
    fireEvent.click(screen.getByRole('button', { name: 'Create Watch-only Wallet' }));

    expect(await screen.findByText('Please wait, creating accounts')).toBeTruthy();
    expect(screen.getByRole('status').textContent).toContain('Adding 2 more accounts of the device to the wallet. Keep this page open.');
    expect(screen.queryByText('Redirecting to your dashboard...')).toBeNull();
    expect(importAccounts).toHaveBeenCalledTimes(1);
    expect(vi.mocked(importAccounts).mock.calls[0][0]).toEqual([
      { xpub: dpub(1), accountName: 'account-1', accountIndex: 1 },
      { xpub: dpub(2), accountName: 'account-2', accountIndex: 2 },
    ]);
    // The wallet itself was created from account 0.
    expect(vi.mocked(createNamedWallet).mock.calls[0][0].extendedPubKey).toBe(dpub(0));
    expect(onComplete).not.toHaveBeenCalled();

    finish([
      { accountName: 'account-1', accountIndex: 1, imported: true },
      { accountName: 'account-2', accountIndex: 2, imported: true },
    ]);
    expect(await screen.findByText('Accounts created')).toBeTruthy();
    expect(screen.queryByText('Please wait, creating accounts')).toBeNull();
    expect(screen.getAllByText('added')).toHaveLength(2);
    expect(screen.queryByRole('button', { name: 'Continue' })).toBeNull();
    expect(onComplete).not.toHaveBeenCalled();
    await waitFor(() => expect(onComplete).toHaveBeenCalledTimes(1), { timeout: 4000 });
  });

  it('shows why an account was not added and waits for a click', async () => {
    const onComplete = await create();
    vi.mocked(importAccounts).mockResolvedValue([
      { accountName: 'account-1', accountIndex: 1, imported: true },
      { accountName: 'account-2', accountIndex: 2, imported: false, error: 'An account with that name already exists' },
    ]);
    fireEvent.click(screen.getByRole('button', { name: 'Create Watch-only Wallet' }));

    expect(await screen.findByText('Some accounts were not added')).toBeTruthy();
    expect(screen.getByText('An account with that name already exists')).toBeTruthy();
    expect(screen.getAllByText('added')).toHaveLength(1);
    await new Promise((r) => setTimeout(r, 2300));
    expect(onComplete).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
    expect(onComplete).toHaveBeenCalledTimes(1);
  });

  it('says so when the accounts could not be added at all', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    const onComplete = await create();
    vi.mocked(importAccounts).mockRejectedValue(
      Object.assign(new Error('failed'), { response: { data: 'Too many requests' } }),
    );
    fireEvent.click(screen.getByRole('button', { name: 'Create Watch-only Wallet' }));

    expect(await screen.findByText('Some accounts were not added')).toBeTruthy();
    expect(screen.getByText('Too many requests')).toBeTruthy();
    expect(onComplete).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
    expect(onComplete).toHaveBeenCalledTimes(1);
  });

  it('asks for no import when only the first account is chosen', async () => {
    const onComplete = await create();
    const boxes = screen.getAllByRole('checkbox') as HTMLInputElement[];
    fireEvent.click(boxes[1]);
    fireEvent.click(boxes[2]);
    fireEvent.click(screen.getByRole('button', { name: 'Create Watch-only Wallet' }));
    expect(await screen.findByText('Redirecting to your dashboard...')).toBeTruthy();
    expect(screen.queryByText('Please wait, creating accounts')).toBeNull();
    expect(importAccounts).not.toHaveBeenCalled();
    await waitFor(() => expect(onComplete).toHaveBeenCalledTimes(1), { timeout: 4000 });
  });
});
