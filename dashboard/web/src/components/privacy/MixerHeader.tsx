// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { ReactNode, useId, useState } from 'react';
import { CircleHelp, Shuffle } from 'lucide-react';
import { MixerStatusBadge } from './MixerStatusBadge';
import type { MixerState, MixerTone } from './mixerState';
import { plural } from './format';

const toneTile: Record<MixerTone, string> = {
  muted: 'bg-muted/10 border-border/50 text-muted-foreground',
  success: 'bg-success/10 border-success/30 text-success',
  warning: 'bg-warning/10 border-warning/30 text-warning',
  primary: 'bg-primary/10 border-primary/30 text-primary',
};

interface Props {
  state: MixerState;
  // Both 0 while the queue is unavailable; the copy then stays generic.
  epochSeconds: number;
  minPeers: number;
  controls: ReactNode;
}

export const MixerHeader = ({ state, epochSeconds, minPeers, controls }: Props) => {
  const [howOpen, setHowOpen] = useState(false);
  const howId = useId();
  const every = epochSeconds > 0 ? `every ${plural(Math.round(epochSeconds / 60), 'minute')}` : 'at regular intervals';
  const peers = minPeers > 0 ? minPeers : 4;

  return (
    <section aria-labelledby="mixer-title" className="p-5 rounded-xl bg-gradient-card border border-border/50">
      <div className="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
        <div className="flex items-start gap-3 min-w-0">
          <div className={`p-2.5 rounded-xl border shrink-0 ${toneTile[state.tone]}`} aria-hidden="true">
            <Shuffle className="h-5 w-5" />
          </div>
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
              <h2 id="mixer-title" className="text-lg font-semibold leading-tight">
                StakeShuffle mixing
              </h2>
              <MixerStatusBadge state={state} />
            </div>
            <p className="mt-1 text-sm text-muted-foreground" data-testid="mixer-summary">
              {state.summary}
            </p>
          </div>
        </div>
        <div className="flex items-center gap-2 shrink-0">
          <button
            type="button"
            aria-expanded={howOpen}
            aria-controls={howId}
            onClick={() => setHowOpen(!howOpen)}
            className="inline-flex items-center gap-1.5 px-3 py-2 rounded-lg border border-border/50 text-sm text-muted-foreground hover:text-foreground hover:bg-muted/20 transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary/60"
          >
            <CircleHelp className="h-4 w-4" aria-hidden="true" />
            How it works
          </button>
          {controls}
        </div>
      </div>

      {howOpen && (
        <div id={howId} className="mt-4 pt-4 border-t border-border/30 grid gap-3 sm:grid-cols-2 text-sm">
          <p className="text-muted-foreground">
            <span className="font-medium text-foreground">Standard amounts.</span> The mixer splits coins from
            the unmixed account into standard amounts, so mixed outputs look alike.
          </p>
          <p className="text-muted-foreground">
            <span className="font-medium text-foreground">Rounds.</span> A round starts {every}. Wallets queued
            with the same amount mix together, peer to peer.
          </p>
          <p className="text-muted-foreground">
            <span className="font-medium text-foreground">Peers.</span> A group needs at least {peers} peers.
            With fewer, the coins stay queued for a later round.
          </p>
          <p className="text-muted-foreground">
            <span className="font-medium text-foreground">Mixed account.</span> Mixed coins land in the mixed
            account. Spend from there to keep the privacy you gained.
          </p>
          <p className="sm:col-span-2 text-xs text-muted-foreground">
            Mixing continues only while the dashboard is running.
          </p>
        </div>
      )}
    </section>
  );
};
