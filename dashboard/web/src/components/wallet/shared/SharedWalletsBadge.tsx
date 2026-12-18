// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { createPolledStore } from '../../../hooks/polledStore';
import { getMsigAttention } from '../../../services/msigApi';
import { useMsigEvents } from './useMsigEvents';

// One poll for the whole app, every 30 s while the page is visible, keeping
// the last count when a poll fails.
const store = createPolledStore<{ count: number }>({
  ms: 30_000,
  initial: { count: 0 },
  load: async () => ({ count: await getMsigAttention() }),
  onError: (_err, prev) => prev,
});

// SharedWalletsBadge counts what waits on this user in shared wallets: setup
// steps and payment requests to approve.
export const SharedWalletsBadge = () => {
  const { count } = store.use();
  useMsigEvents(store.refresh);
  if (count === 0) return null;
  return (
    <span className="ml-auto inline-flex items-center justify-center min-w-[1.25rem] h-5 px-1.5 rounded-full bg-primary text-primary-foreground text-[10px] font-semibold">
      <span aria-hidden="true">{count}</span>
      <span className="sr-only">, {count} waiting for you</span>
    </span>
  );
};
