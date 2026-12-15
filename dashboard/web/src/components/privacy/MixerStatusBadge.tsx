// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import type { MixerState, MixerTone } from './mixerState';

export const toneBadge: Record<MixerTone, string> = {
  muted: 'bg-muted/20 text-muted-foreground border-border',
  success: 'bg-success/15 text-success border-success/30',
  warning: 'bg-warning/15 text-warning border-warning/30',
  primary: 'bg-primary/15 text-primary border-primary/30',
};

interface Props {
  state: MixerState;
}

export const MixerStatusBadge = ({ state }: Props) => {
  // A live ping marks the states where our coins are in a round.
  const live = state.kind === 'mixing' || state.kind === 'queued' || state.kind === 'waiting';
  return (
    <span
      data-testid="mixer-status"
      className={`inline-flex items-center gap-1.5 px-2.5 py-0.5 rounded-full border text-xs font-medium ${toneBadge[state.tone]}`}
    >
      <span className="relative flex h-2 w-2" aria-hidden="true">
        {live && (
          <span className="absolute inline-flex h-full w-full rounded-full bg-current opacity-60 motion-safe:animate-ping" />
        )}
        <span className="relative inline-flex h-2 w-2 rounded-full bg-current" />
      </span>
      {state.label}
    </span>
  );
};
