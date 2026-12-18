import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter } from 'react-router-dom';
import type { MsigHistory, MsigHistoryEntry } from '../../../services/msigApi';

vi.mock('../../bisonrelay/BisonrelayLiveProvider', () => ({
  useBisonrelayLive: () => ({ addListener: () => () => {} }),
}));

let mode: { mode?: string; loading: boolean } = { mode: 'full', loading: false };
vi.mock('../../../hooks/useChainMode', () => ({ useChainMode: () => mode }));

vi.mock('../../../services/msigApi', async (importOriginal) => {
  const mod = await importOriginal<typeof import('../../../services/msigApi')>();
  return { ...mod, getMsigHistory: vi.fn() };
});

import { SharedWalletHistory } from './SharedWalletHistory';
import { getMsigHistory } from '../../../services/msigApi';

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  mode = { mode: 'full', loading: false };
});

const now = Math.floor(Date.now() / 1000);
const recipient = 'DsRecipientOfThePayment';
const back = 'DcShareddChangeAddress';
const shared = 'DcSharedReceiveAddress';

const sent = (over: Partial<MsigHistoryEntry> = {}): MsigHistoryEntry => ({
  txid: 'ab'.repeat(32), kind: 'sent', height: 100, confirmations: 3, timestamp: now - 3600,
  amountAtoms: 100_000_000, feeAtoms: 10_000,
  outputs: [
    { address: recipient, atoms: 100_000_000, isChange: false },
    { address: back, atoms: 399_990_000, isChange: true },
  ],
  proposer: { uid: 'aa'.repeat(32), nick: 'alice' },
  signers: [{ uid: 'aa'.repeat(32), nick: 'alice' }, { uid: 'bb'.repeat(32), nick: 'bob' }],
  part: 'not_asked', note: 'rent',
  ...over,
});

const received = (): MsigHistoryEntry => ({
  txid: 'cd'.repeat(32), kind: 'received', height: 90, confirmations: 13, timestamp: now - 7200,
  amountAtoms: 500_000_000, outputs: [{ address: shared, atoms: 500_000_000, isChange: false }],
});

const show = (entries: MsigHistoryEntry[]) => {
  vi.mocked(getMsigHistory).mockResolvedValue({ entries, tipHeight: 102 } as MsigHistory);
  render(
    <MemoryRouter>
      <SharedWalletHistory walletId="wallet-1" />
    </MemoryRouter>,
  );
};

describe('SharedWalletHistory', () => {
  it('lists a payment this member was not asked to approve, with everything that happened', async () => {
    show([sent(), received()]);
    expect(await screen.findByText('Sent 1.00000000 DCR')).toBeTruthy();
    expect(screen.getByLabelText(recipient)).toBeTruthy();
    expect(screen.getByLabelText(back)).toBeTruthy();
    expect(screen.getByText('Back to this wallet')).toBeTruthy();
    expect(screen.getByText('0.00010000 DCR')).toBeTruthy();
    expect(
      screen.getByText(/Proposed by alice\. Signed by alice and bob\. You were not asked to approve this payment\./),
    ).toBeTruthy();
    expect(screen.getByText('rent')).toBeTruthy();
    expect(screen.getByText('3 confirmations')).toBeTruthy();
  });

  it('lists a deposit with the address it went to', async () => {
    show([received()]);
    expect(await screen.findByText('Received 5.00000000 DCR')).toBeTruthy();
    expect(screen.getByLabelText(shared)).toBeTruthy();
    expect(screen.getByText('13 confirmations')).toBeTruthy();
  });

  it('names this member in what it did', async () => {
    show([sent({ proposer: { you: true }, signers: [{ you: true }, { nick: 'bob', uid: 'bb'.repeat(32) }], part: 'proposed' })]);
    expect(await screen.findByText(/Proposed by you\. Signed by you and bob\. You proposed this payment\./)).toBeTruthy();
  });

  it('marks an unmined payment as unconfirmed', async () => {
    show([sent({ height: -1, confirmations: 0 })]);
    expect(await screen.findByText('Unconfirmed')).toBeTruthy();
  });

  it('links to the explorer on a full node', async () => {
    const e = sent();
    show([e]);
    expect((await screen.findByRole('link', { name: e.txid })).getAttribute('href')).toBe(`/explorer/tx/${e.txid}`);
  });

  it('offers a copy instead of the explorer in SPV mode', async () => {
    mode = { mode: 'spv', loading: false };
    const e = sent();
    show([e]);
    expect(await screen.findByRole('button', { name: 'Copy transaction ID' })).toBeTruthy();
    expect(screen.queryByRole('link', { name: e.txid })).toBeNull();
  });

  it('says when there is nothing yet', async () => {
    show([]);
    expect(await screen.findByText(/No transactions yet\./)).toBeTruthy();
  });

  it('shows why the history could not load', async () => {
    vi.mocked(getMsigHistory).mockRejectedValue({ response: { status: 400, data: 'the wallet is not reachable' } });
    render(
      <MemoryRouter>
        <SharedWalletHistory walletId="wallet-1" />
      </MemoryRouter>,
    );
    expect((await screen.findByRole('alert')).textContent).toContain('the wallet is not reachable');
  });

  it('shows the newest five and the rest on request', async () => {
    show(Array.from({ length: 7 }, (_, i) => sent({ txid: i.toString(16).padStart(2, '0').repeat(32), note: `n${i}` })));
    await screen.findByText('n0');
    expect(screen.queryByText('n5')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Show all (7)' }));
    expect(screen.getByText('n6')).toBeTruthy();
  });
});
