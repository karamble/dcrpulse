import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { GovernanceDashboard } from './GovernanceDashboard';
import { DialogProvider } from '../components/common/DialogProvider';
import type { TreasuryScanNote, TreasuryScanState } from '../components/governance/TreasuryScanProgressBar';
import { authFetch } from '../services/api';
import { triggerTreasuryScan } from '../services/treasuryApi';
import { applyFlowsResults, applyPaymentsResults } from '../services/treasuryStorage';

vi.mock('../services/api', () => ({ authFetch: vi.fn() }));
vi.mock('../hooks/useVisiblePoll', () => ({ useVisiblePoll: () => {} }));
vi.mock('../services/treasuryStorage', () => ({
  nextPaymentsHeight: () => 600001,
  nextFlowsHeight: () => 590001,
  syncWithSnapshot: async () => ({ success: true, synced: false }),
  applyPaymentsResults: vi.fn(),
  applyFlowsResults: vi.fn(),
}));

// Each card stands in as its refresh button, the scan it shows and its note.
type CardProps = { scan: TreasuryScanState | null; note: TreasuryScanNote | null; onRefresh: () => void };
const { card } = vi.hoisted(() => ({
  card: (label: string) => ({ scan, note, onRefresh }: CardProps) => (
    <div>
      <button onClick={onRefresh} disabled={scan !== null}>
        {label}
      </button>
      {scan && <p>{`${label} shows ${scan.kind}`}</p>}
      {note && <p>{`${label}: ${note.text}`}</p>}
    </div>
  ),
}));
vi.mock('../components/governance/TreasuryPaymentsCard', () => ({ TreasuryPaymentsCard: card('Refresh payments') }));
vi.mock('../components/governance/TreasuryStats', () => ({ TreasuryStats: card('Refresh flows') }));
vi.mock('../components/governance/TreasuryValueCard', () => ({ TreasuryValueCard: () => null }));
vi.mock('../components/governance/ActiveTreasuryVotes', () => ({ ActiveTreasuryVotes: () => null }));
vi.mock('../components/governance/TreasurySpendLimitCard', () => ({ TreasurySpendLimitCard: () => null }));

const idle = { isScanning: false, kind: '', phase: '', fromHeight: 0, currentHeight: 0, totalHeight: 0, progress: 0, tspendFound: 0, taddFound: 0, message: 'No scan in progress' };

// serve answers the treasury routes; scan answers the start, progress is read
// in turn and then stays on its last entry.
const serve = (scan: () => Response, progress: object[] = [idle], results: object = { kind: '' }) => {
  let polled = 0;
  vi.mocked(authFetch).mockImplementation(async (url) => {
    const u = String(url);
    if (u.endsWith('/scan-history')) return scan();
    if (u.endsWith('/scan-progress')) return new Response(JSON.stringify(progress[Math.min(polled++, progress.length - 1)]));
    if (u.endsWith('/scan-results')) return new Response(JSON.stringify(results));
    return new Response('[]');
  });
};
const renderPage = () =>
  render(
    <DialogProvider>
      <GovernanceDashboard />
    </DialogProvider>,
  );
const startBody = () =>
  vi.mocked(authFetch).mock.calls.find(([url]) => String(url).endsWith('/scan-history'))?.[1]?.body;

afterEach(() => { cleanup(); vi.restoreAllMocks(); });
beforeEach(() => {
  vi.mocked(authFetch).mockReset();
  vi.mocked(applyPaymentsResults).mockClear();
  vi.mocked(applyFlowsResults).mockClear();
});

describe('treasury refresh', () => {
  it('starts the payments at once and shows a rejection in the alert dialog', async () => {
    const reason = 'invalid treasury scan start height: payments start 600002 exceeds current chain tip 600000';
    vi.spyOn(console, 'error').mockImplementation(() => {});
    serve(() => new Response(`${reason}\n`, { status: 400 }));
    renderPage();
    fireEvent.click(await screen.findByRole('button', { name: 'Refresh payments' }));
    expect(await screen.findByText(reason)).toBeTruthy();
    expect(screen.getByRole('button', { name: 'OK' })).toBeTruthy();
    expect(startBody()).toBe('{"kind":"payments","paymentsFrom":600001,"flowsFrom":590001}');
  });

  it('asks before the flows refresh, then sends both heights', async () => {
    serve(() => new Response(JSON.stringify({ success: true, upToDate: true })));
    renderPage();
    fireEvent.click(await screen.findByRole('button', { name: 'Refresh flows' }));
    expect(await screen.findByText(/every block from 590,001/)).toBeTruthy();
    expect(startBody()).toBeUndefined();
    fireEvent.click(screen.getByRole('button', { name: 'Refresh' }));
    await waitFor(() => expect(startBody()).toBe('{"kind":"flows","paymentsFrom":600001,"flowsFrom":590001}'));
  });

  it('says when the records already reach the tip', async () => {
    serve(() => new Response(JSON.stringify({ success: true, upToDate: true })));
    renderPage();
    fireEvent.click(await screen.findByRole('button', { name: 'Refresh payments' }));
    expect(await screen.findByText('Refresh payments: Already up to date with the chain tip')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Refresh payments' }).hasAttribute('disabled')).toBe(false);
  });

  it('holds both refreshes while a scan runs, then stores its results', async () => {
    const results = { kind: 'payments', payments: { fromHeight: 600001, toHeight: 600100, tspends: [] } };
    const running = { ...idle, isScanning: true, kind: 'payments', phase: 'payments', message: 'Reading the treasury vote blocks for payments' };
    serve(
      () => new Response(JSON.stringify({ success: true })),
      [idle, running, { ...idle, kind: 'payments', phase: 'payments', message: 'Found 1 treasury spends' }],
      results,
    );
    renderPage();
    fireEvent.click(await screen.findByRole('button', { name: 'Refresh payments' }));
    expect(await screen.findByText('Refresh payments shows payments')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Refresh flows' }).hasAttribute('disabled')).toBe(true);
    expect(await screen.findByText('Refresh payments: Found 1 treasury spends', {}, { timeout: 4000 })).toBeTruthy();
    expect(applyPaymentsResults).toHaveBeenCalledWith(results.payments);
    expect(applyFlowsResults).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: 'Refresh flows' }).hasAttribute('disabled')).toBe(false);
  });
});

describe('a scan that finished while the page was closed', () => {
  it('stores each part of its results on load', async () => {
    const results = {
      kind: 'flows',
      payments: { fromHeight: 600001, toHeight: 600100, tspends: [] },
      flows: { fromHeight: 590001, toHeight: 600100, tadds: [], tbaseByMonth: {} },
    };
    serve(() => new Response('{}'), [idle], results);
    renderPage();
    await waitFor(() => expect(applyFlowsResults).toHaveBeenCalledWith(results.flows));
    expect(applyPaymentsResults).toHaveBeenCalledWith(results.payments);
  });
});

describe('triggerTreasuryScan', () => {
  it('retains a useful fallback when the server returns no reason', async () => {
    vi.mocked(authFetch).mockResolvedValue(new Response('', { status: 500 }));
    await expect(triggerTreasuryScan('payments', 600001, 590001)).rejects.toThrow('Failed to start the treasury scan');
  });

  it('preserves the successful response contract', async () => {
    const result = { success: true, message: 'Treasury flows scan started' };
    vi.mocked(authFetch).mockResolvedValue(new Response(JSON.stringify(result)));
    await expect(triggerTreasuryScan('flows', 552448, 552448)).resolves.toEqual(result);
    expect(authFetch).toHaveBeenCalledWith('/api/treasury/scan-history', expect.objectContaining({ body: '{"kind":"flows","paymentsFrom":552448,"flowsFrom":552448}' }));
  });
});
