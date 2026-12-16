// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { Settings2 } from 'lucide-react';
import { Link } from 'react-router-dom';
import { CollapsibleCard } from './CollapsibleCard';
import { plural } from './format';

interface Props {
  mixedAccount: number;
  changeAccount: number;
  // 0 while the queue is unavailable.
  epochSeconds: number;
  minPeers: number;
}

export const MixerDetails = ({ mixedAccount, changeAccount, epochSeconds, minPeers }: Props) => {
  const rows: [string, string][] = [
    ['Mixed account', `mixed · #${mixedAccount}`],
    ['Unmixed account', `unmixed · #${changeAccount}`],
    ['Branch', '0 (external)'],
    ['Network', 'Peer-to-peer via dcrd'],
  ];
  if (epochSeconds > 0) rows.push(['Round length', plural(Math.round(epochSeconds / 60), 'minute')]);
  if (minPeers > 0) rows.push(['Peers per group', `at least ${minPeers}`]);

  return (
    <CollapsibleCard title="Details" hint="Accounts, network and the debug log" icon={Settings2}>
      <dl className="grid grid-cols-1 md:grid-cols-2 gap-y-2 gap-x-8 text-sm">
        {rows.map(([k, v]) => (
          <div key={k} className="flex justify-between gap-4">
            <dt className="text-muted-foreground">{k}</dt>
            <dd className="font-mono text-right">{v}</dd>
          </div>
        ))}
      </dl>
      <p className="mt-4 text-xs text-muted-foreground">
        Mixer debug logging adds detailed dcrwallet lines to the Wallet log tab. Turn it on in{' '}
        <Link to="/wallet/settings/privacy" className="text-primary hover:underline">
          privacy settings
        </Link>
        .
      </p>
    </CollapsibleCard>
  );
};
