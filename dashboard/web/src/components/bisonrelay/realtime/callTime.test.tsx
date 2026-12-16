// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { describe, expect, it } from 'vitest';
import { callTime } from './callTime';

const hm = (d: Date) => `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;

describe('callTime', () => {
  it('shows only the clock time for a call from today', () => {
    const now = Date.now();
    expect(callTime(now, now)).toBe(hm(new Date(now)));
  });

  it('adds the date for a call from an earlier day', () => {
    const now = Date.now();
    const earlier = now - 2 * 24 * 3600 * 1000;
    const out = callTime(earlier, now);
    expect(out.endsWith(` ${hm(new Date(earlier))}`)).toBe(true);
    expect(out.length).toBeGreaterThan(hm(new Date(earlier)).length + 1);
  });
});
