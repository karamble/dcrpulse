import { describe, expect, it, vi } from 'vitest';

// Months are UTC whatever the viewer's zone; run in one where they differ.
vi.stubEnv('TZ', 'America/Sao_Paulo');
import type { TAddRecord, TSpendRecord } from './treasuryStorage';
import { flowsByMonth, monthlyRows, recentSpend, yearlyRows } from './treasuryFlows';

const SECOND = 1000;
const HOUR = 3600 * SECOND;
const DAY = 24 * HOUR;
const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];

// at writes the instant ms as a timestamp in the given UTC offset.
const at = (ms: number, offsetHours = 0): string => {
  const local = new Date(ms + offsetHours * HOUR).toISOString().slice(0, 19);
  if (offsetHours === 0) return `${local}Z`;
  return `${local}${offsetHours > 0 ? '+' : '-'}${String(Math.abs(offsetHours)).padStart(2, '0')}:00`;
};
const monthKey = (ms: number): string => new Date(ms).toISOString().slice(0, 7);

const spend = (timestamp: string, amountAtoms: number, feeAtoms = 0, blockHeight = 1): TSpendRecord => ({
  txHash: `${timestamp}-${amountAtoms}`, amountAtoms, feeAtoms, payee: 'Ds', blockHeight, timestamp, voteResult: 'approved',
});
const add = (timestamp: string, amountAtoms: number): TAddRecord => ({ txHash: timestamp, amountAtoms, blockHeight: 1, timestamp });

const now = new Date();
const year = now.getUTCFullYear();
const lastMonth = Date.UTC(year, now.getUTCMonth() - 1, 1);
const thisMonth = Date.UTC(year, now.getUTCMonth(), 1);

describe('flowsByMonth', () => {
  it('puts every record in its UTC month and counts spend fees', () => {
    const m = flowsByMonth(
      [
        spend(at(lastMonth + 16 * DAY + 4 * HOUR, 2), 606308751309, 14020),
        spend(at(thisMonth + HOUR, -2), 100), // the month before in its own zone
      ],
      [add(at(lastMonth + DAY), 250000000000)],
      { [monthKey(lastMonth)]: 470000000000, [monthKey(thisMonth)]: 460000000000 },
    );
    expect(m.get(monthKey(lastMonth))).toEqual({ blockRewardAtoms: 470000000000, contributionsAtoms: 250000000000, spendsAtoms: 606308765329 });
    expect(m.get(monthKey(thisMonth))).toEqual({ blockRewardAtoms: 460000000000, contributionsAtoms: 0, spendsAtoms: 100 });
  });

  it('leaves out spends above the height the flows reach', () => {
    const m = flowsByMonth([spend(at(lastMonth), 5, 0, 100), spend(at(lastMonth + DAY), 7, 0, 101)], [], {}, 100);
    expect(m.get(monthKey(lastMonth))?.spendsAtoms).toBe(5);
  });
});

describe('monthlyRows and yearlyRows', () => {
  const m = flowsByMonth([spend(at(Date.UTC(year - 2, 2, 10)), 7)], [], {
    [monthKey(Date.UTC(year - 2, 2, 1))]: 5,
    [monthKey(Date.UTC(year, 0, 1))]: 3,
  });

  it('lists a year month by month, up to the current month', () => {
    const rows = monthlyRows(m, year, now);
    expect(rows.map((r) => r.label)).toEqual(MONTHS.slice(0, now.getUTCMonth() + 1));
    expect(rows[0]).toEqual({ label: 'Jan', blockRewardAtoms: 3, contributionsAtoms: 0, spendsAtoms: 0 });
    expect(monthlyRows(m, year - 2, now)).toHaveLength(12);
  });

  it('lists every year from the first record to now, empty ones included', () => {
    expect(yearlyRows(m, now)).toEqual([
      { label: String(year - 2), blockRewardAtoms: 5, contributionsAtoms: 0, spendsAtoms: 7 },
      { label: String(year - 1), blockRewardAtoms: 0, contributionsAtoms: 0, spendsAtoms: 0 },
      { label: String(year), blockRewardAtoms: 3, contributionsAtoms: 0, spendsAtoms: 0 },
    ]);
  });
});

describe('recentSpend', () => {
  const start = Date.UTC(year, now.getUTCMonth() - 12, 1);

  it('sums the last twelve full UTC months of spending, fees included', () => {
    const r = recentSpend(
      [
        spend(at(start), 1_000_000_000_000, 10_000), // first second of the window
        spend(at(thisMonth - SECOND), 200_000_000_000, 20_001), // last second
        spend(at(start - SECOND), 9_000_000_000_000), // before it
        spend(at(thisMonth + DAY), 9_000_000_000_000), // the current month
      ],
      now,
    );
    expect(r.outflowAtoms).toBe(1_200_000_030_001);
    expect(r.monthlyAtoms).toBe(100_000_002_500);
  });
});
