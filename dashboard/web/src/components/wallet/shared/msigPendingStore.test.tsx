// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { describe, expect, it, vi } from 'vitest';
import type { MsigPendingSummary } from '../../../services/msigApi';

const state = vi.hoisted(() => ({ summary: null as unknown as MsigPendingSummary }));
vi.mock('../../../services/msigApi', () => ({ getMsigPendingSummary: vi.fn(async () => state.summary) }));
vi.mock('../../bisonrelay/BisonrelayLiveProvider', () => ({
  useBisonrelayLive: () => ({ addListener: () => () => {} }),
}));

import { loadMsigPending } from './msigPendingStore';

const nowSecs = Math.floor(Date.now() / 1000);
const req = (txid: string) => ({
  tempId: 'w1',
  label: 'Family savings',
  txid,
  fromUid: 'cd'.repeat(32),
  fromNick: 'alice',
  amountAtoms: 100_000_000,
  createdAt: nowSecs - 60,
});

describe('loadMsigPending', () => {
  it('counts setup steps and requests, and keeps unchanged lists as they were', async () => {
    state.summary = { items: [], count: 1, approvals: 1, requests: [req('t1')] };
    const first = await loadMsigPending();
    expect(first.count).toBe(2);
    expect(first.requests.map((r) => r.txid)).toEqual(['t1']);

    state.summary = { items: [], count: 1, approvals: 1, requests: [req('t1')] };
    const again = await loadMsigPending();
    expect(again.requests).toBe(first.requests);
    expect(again.items).toBe(first.items);

    state.summary = { items: [], count: 1, approvals: 2, requests: [req('t1'), req('t2')] };
    const more = await loadMsigPending();
    expect(more.count).toBe(3);
    expect(more.requests).not.toBe(first.requests);
    expect(more.requests.map((r) => r.txid)).toEqual(['t1', 't2']);
  });
});
