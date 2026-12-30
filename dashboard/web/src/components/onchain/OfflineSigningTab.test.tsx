// Copyright (c) 2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as api from '../../services/api';
import { downloadBlob } from '../../utils/files';
import { OfflineSigningTab } from './OfflineSigningTab';

vi.mock('../../services/api', async (original) => ({
  ...(await original<typeof import('../../services/api')>()),
  getAccounts: vi.fn(),
  buildSignRequest: vi.fn(),
  fetchDeviceBalance: vi.fn(),
  decodeSignedTransaction: vi.fn(),
  broadcastSignedTransaction: vi.fn(),
}));

vi.mock('../../utils/files', () => ({ downloadBlob: vi.fn() }));

vi.mock('../airgap/QrScanner', () => ({
  QrScanner: ({
    onResult,
    label = 'Scan with the camera',
    disabled,
  }: {
    onResult: (text: string) => void;
    label?: string;
    disabled?: boolean;
  }) => (
    <button disabled={disabled} onClick={() => onResult('UR:DCR-SIGNED-TX/1-2/SC UR:DCR-SIGNED-TX/2-2/AN')}>
      {label}
    </button>
  ),
}));

const PASTE_PLACEHOLDER = 'UR:DCR-SIGNED-TX/… or hex';
const CHECK_LABEL = 'Check the signed transaction against the transaction built in step 1';
const NO_STEP1 = 'Step 1 holds no transaction. A signed transaction you load is shown, but not checked against one.';

const renderTab = () =>
  render(
    <MemoryRouter>
      <OfflineSigningTab />
    </MemoryRouter>,
  );

const openPaste = () => {
  const link = screen.queryByRole('button', { name: 'Paste the transaction instead' });
  if (link) fireEvent.click(link);
  return screen.getByPlaceholderText(PASTE_PLACEHOLDER) as HTMLTextAreaElement;
};

// card finds the card of a step by its title.
const card = (title: string) => screen.getByRole('heading', { name: title }).closest('.rounded-xl') as HTMLElement;

// jsdom files have no arrayBuffer, so a stand-in carries the bytes.
const signedFile = (name = 'transaction-signed.dcrtx') =>
  ({ name, size: 3, arrayBuffer: async () => new Uint8Array([1, 2, 3]).buffer }) as unknown as File;
const loadFile = (file: File) =>
  fireEvent.change(screen.getByLabelText('Signed transaction file'), { target: { files: [file] } });

beforeEach(() => {
  vi.mocked(api.getAccounts).mockReset().mockResolvedValue([]);
  vi.mocked(api.buildSignRequest).mockReset();
  vi.mocked(api.fetchDeviceBalance).mockReset().mockResolvedValue({
    accounts: [],
    rateUsd: 0,
    asOf: Math.floor(Date.now() / 1000),
    fileName: 'balance.dcr',
  });
  vi.mocked(api.decodeSignedTransaction).mockReset();
  vi.mocked(api.broadcastSignedTransaction).mockReset();
  vi.mocked(downloadBlob).mockReset();
});

afterEach(cleanup);

describe('ImportSignedPanel change and script disclosure', () => {
  it('does not disguise non-change multisig/script outputs with isMine=true as wallet change', async () => {
    vi.mocked(api.decodeSignedTransaction).mockResolvedValue({
      txid: 'aa'.repeat(32),
      sizeBytes: 250,
      inputsTotalAtoms: 1_000_000_000,
      outputsTotalAtoms: 999_900_000,
      feeAtoms: 100_000,
      feeKnown: true,
      txHex: '01000000',
      outputs: [
        {
          index: 0,
          address: 'DsMineAddr0001',
          amountAtoms: 999_900_000,
          scriptClass: 'MULTISIG',
          isMine: true,
        },
      ],
    });

    renderTab();

    fireEvent.change(openPaste(), { target: { value: '01000000' } });
    fireEvent.click(screen.getByRole('button', { name: 'Read transaction' }));

    await screen.findByText('aa'.repeat(32));

    expect(screen.queryByText(/Change - comes back to your wallet/)).toBeNull();
    expect(screen.getByText(/MULTISIG/)).toBeTruthy();
    const externalRow = screen.getByText('Leaving wallet (external)').parentElement!;
    expect(externalRow.textContent).toContain('9.99900000 DCR');
  });

  it('renders all addresses on multi-address outputs and labels only verified isChange outputs as change', async () => {
    vi.mocked(api.decodeSignedTransaction).mockResolvedValue({
      txid: 'bb'.repeat(32),
      sizeBytes: 310,
      inputsTotalAtoms: 2_000_000_000,
      outputsTotalAtoms: 1_999_900_000,
      feeAtoms: 100_000,
      feeKnown: true,
      txHex: '01000000',
      outputs: [
        {
          index: 0,
          addresses: ['DsMineAddr0001', 'DsAttacker9999'],
          amountAtoms: 1_000_000_000,
          scriptClass: 'MULTISIG',
          isMine: false,
          isChange: false,
        },
        {
          index: 1,
          address: 'DsInternalChg1',
          addresses: ['DsInternalChg1'],
          amountAtoms: 999_900_000,
          scriptClass: 'PUBKEYHASH',
          isMine: true,
          isChange: true,
        },
      ],
    });

    renderTab();

    fireEvent.change(openPaste(), { target: { value: '01000000' } });
    fireEvent.click(screen.getByRole('button', { name: 'Read transaction' }));

    await screen.findByText('bb'.repeat(32));

    // AddressGroups inserts spaces every 4 chars, so check stripped textContent.
    const normalizedText = (document.body.textContent || '').replace(/\s+/g, '');
    expect(normalizedText).toContain('DsMineAddr0001');
    expect(normalizedText).toContain('DsAttacker9999');
    expect(normalizedText).toContain('DsInternalChg1');
    expect(screen.getAllByText(/Change - comes back to your wallet/)).toHaveLength(1);
    const externalRow = screen.getByText('Leaving wallet (external)').parentElement!;
    expect(externalRow.textContent).toContain('10.00000000 DCR');
  });
});

const preview = {
  txid: 'cc'.repeat(32),
  sizeBytes: 252,
  inputsTotalAtoms: 100_000_000,
  outputsTotalAtoms: 99_990_000,
  feeAtoms: 10_000,
  feeKnown: true,
  txHex: '0100000001',
  outputs: [{ index: 0, address: 'DsRecipient001', amountAtoms: 99_990_000, scriptClass: 'PUBKEYHASH', isMine: false, isChange: false }],
};

const buildRequest = async () => {
  vi.mocked(api.getAccounts).mockResolvedValue([
    { accountName: 'default', accountNumber: 0, spendableBalance: 1, sharedWallet: false },
  ] as any);
  vi.mocked(api.buildSignRequest).mockResolvedValue({
    device: 'passport',
    signRequestB64: 'UkVRVUVTVA==',
    signRequestParts: ['ur:dcr-sign-request/1-2/aaaa', 'ur:dcr-sign-request/2-2/bbbb'],
    accountFp: '6ebc8332',
    inputsTotalAtoms: 100_000_000,
    outputsTotalAtoms: 99_990_000,
    changeAtoms: 0,
    feeAtoms: 10_000,
    totalDebitedAtoms: 100_000_000,
    estimatedSignedSize: 252,
  });
  renderTab();
  fireEvent.change(await screen.findByPlaceholderText('DsXXXX… or TsXXXX…'), { target: { value: 'DsRecipient001' } });
  fireEvent.change(screen.getByPlaceholderText('Amount (DCR) - 0.00000000'), { target: { value: '0.9999' } });
  fireEvent.click(screen.getByRole('button', { name: 'Build transaction' }));
  await screen.findByText(/part 1 of 2/);
};

const importSigned = async () => {
  fireEvent.change(openPaste(), { target: { value: 'UR:DCR-SIGNED-TX/1-2/XX UR:DCR-SIGNED-TX/2-2/YY' } });
  fireEvent.click(screen.getByRole('button', { name: 'Read transaction' }));
  await screen.findByText('cc'.repeat(32));
};

describe('signed transaction and its sign request', () => {
  it('sends the request built here with the signed transaction, for the preview and the broadcast', async () => {
    vi.mocked(api.decodeSignedTransaction).mockResolvedValue({ ...preview, requestChecked: true });
    vi.mocked(api.broadcastSignedTransaction).mockResolvedValue({ txHash: 'dd'.repeat(32) });
    await buildRequest();
    await importSigned();

    expect(api.decodeSignedTransaction).toHaveBeenCalledWith({
      signedTx: 'UR:DCR-SIGNED-TX/1-2/XX UR:DCR-SIGNED-TX/2-2/YY',
      signRequestB64: 'UkVRVUVTVA==',
    });
    const status = screen.getByText(/Matches the transaction built in step 1/);
    expect(screen.getByText(/Its signatures are valid/)).toBeTruthy();
    expect(screen.queryByText(/Not checked against step 1/)).toBeNull();
    const txid = screen.getByText('cc'.repeat(32));
    expect(status.compareDocumentPosition(txid) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(screen.queryByRole('button', { name: /Decode & verify/ })).toBeNull();

    fireEvent.click(screen.getByRole('button', { name: 'Broadcast' }));
    await waitFor(() =>
      expect(api.broadcastSignedTransaction).toHaveBeenCalledWith({ signedTx: '0100000001', signRequestB64: 'UkVRVUVTVA==' }),
    );
  });

  it('leaves the request out when the check is switched off, and says so', async () => {
    vi.mocked(api.decodeSignedTransaction).mockResolvedValue(preview);
    vi.mocked(api.broadcastSignedTransaction).mockResolvedValue({ txHash: 'dd'.repeat(32) });
    await buildRequest();
    fireEvent.click(screen.getByLabelText(CHECK_LABEL));
    await importSigned();

    expect(api.decodeSignedTransaction).toHaveBeenCalledWith({ signedTx: 'UR:DCR-SIGNED-TX/1-2/XX UR:DCR-SIGNED-TX/2-2/YY' });
    const status = screen.getByText(/Not checked against step 1/);
    expect(screen.getByText(/You switched the check off/)).toBeTruthy();
    const txid = screen.getByText('cc'.repeat(32));
    expect(status.compareDocumentPosition(txid) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: 'Broadcast' }));
    await waitFor(() => expect(api.broadcastSignedTransaction).toHaveBeenCalledWith({ signedTx: '0100000001' }));
  });

  it('offers no check and sends no request when none was built', async () => {
    vi.mocked(api.decodeSignedTransaction).mockResolvedValue(preview);
    renderTab();
    expect(screen.getByText(NO_STEP1)).toBeTruthy();
    expect(screen.queryByRole('checkbox', { name: CHECK_LABEL })).toBeNull();
    expect(screen.queryByPlaceholderText(PASTE_PLACEHOLDER)).toBeNull();
    await importSigned();
    expect(api.decodeSignedTransaction).toHaveBeenCalledWith({ signedTx: 'UR:DCR-SIGNED-TX/1-2/XX UR:DCR-SIGNED-TX/2-2/YY' });
    expect(screen.getByText(/Not checked against step 1/)).toBeTruthy();
    expect(screen.getByText(/Step 1 holds no transaction\. Compare/)).toBeTruthy();
    expect(screen.queryByText(/You switched the check off/)).toBeNull();
  });

  it('decodes scanned codes at once, with the request built here', async () => {
    vi.mocked(api.decodeSignedTransaction).mockResolvedValue({ ...preview, requestChecked: true });
    await buildRequest();
    fireEvent.click(screen.getByRole('button', { name: 'Scan the signed transaction with the camera' }));
    await screen.findByText('cc'.repeat(32));
    expect(api.decodeSignedTransaction).toHaveBeenCalledWith({
      signedTx: 'UR:DCR-SIGNED-TX/1-2/SC UR:DCR-SIGNED-TX/2-2/AN',
      signRequestB64: 'UkVRVUVTVA==',
    });
    expect(screen.getByText('Scanned with the camera')).toBeTruthy();
    expect(screen.queryByPlaceholderText(PASTE_PLACEHOLDER)).toBeNull();
    expect(openPaste().value).toBe('');
    expect(api.broadcastSignedTransaction).not.toHaveBeenCalled();
  });

  it('forgets the request once the form changes', async () => {
    vi.mocked(api.decodeSignedTransaction).mockResolvedValue(preview);
    await buildRequest();
    fireEvent.change(screen.getByPlaceholderText('Amount (DCR) - 0.00000000'), { target: { value: '0.5' } });
    expect(screen.queryByLabelText(CHECK_LABEL)).toBeNull();
    expect(screen.getByText('The details changed. Build again before you take it to the device.')).toBeTruthy();
    expect(screen.queryByText(/part 1 of 2/)).toBeNull();
    await importSigned();
    expect(api.decodeSignedTransaction).toHaveBeenCalledWith({ signedTx: 'UR:DCR-SIGNED-TX/1-2/XX UR:DCR-SIGNED-TX/2-2/YY' });
  });
});

describe('device balance', () => {
  it('exports the account that is selected', async () => {
    vi.mocked(api.fetchDeviceBalance).mockResolvedValue({
      accounts: [
        { name: 'default', number: 0, fp: '6ebc8332', atoms: 100_000_000, dcr: 1, nextIndex: 4, balanceB64: 'QQ==', balanceUR: 'ur:dcr-balance/first' },
        { name: 'savings', number: 1, fp: '0a0b0c0d', atoms: 200_000_000, dcr: 2, nextIndex: 0, balanceB64: 'Qg==', balanceUR: 'ur:dcr-balance/second' },
      ],
      rateUsd: 20,
      asOf: Math.floor(Date.now() / 1000),
      fileName: 'balance.dcr',
    });
    const { container } = renderTab();
    expect(api.fetchDeviceBalance).not.toHaveBeenCalled();
    expect(container.querySelector('svg[role="img"]')).toBeNull();
    expect(screen.queryByRole('heading', { name: /^3\. Update/ })).toBeNull();
    const toggle = screen.getByRole('button', { name: 'Show' });
    expect(toggle.getAttribute('aria-expanded')).toBe('false');
    fireEvent.click(toggle);
    expect(api.fetchDeviceBalance).toHaveBeenCalledTimes(1);
    const radios = (await screen.findAllByRole('radio')) as HTMLInputElement[];
    expect(radios.map((r) => r.checked)).toEqual([true, false]);
    expect(screen.getByText(/^#4\. A Decred app that reads it/)).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Download balance.dcr' })).toBeTruthy();
    const qrBefore = container.querySelector('svg[role="img"], svg[height="256"]')?.innerHTML;

    fireEvent.click(radios[1]);
    expect(radios.map((r) => r.checked)).toEqual([false, true]);
    expect(screen.getByText(/^#0\. A Decred app that reads it/)).toBeTruthy();
    const qrAfter = container.querySelector('svg[role="img"], svg[height="256"]')?.innerHTML;
    expect(qrBefore).toBeTruthy();
    expect(qrAfter).not.toEqual(qrBefore);

    const row = radios[0].closest('label')!;
    expect(row.textContent).toMatch(/default.*fingerprint 6ebc8332/);
    expect(screen.getByText('fingerprint 6ebc8332')).toBeTruthy();
    expect(screen.getByText('$20.0000 / DCR')).toBeTruthy();
    expect(screen.getByText(/choose "Airlock Files" and open it/)).toBeTruthy();

    fireEvent.click(radios[0]);
    fireEvent.click(screen.getByRole('button', { name: 'Download balance.dcr' }));
    expect(vi.mocked(downloadBlob).mock.calls[0][1]).toBe('balance.dcr');
    // The file is the selected account's text as the node built it.
    expect(Array.from(vi.mocked(downloadBlob).mock.calls[0][0] as Uint8Array)).toEqual([0x41]);
    fireEvent.click(radios[1]);
    fireEvent.click(screen.getByRole('button', { name: 'Download balance.dcr' }));
    expect(Array.from(vi.mocked(downloadBlob).mock.calls[1][0] as Uint8Array)).toEqual([0x42]);
    fireEvent.click(radios[0]);

    fireEvent.click(screen.getByRole('button', { name: 'Hide' }));
    expect(screen.queryAllByRole('radio')).toHaveLength(0);
    fireEvent.click(screen.getByRole('button', { name: 'Show' }));
    expect(api.fetchDeviceBalance).toHaveBeenCalledTimes(1);
  });

  it('points to pairing when no account carries a fingerprint', async () => {
    renderTab();
    fireEvent.click(screen.getByRole('button', { name: 'Show' }));
    expect(
      await screen.findByText('No account of this wallet carries a device fingerprint. Pair an account from the device first.'),
    ).toBeTruthy();
    expect(screen.queryByRole('button', { name: /^Download/ })).toBeNull();
  });

  it('says that the export carries no USD value without a rate', async () => {
    vi.mocked(api.fetchDeviceBalance).mockResolvedValue({
      accounts: [{ name: 'default', number: 0, fp: '6ebc8332', atoms: 100_000_000, dcr: 1, nextIndex: 1, balanceB64: 'QQ==', balanceUR: 'ur:dcr-balance/first' }],
      rateUsd: 0,
      asOf: Math.floor(Date.now() / 1000),
      fileName: 'balance.dcr',
    });
    renderTab();
    fireEvent.click(screen.getByRole('button', { name: 'Show' }));
    expect(await screen.findByText('Not available. The export carries no USD value.')).toBeTruthy();
  });

  it('offers Retry when the balances cannot be collected', async () => {
    vi.mocked(api.fetchDeviceBalance).mockRejectedValueOnce(new Error('down'));
    renderTab();
    fireEvent.click(screen.getByRole('button', { name: 'Show' }));
    const alert = await screen.findByRole('alert');
    fireEvent.click(within(alert.parentElement!).getByRole('button', { name: 'Retry' }));
    await screen.findByText(/No account of this wallet/);
    expect(api.fetchDeviceBalance).toHaveBeenCalledTimes(2);
  });
});

describe('the three steps', () => {
  it('shows the steps in order and keeps step 2 empty until a transaction is built', async () => {
    const { container } = renderTab();
    const titles = screen.getAllByRole('heading', { level: 2 }).map((h) => h.textContent);
    expect(titles).toEqual([
      'Sign with a Foundation Passport Prime',
      '1. Build the transaction',
      '2. Sign on the device',
      '3. Import and broadcast',
      'Show the balance on the device',
    ]);
    expect(within(card('2. Sign on the device')).getByText('Build the transaction in step 1 first.')).toBeTruthy();
    expect(container.querySelector('svg[role="img"]')).toBeNull();
    expect(screen.getByText(/Where the device says "Koban", use this dashboard\./)).toBeTruthy();
    expect(screen.getByRole('link', { name: 'Sign & Verify' }).getAttribute('href')).toMatch(/\/sign$/);
  });

  it('hands the built transaction over in step 2, as a file and as a QR code', async () => {
    await buildRequest();
    const step2 = within(card('2. Sign on the device'));
    expect(step2.queryByText('Build the transaction in step 1 first.')).toBeNull();
    expect(step2.getByText('By file')).toBeTruthy();
    expect(step2.getByText('By QR code')).toBeTruthy();
    expect(step2.getByText(/part 1 of 2/)).toBeTruthy();
    expect(step2.getByText('Check on the device before you sign')).toBeTruthy();
    expect(step2.getByText(/choose "Airlock Files" and open it/)).toBeTruthy();

    const step1 = within(card('1. Build the transaction'));
    expect(step1.queryByRole('button', { name: /^Download/ })).toBeNull();
    expect(step1.getByText('6ebc8332')).toBeTruthy();

    fireEvent.click(step2.getByRole('button', { name: 'Download transaction.dcrtx' }));
    expect(downloadBlob).toHaveBeenCalledTimes(1);
    expect(vi.mocked(downloadBlob).mock.calls[0][1]).toBe('transaction.dcrtx');
  });
});

describe('step 1 form', () => {
  it('shows a loading state while the accounts load', async () => {
    let resolve: (v: any) => void = () => {};
    vi.mocked(api.getAccounts).mockReturnValue(new Promise((r) => (resolve = r)));
    renderTab();
    expect(screen.getByText('Loading accounts…')).toBeTruthy();
    expect(screen.queryByText('No accounts available.')).toBeNull();
    resolve([]);
    expect(await screen.findByText('No accounts available.')).toBeTruthy();
    expect(screen.queryByText('Loading accounts…')).toBeNull();
  });

  it('loads the accounts again on Retry', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    vi.mocked(api.getAccounts)
      .mockRejectedValueOnce(new Error('down'))
      .mockResolvedValue([{ accountName: 'default', accountNumber: 0, spendableBalance: 1, sharedWallet: false }] as any);
    renderTab();
    expect((await screen.findByRole('alert')).textContent).toContain('Failed to load accounts');
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
    expect(await screen.findByLabelText('Recipient 1 address')).toBeTruthy();
    expect(api.getAccounts).toHaveBeenCalledTimes(2);
    expect(screen.queryByRole('alert')).toBeNull();
    vi.mocked(console.error).mockRestore();
  });

  it('names the fields and ties an amount error to its field', async () => {
    vi.mocked(api.getAccounts).mockResolvedValue([
      { accountName: 'default', accountNumber: 0, spendableBalance: 1, sharedWallet: false },
    ] as any);
    renderTab();
    expect(await screen.findByLabelText('Recipient 1 address')).toBeTruthy();
    expect(screen.getByLabelText('From account').tagName).toBe('SELECT');
    const amount = screen.getByLabelText('Amount for recipient 1 in DCR');
    expect(amount.getAttribute('aria-invalid')).toBeNull();
    expect(screen.queryByText('The details changed. Build again before you take it to the device.')).toBeNull();

    fireEvent.change(amount, { target: { value: 'abc' } });
    expect(amount.getAttribute('aria-invalid')).toBe('true');
    const described = document.getElementById(amount.getAttribute('aria-describedby')!);
    expect(described?.textContent).toBeTruthy();
    expect(screen.queryByText('The details changed. Build again before you take it to the device.')).toBeNull();

    fireEvent.click(screen.getByRole('button', { name: /Add another recipient/ }));
    expect(screen.getByLabelText('Recipient 2 address')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Remove recipient 2' })).toBeTruthy();
  });

  it('shows a failed build as an alert', async () => {
    vi.mocked(api.getAccounts).mockResolvedValue([
      { accountName: 'default', accountNumber: 0, spendableBalance: 1, sharedWallet: false },
    ] as any);
    vi.mocked(api.buildSignRequest).mockRejectedValue(new Error('no funds'));
    renderTab();
    fireEvent.change(await screen.findByLabelText('Recipient 1 address'), { target: { value: 'DsRecipient001' } });
    fireEvent.change(screen.getByLabelText('Amount for recipient 1 in DCR'), { target: { value: '0.5' } });
    fireEvent.click(screen.getByRole('button', { name: 'Build transaction' }));
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(screen.getByText('Build the transaction in step 1 first.')).toBeTruthy();
  });
});

describe('import inputs', () => {
  it('reads a file at once and broadcasts only on the click', async () => {
    vi.mocked(api.decodeSignedTransaction).mockResolvedValue({ ...preview, requestChecked: true });
    vi.mocked(api.broadcastSignedTransaction).mockResolvedValue({ txHash: 'dd'.repeat(32) });
    await buildRequest();
    expect(screen.getByRole('button', { name: /Drop the signed file here/ }).tagName).toBe('BUTTON');
    expect(screen.getByLabelText('Signed transaction file').getAttribute('accept')).toBe('.dcrtx');

    loadFile(signedFile());
    await screen.findByText('cc'.repeat(32));
    expect(api.decodeSignedTransaction).toHaveBeenCalledTimes(1);
    expect(api.decodeSignedTransaction).toHaveBeenCalledWith({ signedTxB64: 'AQID', signRequestB64: 'UkVRVUVTVA==' });
    expect(screen.getByText('transaction-signed.dcrtx')).toBeTruthy();
    expect(screen.queryByRole('button', { name: /Drop the signed file here/ })).toBeNull();
    expect(api.broadcastSignedTransaction).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole('button', { name: 'Broadcast' }));
    await waitFor(() =>
      expect(api.broadcastSignedTransaction).toHaveBeenCalledWith({ signedTx: '0100000001', signRequestB64: 'UkVRVUVTVA==' }),
    );
  });

  it('reads a file without the transaction of step 1 when none was built', async () => {
    vi.mocked(api.decodeSignedTransaction).mockResolvedValue(preview);
    renderTab();
    loadFile(signedFile());
    await screen.findByText('cc'.repeat(32));
    expect(api.decodeSignedTransaction).toHaveBeenCalledWith({ signedTxB64: 'AQID' });
    expect(screen.getByText(/Step 1 holds no transaction\. Compare/)).toBeTruthy();
  });

  it('reads the loaded file again when the check is switched off', async () => {
    vi.mocked(api.decodeSignedTransaction).mockResolvedValueOnce({ ...preview, requestChecked: true }).mockResolvedValue(preview);
    await buildRequest();
    loadFile(signedFile());
    await screen.findByText(/Matches the transaction built in step 1/);

    fireEvent.click(screen.getByLabelText(CHECK_LABEL));
    await screen.findByText(/You switched the check off/);
    expect(api.decodeSignedTransaction).toHaveBeenCalledTimes(2);
    expect(vi.mocked(api.decodeSignedTransaction).mock.calls[1][0]).toEqual({ signedTxB64: 'AQID' });
    expect(screen.queryByText(/Matches the transaction built in step 1/)).toBeNull();
  });

  it('reads the preview again once step 1 changes, and no longer calls it checked', async () => {
    vi.mocked(api.decodeSignedTransaction).mockResolvedValueOnce({ ...preview, requestChecked: true }).mockResolvedValue(preview);
    vi.mocked(api.broadcastSignedTransaction).mockResolvedValue({ txHash: 'dd'.repeat(32) });
    await buildRequest();
    loadFile(signedFile());
    await screen.findByText(/Matches the transaction built in step 1/);

    fireEvent.change(screen.getByLabelText('Amount for recipient 1 in DCR'), { target: { value: '0.5' } });
    expect(screen.queryByText(/Matches the transaction built in step 1/)).toBeNull();
    expect(screen.queryByRole('button', { name: 'Broadcast' })).toBeNull();
    await screen.findByText(/Step 1 holds no transaction\. Compare/);
    expect(api.decodeSignedTransaction).toHaveBeenCalledTimes(2);
    expect(vi.mocked(api.decodeSignedTransaction).mock.calls[1][0]).toEqual({ signedTxB64: 'AQID' });

    fireEvent.click(screen.getByRole('button', { name: 'Broadcast' }));
    await waitFor(() => expect(api.broadcastSignedTransaction).toHaveBeenCalledWith({ signedTx: '0100000001' }));
  });

  it('checks a preview read without step 1 once a transaction is built', async () => {
    vi.mocked(api.decodeSignedTransaction).mockResolvedValueOnce(preview).mockResolvedValue({ ...preview, requestChecked: true });
    vi.mocked(api.getAccounts).mockResolvedValue([
      { accountName: 'default', accountNumber: 0, spendableBalance: 1, sharedWallet: false },
    ] as any);
    vi.mocked(api.buildSignRequest).mockResolvedValue({
      device: 'passport',
      signRequestB64: 'UkVRVUVTVA==',
      signRequestParts: ['ur:dcr-sign-request/1-1/aaaa'],
      accountFp: '6ebc8332',
      inputsTotalAtoms: 100_000_000,
      outputsTotalAtoms: 99_990_000,
      changeAtoms: 0,
      feeAtoms: 10_000,
      totalDebitedAtoms: 100_000_000,
      estimatedSignedSize: 252,
    });
    renderTab();
    loadFile(signedFile());
    await screen.findByText(/Step 1 holds no transaction\. Compare/);

    fireEvent.change(await screen.findByLabelText('Recipient 1 address'), { target: { value: 'DsRecipient001' } });
    fireEvent.change(screen.getByLabelText('Amount for recipient 1 in DCR'), { target: { value: '0.9999' } });
    fireEvent.click(screen.getByRole('button', { name: 'Build transaction' }));
    await screen.findByText(/Matches the transaction built in step 1/);
    expect(vi.mocked(api.decodeSignedTransaction).mock.calls[1][0]).toEqual({ signedTxB64: 'AQID', signRequestB64: 'UkVRVUVTVA==' });
    expect(screen.queryByText(/Not checked against step 1/)).toBeNull();
  });

  it('clears a loaded file and its preview', async () => {
    vi.mocked(api.decodeSignedTransaction).mockResolvedValue(preview);
    renderTab();
    loadFile(signedFile());
    await screen.findByText('cc'.repeat(32));
    fireEvent.click(screen.getByRole('button', { name: 'Clear' }));
    expect(screen.queryByText('cc'.repeat(32))).toBeNull();
    expect(screen.getByRole('button', { name: /Drop the signed file here/ })).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Broadcast' })).toBeNull();
  });

  it('drops the preview of a scan when text is typed', async () => {
    vi.mocked(api.decodeSignedTransaction).mockResolvedValue(preview);
    renderTab();
    fireEvent.click(screen.getByRole('button', { name: 'Scan the signed transaction with the camera' }));
    await screen.findByText('cc'.repeat(32));
    fireEvent.change(openPaste(), { target: { value: '01' } });
    expect(screen.queryByText('cc'.repeat(32))).toBeNull();
    expect(screen.queryByText('Scanned with the camera')).toBeNull();
    expect(api.decodeSignedTransaction).toHaveBeenCalledTimes(1);
  });

  it('shows that a file is being read and locks the inputs meanwhile', async () => {
    let resolve: (v: any) => void = () => {};
    vi.mocked(api.decodeSignedTransaction).mockReturnValue(new Promise((r) => (resolve = r)));
    await buildRequest();
    openPaste();
    loadFile(signedFile());
    expect((await screen.findByText('Reading the transaction…')).getAttribute('role')).toBe('status');
    await waitFor(() => expect(api.decodeSignedTransaction).toHaveBeenCalled());
    expect((screen.getByLabelText(CHECK_LABEL) as HTMLInputElement).disabled).toBe(true);
    expect((screen.getByRole('button', { name: 'Clear' }) as HTMLButtonElement).disabled).toBe(true);
    expect((screen.getByPlaceholderText(PASTE_PLACEHOLDER) as HTMLTextAreaElement).disabled).toBe(true);
    resolve(preview);
    await screen.findByText('cc'.repeat(32));
    expect(screen.queryByText('Reading the transaction…')).toBeNull();
  });

  it('locks the inputs while the broadcast is pending', async () => {
    vi.mocked(api.decodeSignedTransaction).mockResolvedValue({ ...preview, requestChecked: true });
    let resolve: (v: any) => void = () => {};
    vi.mocked(api.broadcastSignedTransaction).mockReturnValue(new Promise((r) => (resolve = r)));
    await buildRequest();
    await importSigned();
    fireEvent.click(screen.getByRole('button', { name: 'Broadcast' }));

    expect((screen.getByPlaceholderText(PASTE_PLACEHOLDER) as HTMLTextAreaElement).disabled).toBe(true);
    expect((screen.getByLabelText(CHECK_LABEL) as HTMLInputElement).disabled).toBe(true);
    expect((screen.getByRole('button', { name: /Drop the signed file here/ }) as HTMLButtonElement).disabled).toBe(true);
    expect(
      (screen.getByRole('button', { name: 'Scan the signed transaction with the camera' }) as HTMLButtonElement).disabled,
    ).toBe(true);
    resolve({ txHash: 'dd'.repeat(32) });
    await screen.findByText('Transaction broadcast');
  });

  it('shows a failed broadcast as an alert and keeps the preview', async () => {
    vi.mocked(api.decodeSignedTransaction).mockResolvedValue(preview);
    vi.mocked(api.broadcastSignedTransaction).mockRejectedValue(new Error('rejected'));
    renderTab();
    await importSigned();
    fireEvent.click(screen.getByRole('button', { name: 'Broadcast' }));
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(screen.getByText('cc'.repeat(32))).toBeTruthy();
    expect(screen.queryByText('Transaction broadcast')).toBeNull();
  });

  it('says so when the fee is not known', async () => {
    vi.mocked(api.decodeSignedTransaction).mockResolvedValue({ ...preview, feeKnown: false });
    renderTab();
    await importSigned();
    expect(screen.getByText('The fee could not be determined. The transaction does not carry its input amounts.')).toBeTruthy();
  });
});

describe('a failed read', () => {
  const serverError = { response: { data: 'transaction does not match' } };

  it('names the check against step 1 and a file without -signed in its name', async () => {
    vi.mocked(api.decodeSignedTransaction).mockRejectedValue(serverError);
    await buildRequest();
    loadFile(signedFile('transaction.dcrtx'));
    const alert = await screen.findByRole('alert');
    expect(alert.textContent).toContain('transaction does not match');
    expect(alert.textContent).toMatch(/checked against the transaction built in step 1/);
    expect(alert.textContent).toMatch(/may be the file downloaded in step 2/);
    expect(alert.textContent).not.toMatch(/switch the check off/);
    expect(screen.queryByRole('button', { name: 'Broadcast' })).toBeNull();
  });

  it('does not suspect a file the device named', async () => {
    vi.mocked(api.decodeSignedTransaction).mockRejectedValue(serverError);
    await buildRequest();
    loadFile(signedFile('transaction-signed.dcrtx'));
    const alert = await screen.findByRole('alert');
    expect(alert.textContent).toContain('transaction does not match');
    expect(alert.textContent).toMatch(/checked against the transaction built in step 1/);
    expect(alert.textContent).not.toMatch(/may be the file downloaded in step 2/);
  });

  it('shows only the server text when nothing was built and text was pasted', async () => {
    vi.mocked(api.decodeSignedTransaction).mockRejectedValue(new Error('bad input'));
    renderTab();
    fireEvent.change(openPaste(), { target: { value: 'zz' } });
    fireEvent.click(screen.getByRole('button', { name: 'Read transaction' }));
    const alert = await screen.findByRole('alert');
    expect(alert.querySelectorAll('p')).toHaveLength(1);
    expect(alert.textContent).toContain('bad input');
    expect(alert.textContent).not.toMatch(/step 1|may be the file downloaded in step 2/);
  });
});

describe('after a broadcast', () => {
  it('clears steps 1 and 2 and starts over on New transaction', async () => {
    vi.mocked(api.decodeSignedTransaction).mockResolvedValue({ ...preview, requestChecked: true });
    vi.mocked(api.broadcastSignedTransaction).mockResolvedValue({ txHash: 'dd'.repeat(32) });
    await buildRequest();
    expect(api.getAccounts).toHaveBeenCalledTimes(1);
    loadFile(signedFile());
    await screen.findByText('cc'.repeat(32));
    fireEvent.click(screen.getByRole('button', { name: 'Broadcast' }));

    await screen.findByText('Transaction broadcast');
    expect(api.broadcastSignedTransaction).toHaveBeenCalledTimes(1);
    expect(screen.getByText(/Steps 1 and 2 were cleared for the next one\./)).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Download transaction.dcrtx' })).toBeNull();
    expect(screen.queryByText(/part 1 of 2/)).toBeNull();
    expect(screen.getByText('Build the transaction in step 1 first.')).toBeTruthy();
    expect(((await screen.findByLabelText('Recipient 1 address')) as HTMLInputElement).value).toBe('');
    expect(api.getAccounts).toHaveBeenCalledTimes(2);

    fireEvent.click(screen.getByRole('button', { name: 'New transaction' }));
    expect(screen.getByText(NO_STEP1)).toBeTruthy();
    expect(screen.getByRole('button', { name: /Drop the signed file here/ })).toBeTruthy();
    expect(screen.queryByText('Transaction broadcast')).toBeNull();
  });

  it('switches the check on again for the next transaction', async () => {
    vi.mocked(api.decodeSignedTransaction).mockResolvedValue(preview);
    vi.mocked(api.broadcastSignedTransaction).mockResolvedValue({ txHash: 'dd'.repeat(32) });
    await buildRequest();
    fireEvent.click(screen.getByLabelText(CHECK_LABEL));
    loadFile(signedFile());
    await screen.findByText(/You switched the check off/);
    fireEvent.click(screen.getByRole('button', { name: 'Broadcast' }));
    await screen.findByText('Transaction broadcast');
    fireEvent.click(screen.getByRole('button', { name: 'New transaction' }));

    fireEvent.change(await screen.findByLabelText('Recipient 1 address'), { target: { value: 'DsRecipient001' } });
    fireEvent.change(screen.getByLabelText('Amount for recipient 1 in DCR'), { target: { value: '0.9999' } });
    fireEvent.click(screen.getByRole('button', { name: 'Build transaction' }));
    expect(((await screen.findByLabelText(CHECK_LABEL)) as HTMLInputElement).checked).toBe(true);
  });
});
