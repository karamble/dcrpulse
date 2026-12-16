// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, render, screen, within } from '@testing-library/react';
import { afterEach, expect, it } from 'vitest';
import type { MixRound } from '../../services/api';
import { MixRoundHistory } from './MixRoundHistory';
import { roundTime } from './format';

afterEach(cleanup);

const EPOCH = 600;
const tally = (requests: number, input = requests) => ({ requests, outputs: requests, input });

// round builds the round `ago` rounds before now.
const round = (ago: number, requests: number, over: Partial<MixRound> = {}): MixRound => ({
  epoch: Math.floor(Date.now() / 1000) - ago * EPOCH,
  groups: [{ mixAmount: 2.68435456, requests, mine: 0, enoughPeers: requests >= 4 }],
  totals: tally(requests),
  mine: tally(0),
  mixed: 0,
  notMixed: 0,
  pending: 0,
  ...over,
});

it('shows a loading line before the first fetch', () => {
  render(<MixRoundHistory rounds={null} epochSeconds={EPOCH} />);
  expect(screen.queryByText('Loading rounds…')).not.toBeNull();
});

it('explains that history starts with the dashboard when empty', () => {
  render(<MixRoundHistory rounds={[]} epochSeconds={EPOCH} />);
  const empty = screen.getByTestId('history-empty');
  expect(empty.textContent).toContain('No rounds recorded yet.');
  expect(empty.textContent).toContain('History starts when the dashboard starts');
  expect(screen.queryAllByTestId('history-bar')).toHaveLength(0);
});

it('draws one bar per round, scaled by requests, with markers for our outcomes', () => {
  const rounds = [
    round(4, 2),
    round(3, 8, { mine: tally(1, 2.68435456), mixed: 1 }),
    round(2, 4, { mine: tally(1, 2.68435456), notMixed: 1 }),
    round(1, 6, { mine: tally(2, 5.36870912), pending: 2 }),
  ];
  render(<MixRoundHistory rounds={rounds} epochSeconds={EPOCH} />);
  const bars = screen.getAllByTestId('history-bar');
  expect(bars).toHaveLength(4);
  expect(bars.map((b) => b.getAttribute('data-outcome'))).toEqual([null, 'mixed', 'notMixed', 'pending']);
  const height = (i: number) => (bars[i].querySelector('[data-bar]') as HTMLElement).style.height;
  // Scaled against the tallest shown round with headroom: 8 requests -> 80%.
  expect(height(1)).toBe('80%');
  expect(height(0)).toBe('20%');
  expect(bars[2].getAttribute('title')).toBe(
    `${roundTime(rounds[2].epoch, Date.now())} round: 4 requests in 1 group. Yours: 1 request, 1 not mixed`,
  );

  const summary = screen.getByTestId('history-summary').textContent;
  expect(summary).toBe(
    `4 rounds since ${roundTime(rounds[0].epoch, Date.now())}. Your coins: 1 mixed, 1 not mixed, 2 pending.`,
  );
  expect(screen.getByRole('img').getAttribute('aria-labelledby')).toBe('mixhistory-summary');
});

it('lists up to five of our latest rounds, newest first', () => {
  const rounds = Array.from({ length: 7 }, (_, i) => round(7 - i, 5, { mine: tally(1, 1.5 + i), mixed: 1 }));
  render(<MixRoundHistory rounds={rounds} epochSeconds={EPOCH} />);
  const items = within(screen.getByTestId('history-ours')).getAllByRole('listitem');
  expect(items).toHaveLength(5);
  expect(items[0].textContent).toContain(roundTime(rounds[6].epoch, Date.now()));
  expect(items[0].textContent).toContain('7.50000000 DCR');
  expect(items[4].textContent).toContain('3.50000000 DCR');
});

it('says when none of our coins were in the recorded rounds', () => {
  render(<MixRoundHistory rounds={[round(2, 3), round(1, 5)]} epochSeconds={EPOCH} />);
  expect(screen.getByTestId('history-summary').textContent).toContain('None of your coins were in these rounds.');
  expect(screen.queryByTestId('history-ours')).toBeNull();
});

it('gives every round a fixed slot in the 24 h window, newest on the right', () => {
  const only = round(1, 131);
  render(<MixRoundHistory rounds={[only]} epochSeconds={EPOCH} />);
  const strip = screen.getByTestId('history-strip');
  expect(strip.className).toContain('grid-cols-[repeat(48,minmax(0,1fr))]');
  expect(strip.className).toContain('md:grid-cols-[repeat(144,minmax(0,1fr))]');
  const slots = Array.from(strip.children);
  expect(slots).toHaveLength(144);
  expect(screen.getAllByTestId('history-slot-empty')).toHaveLength(143);
  expect(slots[143].getAttribute('data-testid')).toBe('history-bar');
  // A lone round is not a full-height slab.
  expect((slots[143].querySelector('[data-bar]') as HTMLElement).style.height).toBe('80%');
  // Below md only the newest 48 slots show.
  expect(slots.filter((el) => el.className.includes('hidden md:flex'))).toHaveLength(96);
  expect(slots[95].className).toContain('hidden md:flex');
  expect(slots[96].className).not.toContain('hidden');

  // Left labels date the window start; the right one is the newest round.
  const axis = Array.from(screen.getByTestId('history-axis').children).map((el) => el.textContent);
  const now = Date.now();
  expect(axis).toEqual([
    roundTime(only.epoch - 47 * EPOCH, now),
    roundTime(only.epoch - 143 * EPOCH, now),
    roundTime(only.epoch, now),
  ]);
});

it('labels the oldest shown round once the window is full and drops older ones', () => {
  const rounds = Array.from({ length: 150 }, (_, i) => round(150 - i, 4 + (i % 3)));
  render(<MixRoundHistory rounds={rounds} epochSeconds={EPOCH} />);
  expect(screen.getAllByTestId('history-bar')).toHaveLength(144);
  expect(screen.queryAllByTestId('history-slot-empty')).toHaveLength(0);
  const axis = Array.from(screen.getByTestId('history-axis').children).map((el) => el.textContent);
  const now = Date.now();
  expect(axis).toEqual([roundTime(rounds[102].epoch, now), roundTime(rounds[6].epoch, now), roundTime(rounds[149].epoch, now)]);
});

it('prints a lone round time once when the round length is unknown', () => {
  const only = round(1, 5);
  render(<MixRoundHistory rounds={[only]} epochSeconds={0} />);
  const axis = Array.from(screen.getByTestId('history-axis').children).map((el) => el.textContent);
  expect(axis).toEqual(['', '', roundTime(only.epoch, Date.now())]);
});

it('keeps small rounds visible next to a busy one', () => {
  render(<MixRoundHistory rounds={[round(2, 200), round(1, 1)]} epochSeconds={EPOCH} />);
  const bars = screen.getAllByTestId('history-bar');
  expect((bars[1].querySelector('[data-bar]') as HTMLElement).style.height).toBe('6%');
});
