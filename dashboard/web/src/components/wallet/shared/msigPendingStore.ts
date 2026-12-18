// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { createPolledStore } from '../../../hooks/polledStore';
import {
  getMsigPendingSummary,
  type MsigPendingItem,
  type MsigPendingRequest,
} from '../../../services/msigApi';
import { useMsigEvents } from './useMsigEvents';

export interface MsigPending {
  // count is what waits on this user: setup steps in every wallet plus the
  // payment requests waiting in the active one.
  count: number;
  requests: MsigPendingRequest[];
  items: MsigPendingItem[];
}

let lastKey = '[[],[]]';
let lastLists: Pick<MsigPending, 'requests' | 'items'> = { requests: [], items: [] };

// loadMsigPending keeps unchanged lists as the same arrays, so an idle poll
// leaves the snapshot equal and re-renders nothing.
export const loadMsigPending = async (): Promise<MsigPending> => {
  const s = await getMsigPendingSummary();
  const key = JSON.stringify([s.requests, s.items]);
  if (key !== lastKey) {
    lastKey = key;
    lastLists = { requests: s.requests, items: s.items };
  }
  return { count: s.count + s.approvals, ...lastLists };
};

// One poll for the whole app, every 30 s while the page is visible, keeping
// the last answer when a poll fails.
const store = createPolledStore<MsigPending>({
  ms: 30_000,
  initial: { count: 0, ...lastLists },
  load: loadMsigPending,
  onError: (_err, prev) => prev,
});

// useMsigPending reads the shared snapshot and refreshes it on every
// shared-wallet event.
export const useMsigPending = (): MsigPending => {
  const pending = store.use();
  useMsigEvents(store.refresh);
  return pending;
};
