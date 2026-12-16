// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useState } from 'react';
import { Radio } from 'lucide-react';
import { getSyncProgress, getWalletStatus, type SyncProgressData, type WalletStatus } from '../services/api';
import { useVisiblePoll } from '../hooks/useVisiblePoll';
import { CardHeader } from './common/CardHeader';

// SpvStatusCard is the home page in SPV mode: the wallet follows the chain
// through its peers, so their sync state stands in for the node's.
export const SpvStatusCard = () => {
  const [sync, setSync] = useState<SyncProgressData | null>(null);
  const [wallet, setWallet] = useState<WalletStatus | null>(null);

  useVisiblePoll(async () => {
    const [s, w] = await Promise.all([getSyncProgress().catch(() => null), getWalletStatus().catch(() => null)]);
    setSync(s);
    setWallet(w);
  }, 10000);

  return (
    <div className="p-6 rounded-xl bg-gradient-card border border-border/50">
      <CardHeader
        icon={Radio}
        variant="section"
        title="SPV mode"
        subtitle="The wallet follows the chain through its peers; the node is off."
        className="mb-4"
      />
      <dl className="grid grid-cols-1 sm:grid-cols-3 gap-4 text-sm">
        <div>
          <dt className="text-muted-foreground">Sync</dt>
          <dd className="font-medium">{wallet?.syncMessage || 'Waiting for the wallet'}</dd>
        </div>
        <div>
          <dt className="text-muted-foreground">Peers</dt>
          <dd className="font-medium tabular-nums">{sync?.peerCount ?? 0}</dd>
        </div>
        <div>
          <dt className="text-muted-foreground">Latest block</dt>
          <dd className="font-medium tabular-nums">{wallet?.syncHeight ? wallet.syncHeight.toLocaleString() : '-'}</dd>
        </div>
      </dl>
    </div>
  );
};
