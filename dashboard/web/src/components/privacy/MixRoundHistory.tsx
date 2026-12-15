// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { History, Loader2 } from 'lucide-react';
import type { MixRound } from '../../services/api';
import { fmtDcr, plural, roundTime } from './format';

// Rounds with our coins listed under the strip.
const RECENT_OURS = 5;
// One fixed slot per round for the backend's 24 h window, newest on the right.
const WINDOW_ROUNDS = 144;
// Below md the strip shows only the newest slots, so bars stay visible.
const NARROW_ROUNDS = 48;
// The tallest bar reaches 1/HEADROOM of the strip, so a lone round is no slab.
const HEADROOM = 1.25;
// Smallest bar height, in percent, for a round with any requests.
const MIN_BAR = 6;

type Outcome = 'mixed' | 'notMixed' | 'pending' | null;

// outcome picks the marker for a round: not mixed first, then pending, then mixed.
const outcome = (r: MixRound): Outcome => {
  if (r.notMixed > 0) return 'notMixed';
  if (r.pending > 0) return 'pending';
  if (r.mixed > 0) return 'mixed';
  return r.mine.requests > 0 ? 'pending' : null;
};

const markerClass: Record<Exclude<Outcome, null>, string> = {
  mixed: 'bg-success',
  notMixed: 'bg-warning',
  pending: 'bg-primary',
};

const outcomeParts = (r: MixRound): string[] => {
  const parts: string[] = [];
  if (r.mixed > 0) parts.push(`${r.mixed} mixed`);
  if (r.notMixed > 0) parts.push(`${r.notMixed} not mixed`);
  if (r.pending > 0) parts.push(`${r.pending} pending`);
  return parts;
};

const roundTitle = (r: MixRound, now: number): string => {
  const base = `${roundTime(r.epoch, now)} round: ${plural(r.totals.requests, 'request')} in ${plural(r.groups.length, 'group')}`;
  if (r.mine.requests === 0) return base;
  const parts = outcomeParts(r);
  return `${base}. Yours: ${plural(r.mine.requests, 'request')}${parts.length ? `, ${parts.join(', ')}` : ''}`;
};

interface Props {
  // null until the first fetch lands.
  rounds: MixRound[] | null;
  // Round length, to date empty slots; 0 when unknown.
  epochSeconds: number;
}

export const MixRoundHistory = ({ rounds, epochSeconds }: Props) => {
  const now = Date.now();
  return (
    <section
      aria-labelledby="mixhistory-title"
      className="p-5 rounded-xl bg-gradient-card border border-border/50 space-y-4"
    >
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <History className="h-4 w-4 text-primary" aria-hidden="true" />
          <h3 id="mixhistory-title" className="text-sm font-semibold">
            Recent rounds
          </h3>
        </div>
        <span className="text-xs text-muted-foreground">Up to 24 hours</span>
      </div>
      {rounds === null ? (
        <p aria-busy="true" className="flex items-center gap-2 text-sm text-muted-foreground">
          <Loader2 className="h-4 w-4 motion-safe:animate-spin" aria-hidden="true" />
          Loading rounds…
        </p>
      ) : rounds.length === 0 ? (
        <div className="text-sm text-muted-foreground space-y-1" data-testid="history-empty">
          <p>No rounds recorded yet.</p>
          <p className="text-xs">
            History starts when the dashboard starts and fills in as rounds pass. It is kept in memory, so a
            restart clears it.
          </p>
        </div>
      ) : (
        <HistoryBody rounds={rounds} now={now} epochSeconds={epochSeconds} />
      )}
    </section>
  );
};

const HistoryBody = ({ rounds, now, epochSeconds }: { rounds: MixRound[]; now: number; epochSeconds: number }) => {
  const sum = (k: 'mixed' | 'notMixed' | 'pending') => rounds.reduce((n, r) => n + r[k], 0);
  const withOurs = rounds.filter((r) => r.mine.requests > 0);
  const ours = withOurs.length
    ? `Your coins: ${sum('mixed')} mixed, ${sum('notMixed')} not mixed, ${sum('pending')} pending.`
    : 'None of your coins were in these rounds.';
  const summary = `${plural(rounds.length, 'round')} since ${roundTime(rounds[0].epoch, now)}. ${ours}`;
  const recent = withOurs.slice(-RECENT_OURS).reverse();

  // Empty slots pad the left so rounds grow in from the right.
  const shown = rounds.slice(-WINDOW_ROUNDS);
  const slots: (MixRound | null)[] = [...Array<null>(WINDOW_ROUNDS - shown.length).fill(null), ...shown];
  const scale = Math.max(1, ...shown.map((r) => r.totals.requests)) * HEADROOM;
  const newest = shown[shown.length - 1];
  const end = roundTime(newest.epoch, now);
  // start labels the leftmost of the last n slots: its round, else the window start.
  const start = (n: number): string | null => {
    const first = slots[WINDOW_ROUNDS - n];
    const label = first
      ? roundTime(first.epoch, now)
      : epochSeconds > 0
        ? roundTime(newest.epoch - (n - 1) * epochSeconds, now)
        : null;
    return label === end ? null : label;
  };

  return (
    <>
      <p id="mixhistory-summary" className="text-sm text-muted-foreground" data-testid="history-summary">
        {summary}
      </p>
      <div>
        <div
          role="img"
          aria-labelledby="mixhistory-summary"
          data-testid="history-strip"
          className="grid grid-cols-[repeat(48,minmax(0,1fr))] md:grid-cols-[repeat(144,minmax(0,1fr))] gap-px h-20"
        >
          {slots.map((r, i) => {
            const visibility = i < WINDOW_ROUNDS - NARROW_ROUNDS ? 'hidden md:flex' : 'flex';
            if (!r) {
              return (
                <div key={`empty-${i}`} data-testid="history-slot-empty" className={`${visibility} h-full flex-col gap-0.5`}>
                  <div className="flex-1 flex items-end">
                    <div className="w-full h-0.5 rounded-full bg-muted-foreground/15" />
                  </div>
                  <div className="h-1 shrink-0" />
                </div>
              );
            }
            const o = outcome(r);
            const h = r.totals.requests > 0 ? Math.max(MIN_BAR, (r.totals.requests / scale) * 100) : 2;
            return (
              <div
                key={r.epoch}
                data-testid="history-bar"
                data-outcome={o ?? undefined}
                title={roundTitle(r, now)}
                className={`${visibility} h-full flex-col gap-0.5`}
              >
                <div className="flex-1 flex items-end">
                  <div
                    data-bar
                    className={`w-full rounded-t-sm ${o ? 'bg-primary/40' : 'bg-muted-foreground/25'}`}
                    style={{ height: `${h}%` }}
                  />
                </div>
                <div className={`w-full h-1 shrink-0 rounded-full ${o ? markerClass[o] : 'bg-transparent'}`} />
              </div>
            );
          })}
        </div>
        <div className="mt-1 flex justify-between gap-2 text-[11px] text-muted-foreground tabular-nums" data-testid="history-axis">
          <span className="md:hidden">{start(NARROW_ROUNDS)}</span>
          <span className="hidden md:inline">{start(WINDOW_ROUNDS)}</span>
          <span className="ml-auto">{end}</span>
        </div>
      </div>

      <ul className="flex flex-wrap gap-x-4 gap-y-1 text-[11px] text-muted-foreground" aria-label="Legend">
        <li className="flex items-center gap-1.5">
          <span className="h-2 w-3 rounded-sm bg-muted-foreground/25" aria-hidden="true" />
          Bar height: requests in the round
        </li>
        {(['mixed', 'notMixed', 'pending'] as const).map((k) => (
          <li key={k} className="flex items-center gap-1.5">
            <span className={`h-1 w-3 rounded-full ${markerClass[k]}`} aria-hidden="true" />
            {k === 'mixed' ? 'Yours mixed' : k === 'notMixed' ? 'Yours not mixed' : 'Yours pending'}
          </li>
        ))}
      </ul>

      {recent.length > 0 && (
        <div className="space-y-2">
          <h4 className="text-xs uppercase tracking-wide text-muted-foreground">Your recent rounds</h4>
          <ul className="divide-y divide-border/20" data-testid="history-ours">
            {recent.map((r) => (
              <li key={r.epoch} className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2 text-sm">
                <span className="w-24 shrink-0 tabular-nums text-foreground">{roundTime(r.epoch, now)}</span>
                <span className="flex-1 min-w-0 text-muted-foreground">
                  {plural(r.mine.requests, 'request')}, {fmtDcr(r.mine.input)} DCR
                </span>
                <span className="flex flex-wrap gap-1.5">
                  {r.mixed > 0 && (
                    <span className="px-2 py-0.5 rounded-full text-[11px] font-medium bg-success/15 text-success">
                      {r.mixed} mixed
                    </span>
                  )}
                  {r.notMixed > 0 && (
                    <span className="px-2 py-0.5 rounded-full text-[11px] font-medium bg-warning/15 text-warning">
                      {r.notMixed} not mixed
                    </span>
                  )}
                  {r.pending > 0 && (
                    <span className="px-2 py-0.5 rounded-full text-[11px] font-medium bg-primary/15 text-primary">
                      {r.pending} pending
                    </span>
                  )}
                </span>
              </li>
            ))}
          </ul>
        </div>
      )}
    </>
  );
};
