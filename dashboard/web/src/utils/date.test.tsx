// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { formatDuration, timeAgo, toYMD } from './date';

const SEC = 1000;
const MIN = 60 * SEC;
const HOUR = 60 * MIN;
const DAY = 24 * HOUR;

// goZeroTime is Go's zero time.Time, which Bison Relay sends for an unset time.
const goZeroTime = () => {
  const d = new Date(0);
  d.setUTCFullYear(1);
  return d.toISOString();
};

describe('timeAgo', () => {
  let now: number;
  beforeEach(() => {
    now = Date.now();
    vi.useFakeTimers({ now });
  });
  afterEach(() => vi.useRealTimers());

  it('walks the bands and falls back to the date after a week', () => {
    expect(timeAgo(now - 30 * SEC)).toBe('just now');
    expect(timeAgo(now - 5 * MIN)).toBe('5m ago');
    expect(timeAgo(now - 3 * HOUR)).toBe('3h ago');
    expect(timeAgo(now - 6 * DAY)).toBe('6d ago');
    expect(timeAgo(now - 8 * DAY)).toBe(toYMD(now - 8 * DAY));
  });

  it('keeps days with maxDays Infinity and honours a custom maxDays', () => {
    expect(timeAgo(now - 40 * DAY, { maxDays: Infinity })).toBe('40d ago');
    expect(timeAgo(now - 2 * DAY, { maxDays: 1 })).toBe(toYMD(now - 2 * DAY));
  });

  it('is compact without "ago" and with seconds', () => {
    expect(timeAgo(now - 42 * SEC, { compact: true })).toBe('42s');
    expect(timeAgo(now - 3 * MIN, { compact: true })).toBe('3m');
    expect(timeAgo(now - 2 * HOUR, { compact: true })).toBe('2h');
    expect(timeAgo(now - 4 * DAY, { compact: true })).toBe('4d');
  });

  it('returns empty for missing, invalid or non-positive times', () => {
    expect(timeAgo(0)).toBe('-');
    expect(timeAgo(Number.NaN)).toBe('-');
    expect(timeAgo(-5)).toBe('-');
    expect(timeAgo('')).toBe('-');
    expect(timeAgo(goZeroTime())).toBe('-');
    expect(timeAgo(0, { empty: '' })).toBe('');
  });

  it('clamps a future time to now and takes Date, number and string', () => {
    expect(timeAgo(now + 10 * MIN)).toBe('just now');
    expect(timeAgo(now + 10 * MIN, { compact: true })).toBe('0s');
    expect(timeAgo(new Date(now - 5 * MIN))).toBe('5m ago');
    expect(timeAgo(new Date(now - 5 * MIN).toISOString())).toBe('5m ago');
  });
});

describe('formatDuration', () => {
  const S = SEC / 1000;
  const M = MIN / 1000;
  const H = HOUR / 1000;
  const D = DAY / 1000;

  it('renders a span in its two largest units', () => {
    expect(formatDuration(2 * D + 3 * H + 40 * M)).toBe('2d 3h');
    expect(formatDuration(7 * H + 12 * M + 30 * S)).toBe('7h 12m');
    expect(formatDuration(12 * M + 59 * S)).toBe('12m');
    expect(formatDuration(59 * S)).toBe('<1m');
  });

  it('shows seconds under an hour when asked', () => {
    expect(formatDuration(42 * S, { seconds: true })).toBe('42s');
    expect(formatDuration(3 * M + 5 * S, { seconds: true })).toBe('3m 5s');
    expect(formatDuration(2 * H + 5 * S, { seconds: true })).toBe('2h 0m');
  });

  it('counts a negative or invalid span as zero', () => {
    expect(formatDuration(-5 * M)).toBe('<1m');
    expect(formatDuration(Number.NaN, { seconds: true })).toBe('0s');
  });

  it('measures the time left until a deadline taken from the clock', () => {
    const now = Date.now();
    const deadline = now + 5 * HOUR + 30 * MIN;
    expect(formatDuration((deadline - now) / 1000)).toBe('5h 30m');
  });
});
