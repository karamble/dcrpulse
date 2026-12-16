import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { TreasuryFlowsResults, TreasuryPaymentsResults } from './treasuryApi';
import shipped from '../../public/tspend-snapshot.json';
import {
  applyFlowsResults,
  applyPaymentsResults,
  clearTreasuryData,
  exportTreasuryData,
  getAllTAdds,
  getAllTSpends,
  getTBaseByMonth,
  getTreasuryStats,
  importTreasuryData,
  nextFlowsHeight,
  nextPaymentsHeight,
  syncWithSnapshot,
} from './treasuryStorage';

const stamp = new Date().toISOString();

const payments = (fromHeight: number, toHeight: number, txHash?: string): TreasuryPaymentsResults => ({
  fromHeight,
  toHeight,
  tspends: txHash
    ? [{ txHash, amount: 1, amountAtoms: 100000000, feeAtoms: 5, payee: 'Ds', blockHeight: toHeight, blockHash: 'h', timestamp: stamp, voteResult: 'approved' }]
    : [],
});
const flows = (fromHeight: number, toHeight: number, tbase: Record<string, number>, txHash?: string): TreasuryFlowsResults => ({
  fromHeight,
  toHeight,
  tbaseByMonth: tbase,
  tadds: txHash ? [{ txHash, amountAtoms: 7, blockHeight: toHeight, blockHash: 'h', timestamp: stamp }] : [],
});
const heights = () => {
  const s = getTreasuryStats();
  return [s.paymentsSyncHeight, s.flowsSyncHeight];
};

// jsdom here has no localStorage; a map stands in for it.
beforeEach(() => {
  const items = new Map<string, string>();
  vi.stubGlobal('localStorage', {
    getItem: (k: string) => items.get(k) ?? null,
    setItem: (k: string, v: string) => void items.set(k, v),
    removeItem: (k: string) => void items.delete(k),
    clear: () => items.clear(),
  });
});
afterEach(() => vi.unstubAllGlobals());

describe('applyPaymentsResults', () => {
  it('takes spends that continue exactly where the stored spends end, once', () => {
    expect(nextPaymentsHeight()).toBe(552448);
    expect(applyPaymentsResults(payments(552449, 552500))).toBe(false); // must start at activation
    expect(applyPaymentsResults(payments(552448, 552500, 'a'))).toBe(true);
    expect(applyPaymentsResults(payments(552448, 552500, 'a'))).toBe(false); // the same scan again
    expect(applyPaymentsResults(payments(552502, 552600))).toBe(false); // a gap
    expect(applyPaymentsResults(payments(552501, 552501, 'a'))).toBe(true); // a stored spend stays once
    expect(heights()).toEqual([552501, 0]);
    expect(nextPaymentsHeight()).toBe(552502);
    expect(nextFlowsHeight()).toBe(552448);
    expect(getAllTSpends().map((t) => [t.txHash, t.amountAtoms, t.feeAtoms])).toEqual([['a', 100000000, 5]]);
  });
});

describe('applyFlowsResults', () => {
  it('takes flows that continue exactly where the stored flows end, apart from the spends', () => {
    applyPaymentsResults(payments(552448, 552900, 'a'));
    expect(applyFlowsResults(flows(552449, 552500, { m1: 10 }))).toBe(false);
    expect(applyFlowsResults(flows(552448, 552500, { m1: 10 }, 'b'))).toBe(true);
    expect(applyFlowsResults(flows(552448, 552500, { m1: 10 }, 'b'))).toBe(false);
    expect(applyFlowsResults(flows(552502, 552600, { m1: 10 }))).toBe(false);
    expect(applyFlowsResults(flows(552501, 552501, { m1: 3, m2: 4 }, 'b'))).toBe(true);
    expect(getTBaseByMonth()).toEqual({ m1: 13, m2: 4 });
    expect(getAllTAdds().map((t) => t.txHash)).toEqual(['b']);
    expect(heights()).toEqual([552900, 552501]);
  });
});

describe('export and import', () => {
  it('round-trips the whole data set and takes each half that reaches further', () => {
    applyPaymentsResults(payments(552448, 552500, 'a'));
    applyFlowsResults(flows(552448, 552450, { m1: 10 }));
    const exported = exportTreasuryData();
    clearTreasuryData();
    expect(importTreasuryData(exported)).toEqual({ success: true });
    expect(exportTreasuryData()).toBe(exported);
    expect(importTreasuryData(exported).success).toBe(false);

    applyFlowsResults(flows(552451, 552600, { m1: 1 }));
    const furtherPayments = { ...JSON.parse(exported), tspends: [], paymentsSyncHeight: 552700 };
    expect(importTreasuryData(JSON.stringify(furtherPayments))).toEqual({ success: true });
    expect(heights()).toEqual([552700, 552600]);
    expect(getAllTSpends()).toEqual([]);
    expect(getTBaseByMonth()).toEqual({ m1: 11 });

    expect(importTreasuryData(JSON.stringify({ version: 2, tspends: [], tadds: [], tbaseByMonth: {}, lastSyncHeight: 999999 })).success).toBe(false);
  });
});

describe('syncWithSnapshot', () => {
  const snapshot = { version: 3, tspends: [], paymentsSyncHeight: 552600, tadds: [], tbaseByMonth: { m1: 7 }, flowsSyncHeight: 552600 };
  const serve = (body: unknown) =>
    vi.stubGlobal('fetch', vi.fn(async () => ({ ok: true, json: async () => body })));

  it('loads a snapshot that reaches further than the stored data', async () => {
    serve(snapshot);
    expect(await syncWithSnapshot()).toEqual({ success: true, synced: true });
    expect(heights()).toEqual([552600, 552600]);
    expect(getTBaseByMonth()).toEqual({ m1: 7 });
  });

  it('keeps each stored half that already reaches as far', async () => {
    applyFlowsResults(flows(552448, 552700, { m1: 1 }));
    serve(snapshot);
    expect(await syncWithSnapshot()).toEqual({ success: true, synced: true }); // its payments reach further
    expect(heights()).toEqual([552600, 552700]);
    expect(getTBaseByMonth()).toEqual({ m1: 1 });
    applyPaymentsResults(payments(552601, 552800));
    expect(await syncWithSnapshot()).toEqual({ success: true, synced: false });
  });

  it('drops data stored in the old format', async () => {
    localStorage.setItem('decred-pulse-treasury-history', JSON.stringify({ version: 2, tspends: [], tadds: [], tbaseByMonth: {}, lastSyncHeight: 1080000 }));
    serve(snapshot);
    expect(await syncWithSnapshot()).toEqual({ success: true, synced: true });
    expect(heights()).toEqual([552600, 552600]);
  });

  it('loads the snapshot the app ships', async () => {
    serve(shipped);
    expect(await syncWithSnapshot()).toEqual({ success: true, synced: true });
    expect(heights()).toEqual([shipped.paymentsSyncHeight, shipped.flowsSyncHeight]);
    expect(getAllTSpends()).toHaveLength(shipped.tspends.length);
  });
});
