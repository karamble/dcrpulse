// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import type { TreasuryFlowsResults, TreasuryPaymentsResults } from './treasuryApi';

const STORAGE_KEY = 'decred-pulse-treasury-history';
const STORAGE_VERSION = 3;

// The first block with a treasury.
export const TREASURY_ACTIVATION_HEIGHT = 552448;

// Amounts are in atoms throughout.
export interface TSpendRecord {
  txHash: string;
  amountAtoms: number;
  feeAtoms: number;
  payee: string;
  blockHeight: number;
  timestamp: string;
  voteResult: 'approved' | 'rejected';
}

export interface TAddRecord {
  txHash: string;
  amountAtoms: number;
  blockHeight: number;
  timestamp: string;
}

// Everything the treasury received and paid since activation, in two halves
// that each reach their own height: the spends through paymentsSyncHeight, and
// the contributions and block reward per UTC month through flowsSyncHeight.
export interface TreasuryStorageData {
  version: number;
  tspends: TSpendRecord[];
  paymentsSyncHeight: number;
  tadds: TAddRecord[];
  tbaseByMonth: Record<string, number>;
  flowsSyncHeight: number;
}

const empty = (): TreasuryStorageData => ({
  version: STORAGE_VERSION,
  tspends: [],
  paymentsSyncHeight: 0,
  tadds: [],
  tbaseByMonth: {},
  flowsSyncHeight: 0,
});

const isStorageData = (d: unknown): d is TreasuryStorageData => {
  const s = d as TreasuryStorageData;
  return (
    !!s &&
    s.version === STORAGE_VERSION &&
    Array.isArray(s.tspends) &&
    Number.isSafeInteger(s.paymentsSyncHeight) &&
    Array.isArray(s.tadds) &&
    typeof s.tbaseByMonth === 'object' &&
    s.tbaseByMonth !== null &&
    Number.isSafeInteger(s.flowsSyncHeight)
  );
};

// Data from an older storage version reads as empty; the snapshot refills it.
const getStorage = (): TreasuryStorageData => {
  try {
    const parsed: unknown = JSON.parse(localStorage.getItem(STORAGE_KEY) ?? 'null');
    return isStorageData(parsed) ? parsed : empty();
  } catch {
    return empty();
  }
};

const saveStorage = (storage: TreasuryStorageData): void => {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(storage));
  } catch (error) {
    console.error('Failed to save treasury data:', error);
    throw new Error('Failed to save treasury data. Storage quota may be exceeded.');
  }
};

export const getAllTSpends = (): TSpendRecord[] =>
  getStorage().tspends.sort((a, b) => b.blockHeight - a.blockHeight);

export const getAllTAdds = (): TAddRecord[] =>
  getStorage().tadds.sort((a, b) => b.blockHeight - a.blockHeight);

export const getTBaseByMonth = (): Record<string, number> => getStorage().tbaseByMonth;

export const getTreasuryStats = () => {
  const storage = getStorage();
  const totalSpentAtoms = storage.tspends.reduce((s, t) => s + t.amountAtoms + t.feeAtoms, 0);
  return {
    totalSpentAtoms,
    count: storage.tspends.length,
    paymentsSyncHeight: storage.paymentsSyncHeight,
    flowsSyncHeight: storage.flowsSyncHeight,
  };
};

// The block a scan of one half continues from.
const nextHeight = (synced: number): number => (synced > 0 ? synced + 1 : TREASURY_ACTIVATION_HEIGHT);

export const nextPaymentsHeight = (): number => nextHeight(getStorage().paymentsSyncHeight);
export const nextFlowsHeight = (): number => nextHeight(getStorage().flowsSyncHeight);

// applyPaymentsResults adds a payments scan's spends when they continue
// exactly where the stored spends end, and reports whether it did. Results
// that overlap or leave a gap are refused, so nothing is counted twice.
export const applyPaymentsResults = (r: TreasuryPaymentsResults): boolean => {
  const storage = getStorage();
  if (r.fromHeight !== nextHeight(storage.paymentsSyncHeight) || r.toHeight < r.fromHeight) {
    return false;
  }
  const spends = new Set(storage.tspends.map((t) => t.txHash));
  for (const t of r.tspends ?? []) {
    if (spends.has(t.txHash)) continue;
    storage.tspends.push({
      txHash: t.txHash,
      amountAtoms: t.amountAtoms,
      feeAtoms: t.feeAtoms,
      payee: t.payee,
      blockHeight: t.blockHeight,
      timestamp: t.timestamp,
      voteResult: t.voteResult,
    });
  }
  storage.paymentsSyncHeight = r.toHeight;
  saveStorage(storage);
  return true;
};

// applyFlowsResults adds a flows scan's contributions and block reward under
// the same rule, against the stored flows.
export const applyFlowsResults = (r: TreasuryFlowsResults): boolean => {
  const storage = getStorage();
  if (r.fromHeight !== nextHeight(storage.flowsSyncHeight) || r.toHeight < r.fromHeight) {
    return false;
  }
  const adds = new Set(storage.tadds.map((t) => t.txHash));
  for (const t of r.tadds ?? []) {
    if (adds.has(t.txHash)) continue;
    storage.tadds.push({
      txHash: t.txHash,
      amountAtoms: t.amountAtoms,
      blockHeight: t.blockHeight,
      timestamp: t.timestamp,
    });
  }
  for (const [month, atoms] of Object.entries(r.tbaseByMonth ?? {})) {
    storage.tbaseByMonth[month] = (storage.tbaseByMonth[month] ?? 0) + atoms;
  }
  storage.flowsSyncHeight = r.toHeight;
  saveStorage(storage);
  return true;
};

// takeFurther keeps each half of the stored data unless d's half reaches
// further, and reports whether it took either.
const takeFurther = (d: TreasuryStorageData): boolean => {
  const storage = getStorage();
  let took = false;
  if (d.paymentsSyncHeight > storage.paymentsSyncHeight) {
    storage.tspends = d.tspends;
    storage.paymentsSyncHeight = d.paymentsSyncHeight;
    took = true;
  }
  if (d.flowsSyncHeight > storage.flowsSyncHeight) {
    storage.tadds = d.tadds;
    storage.tbaseByMonth = d.tbaseByMonth;
    storage.flowsSyncHeight = d.flowsSyncHeight;
    took = true;
  }
  if (took) saveStorage(storage);
  return took;
};

// The whole stored data set; the shipped snapshot is one of these.
export const exportTreasuryData = (): string => JSON.stringify(getStorage(), null, 2);

// Takes each half of an export that reaches further than the stored one.
export const importTreasuryData = (json: string): { success: boolean; error?: string } => {
  try {
    const imported: unknown = JSON.parse(json);
    if (!isStorageData(imported)) {
      return { success: false, error: `Not a version ${STORAGE_VERSION} treasury export` };
    }
    if (!takeFurther(imported)) {
      return { success: false, error: 'The stored data already reaches these heights' };
    }
    return { success: true };
  } catch (error) {
    return { success: false, error: error instanceof Error ? error.message : 'Invalid JSON format' };
  }
};

export const clearTreasuryData = (): void => saveStorage(empty());

// Takes each half of the shipped snapshot that reaches further than the stored data.
export const syncWithSnapshot = async (): Promise<{ success: boolean; synced: boolean; error?: string }> => {
  try {
    const response = await fetch('/tspend-snapshot.json');
    if (!response.ok) {
      throw new Error('Failed to fetch the treasury snapshot');
    }
    const snapshot: unknown = await response.json();
    if (!isStorageData(snapshot)) {
      throw new Error('Invalid snapshot format');
    }
    return { success: true, synced: takeFurther(snapshot) };
  } catch (error) {
    return { success: false, synced: false, error: error instanceof Error ? error.message : 'Unknown error' };
  }
};
