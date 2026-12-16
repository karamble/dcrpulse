// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import type { MixpoolSnapshot } from '../../services/api';
import { clockTime, plural } from './format';

export type MixerStateKind = 'stopped' | 'autobuyer' | 'running' | 'mixing' | 'idle' | 'queued' | 'waiting';
export type MixerTone = 'muted' | 'success' | 'warning' | 'primary';

export interface MixerState {
  kind: MixerStateKind;
  label: string;
  tone: MixerTone;
  summary: string;
}

export interface MixerStateInput {
  running: boolean;
  autobuyerRunning: boolean;
  snapshot: MixpoolSnapshot | null;
}

// deriveMixerState folds the mixer status, the autobuyer and our share of the
// mixpool into the one state the header shows.
export function deriveMixerState({ running, autobuyerRunning, snapshot }: MixerStateInput): MixerState {
  if (!running) {
    if (autobuyerRunning) {
      return {
        kind: 'autobuyer',
        label: 'Autobuyer running',
        tone: 'warning',
        summary: 'The ticket autobuyer is using the mixed account. Stop it to start the mixer.',
      };
    }
    return {
      kind: 'stopped',
      label: 'Stopped',
      tone: 'muted',
      summary: 'Start the mixer to mix coins from the unmixed account into the mixed account.',
    };
  }
  if (!snapshot?.available) {
    return {
      kind: 'running',
      label: 'Running',
      tone: 'success',
      summary: 'Coins in the unmixed account are mixed with other wallets, round by round.',
    };
  }

  const round = `the ${clockTime(snapshot.nextEpoch)} round`;
  // Our coins in the running round outrank anything queued for the next one.
  const run = snapshot.running;
  if (run && run.mine.requests > 0) {
    const queued = snapshot.mine.requests;
    return {
      kind: 'mixing',
      label: 'Mixing',
      tone: 'primary',
      summary:
        `Your coins are mixing in the ${clockTime(run.epoch)} round.` +
        (queued > 0 ? ` ${plural(queued, 'request')} queued for ${round}.` : ''),
    };
  }

  const ours = snapshot.groups.filter((g) => g.mine.requests > 0);
  if (ours.length === 0 && snapshot.mine.requests === 0) {
    return { kind: 'idle', label: 'Running', tone: 'success', summary: `No coins queued for ${round}.` };
  }
  if (ours.length > 0 && ours.every((g) => !g.enoughPeers)) {
    const best = Math.max(...ours.map((g) => g.requests));
    const peers = `${best} of ${snapshot.minPeers} peers so far`;
    return {
      kind: 'waiting',
      label: 'Waiting for peers',
      tone: 'warning',
      summary:
        ours.length === 1
          ? `Queued for ${round} with ${peers}.`
          : `Queued for ${round}. Your groups have up to ${peers}.`,
    };
  }

  const total = snapshot.mine.requests;
  const ready = ours.filter((g) => g.enoughPeers).reduce((n, g) => n + g.mine.requests, 0);
  return {
    kind: 'queued',
    label: 'Queued',
    tone: 'primary',
    summary:
      ready >= total
        ? `Queued for ${round}. Your coins have enough peers.`
        : `Queued for ${round}. ${ready} of ${plural(total, 'request')} ${ready === 1 ? 'has' : 'have'} enough peers.`,
  };
}
