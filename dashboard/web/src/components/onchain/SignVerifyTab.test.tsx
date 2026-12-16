import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { SignVerifyTab } from './SignVerifyTab';
import { getAccounts, signMessage, validateAddress, verifyMessage, type AccountInfo } from '../../services/api';
import { useWalletReady } from '../../hooks/useWalletReady';

vi.mock('../../services/api', () => ({
  getAccounts: vi.fn(),
  signMessage: vi.fn(),
  validateAddress: vi.fn(),
  verifyMessage: vi.fn(),
}));
vi.mock('../../hooks/useWalletReady', () => ({ useWalletReady: vi.fn() }));
vi.mock('../wallet/PassphraseModal', () => ({
  PassphraseModal: ({ isOpen, onSubmit }: { isOpen: boolean; onSubmit: (p: string) => Promise<void> }) =>
    isOpen ? <button onClick={() => void onSubmit('hunter2')}>submit passphrase</button> : null,
}));

beforeEach(() => {
  vi.mocked(useWalletReady).mockReturnValue({ isWatchOnly: false } as never);
  vi.mocked(getAccounts).mockResolvedValue([{ accountNumber: 2, accountName: 'savings' } as AccountInfo]);
});
afterEach(() => { cleanup(); vi.clearAllMocks(); });

const field = (id: string) => document.getElementById(id) as HTMLInputElement;
const type = (id: string, value: string) => fireEvent.change(field(id), { target: { value } });

describe('SignVerifyTab check an address', () => {
  it('names the account, branch and index of an own address', async () => {
    vi.mocked(validateAddress).mockResolvedValue({ isValid: true, isMine: true, accountNumber: 2, isInternal: true, index: 7 });
    render(<SignVerifyTab />);
    type('check-address', ' DsOwn ');
    expect(await screen.findByText('In this wallet')).toBeTruthy();
    expect(screen.getByText('savings')).toBeTruthy();
    expect(screen.getByText('Change')).toBeTruthy();
    expect(screen.getByText('7')).toBeTruthy();
    expect(validateAddress).toHaveBeenCalledWith('DsOwn');
  });

  it('calls a receive address by its branch', async () => {
    vi.mocked(validateAddress).mockResolvedValue({ isValid: true, isMine: true, accountNumber: 2, isInternal: false, index: 0 });
    render(<SignVerifyTab />);
    type('check-address', 'DsOwn');
    expect(await screen.findByText('Receive')).toBeTruthy();
  });

  it("says when a valid address is someone else's", async () => {
    vi.mocked(validateAddress).mockResolvedValue({ isValid: true, isMine: false, accountNumber: 0, isInternal: false, index: 0 });
    render(<SignVerifyTab />);
    type('check-address', 'DsOther');
    expect(await screen.findByText('Valid address, not in this wallet')).toBeTruthy();
  });

  it('says when an address is invalid', async () => {
    vi.mocked(validateAddress).mockResolvedValue({ isValid: false, isMine: false, accountNumber: 0, isInternal: false, index: 0 });
    render(<SignVerifyTab />);
    type('check-address', 'nonsense');
    expect(await screen.findByText('Invalid address')).toBeTruthy();
    expect(screen.queryByText('Valid address, not in this wallet')).toBeNull();
    expect(screen.queryByText('In this wallet')).toBeNull();
  });
});

describe('SignVerifyTab signing', () => {
  it('signs the exact message with the passphrase and shows the signature', async () => {
    vi.mocked(signMessage).mockResolvedValue('c2lnbmF0dXJl');
    render(<SignVerifyTab />);
    type('sign-address', ' DsOwn ');
    type('sign-message', ' hi \n');
    fireEvent.click(screen.getByRole('button', { name: 'Sign' }));
    fireEvent.click(screen.getByRole('button', { name: 'submit passphrase' }));
    expect(await screen.findByText('c2lnbmF0dXJl')).toBeTruthy();
    expect(signMessage).toHaveBeenCalledWith('DsOwn', ' hi \n', 'hunter2');
  });

  it('drops the signature once the message changes', async () => {
    vi.mocked(signMessage).mockResolvedValue('c2lnbmF0dXJl');
    render(<SignVerifyTab />);
    type('sign-address', 'DsOwn');
    type('sign-message', 'hi');
    fireEvent.click(screen.getByRole('button', { name: 'Sign' }));
    fireEvent.click(screen.getByRole('button', { name: 'submit passphrase' }));
    await screen.findByText('c2lnbmF0dXJl');
    type('sign-message', 'hi!');
    expect(screen.queryByText('c2lnbmF0dXJl')).toBeNull();
  });

  it('leaves signing out on a watch-only wallet', () => {
    vi.mocked(useWalletReady).mockReturnValue({ isWatchOnly: true } as never);
    render(<SignVerifyTab />);
    expect(screen.queryByText('Sign a message')).toBeNull();
    expect(screen.getByText('Check an address')).toBeTruthy();
    expect(screen.getByText('Verify a signature')).toBeTruthy();
  });
});

describe('SignVerifyTab verifying', () => {
  const fill = () => {
    type('verify-address', ' DsAny ');
    type('verify-message', ' hello ');
    type('verify-signature', ' c2ln ');
    fireEvent.click(screen.getByRole('button', { name: 'Verify' }));
  };

  it('reports a valid signature and passes the message as written', async () => {
    vi.mocked(verifyMessage).mockResolvedValue(true);
    render(<SignVerifyTab />);
    fill();
    expect(await screen.findByText('Valid signature')).toBeTruthy();
    expect(verifyMessage).toHaveBeenCalledWith('DsAny', ' hello ', 'c2ln');
  });

  it('reports an invalid signature', async () => {
    vi.mocked(verifyMessage).mockResolvedValue(false);
    render(<SignVerifyTab />);
    fill();
    expect(await screen.findByText('Invalid signature')).toBeTruthy();
  });
});
