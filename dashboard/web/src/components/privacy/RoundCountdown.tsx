// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { Timer } from 'lucide-react';
import { useNow } from './useNow';
import { clockTime, countdown, spokenCountdown } from './format';

interface Props {
  nextEpoch: number;
  epochSeconds: number;
}

// RoundCountdown ticks down to nextEpoch and shows how far the round has run.
export const RoundCountdown = ({ nextEpoch, epochSeconds }: Props) => {
  const now = useNow(1000);
  const remaining = Math.max(0, nextEpoch - Math.floor(now / 1000));
  const elapsed = Math.min(epochSeconds, Math.max(0, epochSeconds - remaining));
  const pct = epochSeconds > 0 ? (elapsed / epochSeconds) * 100 : 0;
  const at = clockTime(nextEpoch);

  return (
    <div className="p-4 rounded-lg bg-background/40 border border-border/40 space-y-3">
      <div className="flex items-center gap-2 text-xs uppercase tracking-wide text-muted-foreground">
        <Timer className="h-3.5 w-3.5" aria-hidden="true" />
        Next round
      </div>
      <div className="flex items-baseline justify-between gap-3">
        <span className="text-3xl font-semibold tabular-nums text-foreground" data-testid="round-countdown">
          {remaining > 0 ? countdown(remaining) : 'Starting'}
        </span>
        <span className="text-sm text-muted-foreground">at {at}</span>
      </div>
      <div
        role="progressbar"
        aria-label="Time through the current round"
        aria-valuemin={0}
        aria-valuemax={epochSeconds}
        aria-valuenow={elapsed}
        aria-valuetext={remaining > 0 ? `${spokenCountdown(remaining)} until the ${at} round` : `The ${at} round is starting`}
        className="h-1.5 rounded-full bg-muted/30 overflow-hidden"
      >
        {/* Keyed by round so a new round starts empty instead of sliding back. */}
        <div
          key={nextEpoch}
          className="h-full rounded-full bg-gradient-primary motion-safe:transition-[width] motion-safe:duration-1000 motion-safe:ease-linear"
          style={{ width: `${pct}%` }}
        />
      </div>
    </div>
  );
};
