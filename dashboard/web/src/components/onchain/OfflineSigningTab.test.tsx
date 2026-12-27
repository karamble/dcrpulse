// Copyright (c) 2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as api from '../../services/api';
import { OfflineSigningTab } from './OfflineSigningTab';

vi.mock('../../services/api', async (original) => ({
  ...(await original<typeof import('../../services/api')>()),
  getAccounts: vi.fn(),
  buildSignRequest: vi.fn(),
  fetchDeviceBalance: vi.fn(),
  decodeSignedTransaction: vi.fn(),
  broadcastSignedTransaction: vi.fn(),
}));

vi.mock('../airgap/QrScanner', () => ({
  QrScanner: ({ onResult, label = 'Scan with the camera' }: { onResult: (text: string) => void; label?: string }) => (
    <button onClick={() => onResult('UR:DCR-SIGNED-TX/1-2/SC UR:DCR-SIGNED-TX/2-2/AN')}>{label}</button>
  ),
}));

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

    render(
      <MemoryRouter>
        <OfflineSigningTab />
      </MemoryRouter>,
    );

    const textarea = screen.getByPlaceholderText('0100000001…');
    fireEvent.change(textarea, { target: { value: '01000000' } });
    fireEvent.click(screen.getByRole('button', { name: /Decode & verify/i }));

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

    render(
      <MemoryRouter>
        <OfflineSigningTab />
      </MemoryRouter>,
    );

    const textarea = screen.getByPlaceholderText('0100000001…');
    fireEvent.change(textarea, { target: { value: '01000000' } });
    fireEvent.click(screen.getByRole('button', { name: /Decode & verify/i }));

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
  render(
    <MemoryRouter>
      <OfflineSigningTab />
    </MemoryRouter>,
  );
  fireEvent.change(await screen.findByPlaceholderText('DsXXXX… or TsXXXX…'), { target: { value: 'DsRecipient001' } });
  fireEvent.change(screen.getByPlaceholderText('Amount (DCR) - 0.00000000'), { target: { value: '0.9999' } });
  fireEvent.click(screen.getByRole('button', { name: 'Build unsigned transaction' }));
  await screen.findByText(/part 1 of 2/);
};

const importSigned = async () => {
  fireEvent.change(screen.getByPlaceholderText('0100000001…'), { target: { value: 'UR:DCR-SIGNED-TX/1-2/XX UR:DCR-SIGNED-TX/2-2/YY' } });
  fireEvent.click(screen.getByRole('button', { name: /Decode & verify/i }));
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
    expect(screen.getByText(/This is the transaction requested above/)).toBeTruthy();
    expect(screen.queryByText(/Not checked against a sign request/)).toBeNull();

    fireEvent.click(screen.getByRole('button', { name: 'Broadcast' }));
    await waitFor(() =>
      expect(api.broadcastSignedTransaction).toHaveBeenCalledWith({ signedTx: '0100000001', signRequestB64: 'UkVRVUVTVA==' }),
    );
  });

  it('leaves the request out when the check is switched off, and says so', async () => {
    vi.mocked(api.decodeSignedTransaction).mockResolvedValue(preview);
    vi.mocked(api.broadcastSignedTransaction).mockResolvedValue({ txHash: 'dd'.repeat(32) });
    await buildRequest();
    fireEvent.click(screen.getByLabelText('Check it against the request built above'));
    await importSigned();

    expect(api.decodeSignedTransaction).toHaveBeenCalledWith({ signedTx: 'UR:DCR-SIGNED-TX/1-2/XX UR:DCR-SIGNED-TX/2-2/YY' });
    expect(screen.getByText(/Not checked against a sign request/)).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: 'Broadcast' }));
    await waitFor(() => expect(api.broadcastSignedTransaction).toHaveBeenCalledWith({ signedTx: '0100000001' }));
  });

  it('offers no check and sends no request when none was built', async () => {
    vi.mocked(api.decodeSignedTransaction).mockResolvedValue(preview);
    render(
      <MemoryRouter>
        <OfflineSigningTab />
      </MemoryRouter>,
    );
    expect(screen.queryByLabelText('Check it against the request built above')).toBeNull();
    await importSigned();
    expect(api.decodeSignedTransaction).toHaveBeenCalledWith({ signedTx: 'UR:DCR-SIGNED-TX/1-2/XX UR:DCR-SIGNED-TX/2-2/YY' });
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
  });

  it('forgets the request once the form changes', async () => {
    vi.mocked(api.decodeSignedTransaction).mockResolvedValue(preview);
    await buildRequest();
    fireEvent.change(screen.getByPlaceholderText('Amount (DCR) - 0.00000000'), { target: { value: '0.5' } });
    expect(screen.queryByLabelText('Check it against the request built above')).toBeNull();
    await importSigned();
    expect(api.decodeSignedTransaction).toHaveBeenCalledWith({ signedTx: 'UR:DCR-SIGNED-TX/1-2/XX UR:DCR-SIGNED-TX/2-2/YY' });
  });
});

describe('device balance', () => {
  it('exports the account that is selected', async () => {
    vi.mocked(api.fetchDeviceBalance).mockResolvedValue({
      accounts: [
        { name: 'default', number: 0, fp: '6ebc8332', atoms: 100_000_000, dcr: 1, balanceB64: 'QQ==', balanceUR: 'ur:dcr-balance/first' },
        { name: 'savings', number: 1, fp: '0a0b0c0d', atoms: 200_000_000, dcr: 2, balanceB64: 'Qg==', balanceUR: 'ur:dcr-balance/second' },
      ],
      rateUsd: 20,
      asOf: Math.floor(Date.now() / 1000),
      fileName: 'balance.dcr',
    });
    const { container } = render(
      <MemoryRouter>
        <OfflineSigningTab />
      </MemoryRouter>,
    );
    const radios = (await screen.findAllByRole('radio')) as HTMLInputElement[];
    expect(radios.map((r) => r.checked)).toEqual([true, false]);
    expect(screen.getByRole('button', { name: 'Download balance.dcr' })).toBeTruthy();
    const qrBefore = container.querySelector('svg[role="img"], svg[height="256"]')?.innerHTML;

    fireEvent.click(radios[1]);
    expect(radios.map((r) => r.checked)).toEqual([false, true]);
    const qrAfter = container.querySelector('svg[role="img"], svg[height="256"]')?.innerHTML;
    expect(qrBefore).toBeTruthy();
    expect(qrAfter).not.toEqual(qrBefore);
  });
});
