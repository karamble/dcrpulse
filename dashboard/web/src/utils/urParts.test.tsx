// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { describe, expect, it } from 'vitest';
import { addUrPart, isUrCode, urPartsHave, urPartsText } from './urParts';

describe('addUrPart', () => {
  it('completes at once on a single code and keeps it as scanned', () => {
    const c = addUrPart(null, ' UR:DCR-ACCOUNT/LPADAOCS ');
    expect(urPartsText(c)).toBe('UR:DCR-ACCOUNT/LPADAOCS');
  });

  it('collects a series in any order, ignoring repeats and repair frames', () => {
    let c = addUrPart(null, 'UR:DCR-SIGNED-TX/3-2/MIXED');
    expect(urPartsHave(c)).toBe(0);
    expect(c?.total).toBe(2);
    c = addUrPart(c, 'UR:DCR-SIGNED-TX/2-2/BBBB');
    expect(urPartsText(c)).toBeNull();
    const again = addUrPart(c, 'UR:DCR-SIGNED-TX/2-2/BBBB');
    expect(again).toBe(c);
    expect(addUrPart(c, 'UR:DCR-SIGNED-TX/4-2/MIXED')).toBe(c);
    c = addUrPart(c, 'UR:DCR-SIGNED-TX/1-2/AAAA');
    expect(urPartsHave(c)).toBe(2);
    expect(urPartsText(c)).toBe('UR:DCR-SIGNED-TX/1-2/AAAA UR:DCR-SIGNED-TX/2-2/BBBB');
  });

  it('starts over when a code of another type or series shows up', () => {
    let c = addUrPart(null, 'UR:DCR-SIGNED-TX/1-3/AAAA');
    c = addUrPart(c, 'UR:DCR-SIGNED-TX/1-2/CCCC');
    expect(c?.total).toBe(2);
    expect(urPartsHave(c)).toBe(1);
    c = addUrPart(c, 'UR:DCR-SIGNATURE/DDDD');
    expect(urPartsText(c)).toBe('UR:DCR-SIGNATURE/DDDD');
  });

  it('ignores text that is not a UR code', () => {
    const c = addUrPart(null, 'UR:DCR-SIGNED-TX/1-2/AAAA');
    for (const text of ['', 'https://example.org', 'UR:DCR-SIGNED-TX/0-2/AAAA', 'UR:DCR-SIGNED-TX/1-2/AA11', 'UR:/AAAA']) {
      expect(addUrPart(c, text)).toBe(c);
      expect(addUrPart(null, text)).toBeNull();
    }
  });
});

describe('isUrCode', () => {
  it('tells a UR code from other text', () => {
    expect(isUrCode('UR:DCR-ACCOUNT/ABCD')).toBe(true);
    expect(isUrCode('ur:x/1-3/aaaa')).toBe(true);
    expect(isUrCode('dpubZF4LSCdF7y8x8CX1mGz4DEKHGTy9Jd5jMmhJPfTqPqTc')).toBe(false);
  });
});
