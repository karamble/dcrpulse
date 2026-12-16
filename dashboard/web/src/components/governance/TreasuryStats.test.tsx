import { cloneElement, type ReactElement } from 'react';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { getTreasuryRunway } from '../../services/treasuryApi';
import { RunwayCard, TreasuryStats, runwayText } from './TreasuryStats';

// jsdom lays nothing out, so the chart gets a fixed size.
vi.mock('recharts', async (original) => ({
  ...(await original<typeof import('recharts')>()),
  ResponsiveContainer: ({ children }: { children: ReactElement }) => cloneElement(children, { width: 800, height: 300 }),
}));
// Records from ten days ago; the runway ends 27 years on. Tests may swap the
// stored spends.
const { recent, exhausted, stored } = vi.hoisted(() => {
  const now = new Date();
  const recent = new Date(now.getTime() - 10 * 24 * 3600 * 1000).toISOString();
  return {
    recent,
    exhausted: new Date(Date.UTC(now.getUTCFullYear() + 27, now.getUTCMonth(), 1)).toISOString().slice(0, 7),
    stored: {
      tspends: [{ txHash: 'a', amountAtoms: 600000000000, feeAtoms: 14020, payee: 'Ds', blockHeight: 1080576, timestamp: recent, voteResult: 'approved' }],
    },
  };
});
vi.mock('../../hooks/useVisiblePoll', () => ({ useVisiblePoll: () => {} }));
vi.mock('../../services/dcrdexApi', () => ({ getDexRates: async () => ({}) }));
vi.mock('../../services/treasuryApi', () => ({
  getTreasuryOutlook: vi.fn(async () => ({ fromHeight: 1, targetBlockSeconds: 300, months: [] })),
  getTreasuryRunway: vi.fn(async (spend: number) => ({
    fromHeight: 1, balanceAtoms: 1, monthlySpendAtoms: spend, firstMonthNetAtoms: 1,
    targetBlockSeconds: 300, projectionMonths: 1200, months: 324, exhaustedMonth: exhausted, beyond: false,
  })),
}));
vi.mock('../../services/treasuryStorage', () => ({
  getAllTSpends: () => stored.tspends,
  getAllTAdds: () => [{ txHash: 'b', amountAtoms: 100000000, blockHeight: 1080000, timestamp: recent }],
  getTBaseByMonth: () => ({ [recent.slice(0, 7)]: 470000000000 }),
  getTreasuryStats: () => ({ totalSpentAtoms: 600000014020, count: 1, paymentsSyncHeight: 1118350, flowsSyncHeight: 1118350 }),
}));

afterEach(cleanup);

describe('runwayText', () => {
  it('writes whole months as years and months', () => {
    expect(runwayText(324)).toBe('27 years');
    expect(runwayText(325)).toBe('27 years 1 month');
    expect(runwayText(13)).toBe('1 year 1 month');
    expect(runwayText(5)).toBe('5 months');
    expect(runwayText(0)).toBe('0 months');
  });
});

describe('inflow vs outflow legend', () => {
  it('hides and shows a series when its legend entry is clicked', async () => {
    const { container } = render(<TreasuryStats balanceAtoms={88000000000000} series={[]} />);
    const bars = () => container.querySelectorAll('.recharts-bar').length;
    await waitFor(() => expect(bars()).toBe(3));

    fireEvent.click(screen.getByText('Spends'));
    await waitFor(() => expect(bars()).toBe(2));
    expect(screen.getByText('Spends').style.textDecoration).toBe('line-through');

    fireEvent.click(screen.getByText('Spends'));
    await waitFor(() => expect(bars()).toBe(3));
    expect(screen.getByText('Spends').style.textDecoration).toBe('');
  });
});

describe('inflow vs outflow reach', () => {
  it('counts only the spends up to the block the flows reach', () => {
    const year = new Date().getUTCFullYear() - 2;
    const old = (blockHeight: number) => [
      { txHash: 'c', amountAtoms: 5, feeAtoms: 0, payee: 'Ds', blockHeight, timestamp: new Date(Date.UTC(year, 5, 1)).toISOString(), voteResult: 'approved' },
    ];
    const kept = stored.tspends;
    try {
      stored.tspends = old(1118351);
      render(<TreasuryStats balanceAtoms={1} series={[]} />);
      expect(screen.queryByRole('option', { name: String(year) })).toBeNull();
      cleanup();
      stored.tspends = old(1118350);
      render(<TreasuryStats balanceAtoms={1} series={[]} />);
      expect(screen.getByRole('option', { name: String(year) })).toBeTruthy();
    } finally {
      stored.tspends = kept;
    }
  });
});

describe('inflow vs outflow refresh', () => {
  it('starts the flows refresh, and holds it while a scan runs', () => {
    const onRefresh = vi.fn();
    const { rerender } = render(<TreasuryStats balanceAtoms={1} series={[]} onRefresh={onRefresh} />);
    const button = () => screen.getByRole('button', { name: 'Refresh the treasury flows' });
    fireEvent.click(button());
    expect(onRefresh).toHaveBeenCalledTimes(1);
    expect(screen.getByText(/through block 1,118,350/)).toBeTruthy();

    const progress = {
      isScanning: true, kind: 'flows' as const, phase: 'flows' as const, fromHeight: 1118351, currentHeight: 1120000,
      totalHeight: 1141654, progress: 7, tspendFound: 0, taddFound: 0, message: 'Reading every block for the block reward and contributions',
    };
    rerender(<TreasuryStats balanceAtoms={1} series={[]} onRefresh={onRefresh} scan={{ kind: 'flows', progress }} />);
    expect(button().hasAttribute('disabled')).toBe(true);
    expect(screen.getByText('Reading every block for the block reward and contributions')).toBeTruthy();
    expect(screen.getByText('Block 1,120,000 of 1,141,654')).toBeTruthy();

    rerender(<TreasuryStats balanceAtoms={1} series={[]} onRefresh={onRefresh} note={{ kind: 'flows', text: 'Found 0 treasury spends and 2 contributions', warn: false }} />);
    expect(button().hasAttribute('disabled')).toBe(false);
    expect(screen.getByText('Found 0 treasury spends and 2 contributions')).toBeTruthy();
  });
});

describe('RunwayCard', () => {
  const runway = vi.mocked(getTreasuryRunway);
  const measured = 367354236468;

  it('projects the measured average until the viewer types an amount', async () => {
    runway.mockClear();
    render(<RunwayCard measuredAtoms={measured} />);
    await waitFor(() => expect(runway).toHaveBeenLastCalledWith(measured));
    expect(await screen.findByText('27 years')).toBeTruthy();
    expect(screen.getByText(/last 12 months' average/)).toBeTruthy();

    const field = screen.getByLabelText('Monthly spend in DCR');
    fireEvent.change(field, { target: { value: '5000' } });
    await act(() => new Promise((r) => setTimeout(r, 200)));
    expect(runway).toHaveBeenCalledTimes(1); // waits for typing to pause
    await waitFor(() => expect(runway).toHaveBeenLastCalledWith(500000000000));
    expect(await screen.findByText(/your amount/)).toBeTruthy();

    fireEvent.change(field, { target: { value: 'abc' } });
    expect(screen.getByText('Use a positive number with up to 8 decimals')).toBeTruthy();
    await act(() => new Promise((r) => setTimeout(r, 500)));
    expect(runway).toHaveBeenCalledTimes(2);

    fireEvent.click(screen.getByText('Use measured'));
    await waitFor(() => expect(runway).toHaveBeenCalledTimes(3));
    expect(runway).toHaveBeenLastCalledWith(measured);
  });
});
