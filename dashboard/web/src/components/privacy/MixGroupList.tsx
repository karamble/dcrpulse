// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { CheckCircle2, Hourglass } from 'lucide-react';
import type { MixpoolGroup } from '../../services/api';
import { fmtDcr, plural } from './format';

// Past this many peers the bar stops growing and shows a +n count.
const MAX_SLOTS = 12;

interface PeerBarProps {
  requests: number;
  minPeers: number;
  mine: number;
  enough: boolean;
}

// PeerBar draws one slot per peer, ours first, with empty slots up to minPeers.
export const PeerBar = ({ requests, minPeers, mine, enough }: PeerBarProps) => {
  const slots = Math.max(minPeers, requests);
  const shown = Math.min(slots, MAX_SLOTS);
  const label = `${requests} of ${minPeers} peers${mine > 0 ? `, ${mine} yours` : ''}`;
  return (
    <div role="img" aria-label={label} className="flex items-center gap-1">
      {Array.from({ length: shown }, (_, i) => {
        let cls = 'border border-dashed border-muted-foreground/40';
        if (i < mine) cls = 'bg-primary';
        else if (i < requests) cls = enough ? 'bg-success/70' : 'bg-muted-foreground/50';
        return <span key={i} data-slot={i < mine ? 'mine' : i < requests ? 'peer' : 'empty'} className={`h-2.5 w-4 sm:w-5 rounded-full ${cls}`} />;
      })}
      {slots > shown && <span className="ml-1 text-xs text-muted-foreground tabular-nums">+{slots - shown}</span>}
    </div>
  );
};

interface Props {
  groups: MixpoolGroup[];
  minPeers: number;
}

export const MixGroupList = ({ groups, minPeers }: Props) => (
  <ul className="space-y-1.5" aria-label="Mix groups by amount">
    {groups.map((g) => {
      const yours = g.mine.requests > 0;
      return (
        <li
          key={`${g.mixAmount}-${g.scriptClass}-${g.txVersion}-${g.lockTime}-${g.pairingFlags}`}
          data-testid="mix-group"
          data-yours={yours || undefined}
          className={`flex flex-wrap items-center gap-x-4 gap-y-2 px-3 py-2.5 rounded-lg border transition-colors ${
            yours ? 'border-primary/40 bg-primary/5' : 'border-border/30 bg-background/20'
          }`}
        >
          <div className="order-1 flex-1 sm:flex-none sm:w-44 min-w-0">
            <p className="font-mono text-sm tabular-nums text-foreground">
              {fmtDcr(g.mixAmount)} <span className="text-muted-foreground">DCR</span>
            </p>
            <p className="text-[11px] text-muted-foreground">{plural(g.outputs, 'output')}</p>
          </div>
          <div className="order-3 sm:order-2 basis-full sm:basis-auto sm:flex-1 min-w-0">
            <PeerBar requests={g.requests} minPeers={minPeers} mine={g.mine.requests} enough={g.enoughPeers} />
          </div>
          <div className="order-2 sm:order-3 flex items-center justify-end gap-2 shrink-0">
            <span className="text-xs text-muted-foreground tabular-nums">
              {g.enoughPeers ? plural(g.requests, 'peer') : `${g.requests} / ${minPeers} peers`}
            </span>
            {g.enoughPeers ? (
              <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-[11px] font-medium bg-success/15 text-success">
                <CheckCircle2 className="h-3 w-3" aria-hidden="true" />
                Ready
              </span>
            ) : (
              <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-[11px] font-medium bg-muted/30 text-muted-foreground">
                <Hourglass className="h-3 w-3" aria-hidden="true" />
                Waiting
              </span>
            )}
            {yours && (
              <span className="px-2 py-0.5 rounded-full text-[11px] font-semibold bg-primary/15 text-primary border border-primary/30">
                {g.mine.requests > 1 ? `Yours (${g.mine.requests})` : 'Yours'}
              </span>
            )}
          </div>
        </li>
      );
    })}
  </ul>
);
