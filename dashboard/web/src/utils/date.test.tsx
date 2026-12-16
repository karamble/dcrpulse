// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { timeAgo, toYMD } from './date';

const SEC = 1000;
const MIN = 60 * SEC;
const HOUR = 60 * MIN;
const DAY = 24 * HOUR;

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
    expect(timeAgo('0001-01-01T00:00:00Z')).toBe('-');
    expect(timeAgo(0, { empty: '' })).toBe('');
  });

  it('clamps a future time to now and takes Date, number and string', () => {
    expect(timeAgo(now + 10 * MIN)).toBe('just now');
    expect(timeAgo(now + 10 * MIN, { compact: true })).toBe('0s');
    expect(timeAgo(new Date(now - 5 * MIN))).toBe('5m ago');
    expect(timeAgo(new Date(now - 5 * MIN).toISOString())).toBe('5m ago');
  });
});
