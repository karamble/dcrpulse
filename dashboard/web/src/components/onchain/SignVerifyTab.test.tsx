import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { SignVerifyTab } from './SignVerifyTab';
import {
  buildAirgapMessageRequest,
  getAccounts,
  readAirgapMessageSignature,
  signMessage,
  validateAddress,
  verifyMessage,
  type AccountInfo,
} from '../../services/api';
import { useWalletReady } from '../../hooks/useWalletReady';
import { downloadBlob } from '../../utils/files';

vi.mock('../../services/api', () => ({
  buildAirgapMessageRequest: vi.fn(),
  readAirgapMessageSignature: vi.fn(),
  getAccounts: vi.fn(),
  signMessage: vi.fn(),
  validateAddress: vi.fn(),
  verifyMessage: vi.fn(),
}));
vi.mock('../../hooks/useWalletReady', () => ({ useWalletReady: vi.fn() }));
vi.mock('../../utils/files', () => ({ downloadBlob: vi.fn() }));
vi.mock('../airgap/QrScanner', () => ({
  QrScanner: ({ onResult, label = 'Scan with the camera' }: { onResult: (text: string) => void; label?: string }) => (
    <button onClick={() => onResult('UR:DCR-SIGNATURE/SCANNED')}>{label}</button>
  ),
}));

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

  it('offers the hardware wallet instead of the passphrase on a watch-only wallet', () => {
    vi.mocked(useWalletReady).mockReturnValue({ isWatchOnly: true } as never);
    render(<SignVerifyTab />);
    expect(screen.queryByText('Sign a message')).toBeNull();
    expect(screen.getByText('Sign a message with the hardware wallet')).toBeTruthy();
    expect(screen.getByText('Check an address')).toBeTruthy();
    expect(screen.getByText('Verify a signature')).toBeTruthy();
  });

  it('keeps the hardware wallet card away from a wallet that holds its keys', () => {
    render(<SignVerifyTab />);
    expect(screen.queryByText('Sign a message with the hardware wallet')).toBeNull();
  });
});

describe('SignVerifyTab signing with the device', () => {
  const request = { device: 'passport', requestB64: 'UkVR', requestParts: ['ur:dcr-sign-message/aaaa'], fileName: 'message.dcrmsg', accountFp: '6ebc8332' };

  const fill = () => {
    vi.mocked(useWalletReady).mockReturnValue({ isWatchOnly: true } as never);
    const view = render(<SignVerifyTab />);
    type('device-sign-address', ' DsOwn ');
    type('device-sign-message', ' hi \n');
    return view;
  };

  const build = async () => {
    vi.mocked(buildAirgapMessageRequest).mockResolvedValue(request);
    const view = fill();
    fireEvent.click(screen.getByRole('button', { name: 'Build request' }));
    await screen.findByRole('button', { name: 'Download message.dcrmsg' });
    return view;
  };

  const paste = (value: string) => {
    if (!screen.queryByLabelText('Signature code')) {
      fireEvent.click(screen.getByRole('button', { name: 'Paste a code instead' }));
    }
    fireEvent.change(screen.getByLabelText('Signature code'), { target: { value } });
    fireEvent.click(screen.getByRole('button', { name: 'Read code' }));
  };

  const signedFile = () =>
    ({ name: 'message-signed.dcrmsg', arrayBuffer: async () => new Uint8Array([123, 125]).buffer }) as unknown as File;

  const card = () =>
    screen.getByText('Sign a message with the hardware wallet').closest('.bg-gradient-card') as HTMLElement;

  it('builds the request for the exact message and reads a scanned signature', async () => {
    vi.mocked(readAirgapMessageSignature).mockResolvedValue('c2lnbmF0dXJl');
    await build();
    expect(buildAirgapMessageRequest).toHaveBeenCalledWith('DsOwn', ' hi \n');

    paste(' UR:DCR-SIGNATURE/XX ');
    expect(await screen.findByText('c2lnbmF0dXJl')).toBeTruthy();
    expect(readAirgapMessageSignature).toHaveBeenCalledWith({ signatureText: 'UR:DCR-SIGNATURE/XX' }, 'DsOwn', ' hi \n');
  });

  it('splits the card into the way to the device and the way back', async () => {
    await build();
    expect(screen.getByRole('heading', { name: '1. Take the request to the device' })).toBeTruthy();
    expect(screen.getByRole('heading', { name: '2. Bring the signature back' })).toBeTruthy();
    expect(screen.getByRole('heading', { name: 'By file' })).toBeTruthy();
    expect(screen.getByRole('heading', { name: 'By QR code' })).toBeTruthy();
    expect(screen.getByText(/choose "Airlock Files" and open it/)).toBeTruthy();
    expect(screen.getAllByText(/On the device, choose "Scan QR"\./).length).toBeGreaterThan(0);
    expect(screen.queryByText(/your Passport/)).toBeNull();
    expect(screen.queryByText(/scan or enter the code/)).toBeNull();
  });

  it('asks to check address and message on the device once the request is built', async () => {
    fill();
    expect(screen.queryByText('Check on the device before you sign')).toBeNull();
    cleanup();
    await build();
    const hint = screen.getByText('Check on the device before you sign');
    expect(hint.closest('.bg-primary\\/10')).toBeTruthy();
    expect(screen.getByText(/Compare the address and the message on the device/)).toBeTruthy();
  });

  it('gives the gradient style to the build button only', async () => {
    await build();
    const primary = card().querySelectorAll('.bg-gradient-primary');
    expect(primary).toHaveLength(1);
    expect(primary[0].textContent).toBe('Build request');
    expect(screen.getByRole('button', { name: 'Download message.dcrmsg' }).className).toContain('border-border');
  });

  it('shows that the request is being built', async () => {
    vi.mocked(buildAirgapMessageRequest).mockReturnValue(new Promise(() => {}));
    fill();
    fireEvent.click(screen.getByRole('button', { name: 'Build request' }));
    const button = screen.getByRole('button', { name: 'Building...' }) as HTMLButtonElement;
    expect(button.disabled).toBe(true);
    expect(button.getAttribute('aria-busy')).toBe('true');
  });

  it('hides the way back until address and message are filled', () => {
    vi.mocked(useWalletReady).mockReturnValue({ isWatchOnly: true } as never);
    render(<SignVerifyTab />);
    expect(screen.queryByRole('heading', { name: '2. Bring the signature back' })).toBeNull();
    type('device-sign-address', 'DsOwn');
    expect(screen.queryByRole('heading', { name: '2. Bring the signature back' })).toBeNull();
    type('device-sign-message', 'hi');
    expect(screen.getByRole('heading', { name: '2. Bring the signature back' })).toBeTruthy();
  });

  it('reads a signature scanned with the camera', async () => {
    vi.mocked(readAirgapMessageSignature).mockResolvedValue('c2lnbmF0dXJl');
    await build();
    fireEvent.click(screen.getByRole('button', { name: 'Scan the signature with the camera' }));
    expect(await screen.findByText('c2lnbmF0dXJl')).toBeTruthy();
    expect(readAirgapMessageSignature).toHaveBeenCalledWith({ signatureText: 'UR:DCR-SIGNATURE/SCANNED' }, 'DsOwn', ' hi \n');
  });

  it('reads the signed file as base64', async () => {
    vi.mocked(readAirgapMessageSignature).mockResolvedValue('c2lnbmF0dXJl');
    const { container } = await build();
    fireEvent.change(container.querySelector('input[type="file"]') as HTMLInputElement, { target: { files: [signedFile()] } });
    expect(await screen.findByText('c2lnbmF0dXJl')).toBeTruthy();
    expect(readAirgapMessageSignature).toHaveBeenCalledWith({ signatureB64: 'e30=' }, 'DsOwn', ' hi \n');
  });

  it('reads the signed file without a request built on the page', async () => {
    vi.mocked(readAirgapMessageSignature).mockResolvedValue('c2lnbmF0dXJl');
    const { container } = fill();
    expect(screen.getByRole('button', { name: 'Load signature file (.dcrmsg)' })).toBeTruthy();
    fireEvent.change(container.querySelector('input[type="file"]') as HTMLInputElement, { target: { files: [signedFile()] } });
    expect(await screen.findByText('c2lnbmF0dXJl')).toBeTruthy();
    expect(readAirgapMessageSignature).toHaveBeenCalledWith({ signatureB64: 'e30=' }, 'DsOwn', ' hi \n');
    expect(buildAirgapMessageRequest).not.toHaveBeenCalled();
  });

  it('keeps the code field closed until it is asked for', () => {
    fill();
    expect(screen.queryByLabelText('Signature code')).toBeNull();
    expect(screen.queryByRole('button', { name: 'Read code' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Paste a code instead' }));
    expect(screen.getByLabelText('Signature code')).toBeTruthy();
    expect(screen.getByText(/It starts with UR:DCR-SIGNATURE\./)).toBeTruthy();
  });

  it('shows that the signature is being read', async () => {
    vi.mocked(readAirgapMessageSignature).mockReturnValue(new Promise(() => {}));
    fill();
    paste('UR:DCR-SIGNATURE/XX');
    const status = await screen.findByRole('status');
    expect(status.textContent).toContain('Reading the signature...');
    expect((screen.getByRole('button', { name: 'Reading...' }) as HTMLButtonElement).disabled).toBe(true);
    expect((screen.getByRole('button', { name: 'Load signature file (.dcrmsg)' }) as HTMLButtonElement).disabled).toBe(true);
  });

  it('shows the verified signature as a success and empties the code field', async () => {
    vi.mocked(readAirgapMessageSignature).mockResolvedValue('c2lnbmF0dXJl');
    fill();
    paste('UR:DCR-SIGNATURE/XX');
    const title = await screen.findByText(/verified for this address/);
    const box = title.closest('.bg-success\\/10') as HTMLElement;
    expect(box).toBeTruthy();
    expect(box.textContent).toContain('c2lnbmF0dXJl');
    expect(box.querySelector('button[title="Copy"]')).toBeTruthy();
    expect((screen.getByLabelText('Signature code') as HTMLInputElement).value).toBe('');
  });

  it('shows why a signature was refused and shows no signature', async () => {
    vi.mocked(readAirgapMessageSignature).mockRejectedValue({ response: { data: 'the signature was refused: signed by DsX' } });
    await build();
    paste('UR:DCR-SIGNATURE/XX');
    expect(await screen.findByText(/signed by DsX/)).toBeTruthy();
    expect(screen.queryByText(/verified for this address/)).toBeNull();
  });

  it('leaves no earlier signature under the error of a later read', async () => {
    vi.mocked(readAirgapMessageSignature)
      .mockResolvedValueOnce('c2lnbmF0dXJl')
      .mockRejectedValueOnce({ response: { data: 'the signature was refused: signed by DsX' } });
    fill();
    paste('UR:DCR-SIGNATURE/XX');
    await screen.findByText('c2lnbmF0dXJl');
    paste('UR:DCR-SIGNATURE/YY');
    expect(await screen.findByText(/signed by DsX/)).toBeTruthy();
    expect(screen.queryByText('c2lnbmF0dXJl')).toBeNull();
    expect(screen.queryByText(/verified for this address/)).toBeNull();
    expect((screen.getByLabelText('Signature code') as HTMLInputElement).value).toBe('UR:DCR-SIGNATURE/YY');
  });

  it('drops the request and the signature once the message changes', async () => {
    vi.mocked(readAirgapMessageSignature).mockResolvedValue('c2lnbmF0dXJl');
    await build();
    paste('UR:DCR-SIGNATURE/XX');
    await screen.findByText('c2lnbmF0dXJl');
    type('device-sign-message', 'hi!');
    expect(screen.queryByText('c2lnbmF0dXJl')).toBeNull();
    expect(screen.queryByRole('button', { name: 'Download message.dcrmsg' })).toBeNull();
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

describe('SignVerifyTab signing with a Keystone', () => {
  const parts = ['ur:dcr-sign-message/aaaa'];

  it('offers the code alone, as a QR code and as a text file, and no signature file', async () => {
    vi.mocked(useWalletReady).mockReturnValue({ isWatchOnly: true, signingDevice: 'keystone' } as never);
    vi.mocked(buildAirgapMessageRequest).mockResolvedValue({
      device: 'keystone',
      requestB64: '',
      requestParts: parts,
      fileName: '',
      accountFp: '34038f53',
    });
    render(<SignVerifyTab />);
    expect(screen.getByText(/The Keystone 3 Pro signs the message/)).toBeTruthy();
    fireEvent.change(document.getElementById('device-sign-address')!, { target: { value: 'DsOwn' } });
    fireEvent.change(document.getElementById('device-sign-message')!, { target: { value: 'hi' } });
    fireEvent.click(screen.getByRole('button', { name: 'Build request' }));

    fireEvent.click(await screen.findByRole('button', { name: 'Download code (.ur)' }));
    expect(downloadBlob).toHaveBeenCalledWith('UR:DCR-SIGN-MESSAGE/AAAA\n', 'message.ur', 'text/plain');
    expect(screen.queryByRole('button', { name: /Download message/ })).toBeNull();
    expect(screen.queryByText(/Airlock/)).toBeNull();
    expect(screen.queryByRole('button', { name: 'Load signature file (.dcrmsg)' })).toBeNull();
    expect(screen.getByText('The device shows the signature as a QR code.')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Scan the signature with the camera' })).toBeTruthy();
  });
});
