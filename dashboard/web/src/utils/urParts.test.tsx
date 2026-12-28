// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { describe, expect, it } from 'vitest';
import { addUrPart, isUrCode, urIsSingle, urParts, urPartsHave, urPartsText } from './urParts';

describe('addUrPart', () => {
  it('takes a single code as complete on its own and keeps it as scanned', () => {
    const c = addUrPart(null, ' UR:DCR-ACCOUNT/LPADAOCS ');
    expect(urIsSingle(c)).toBe(true);
    expect(urPartsText(c)).toBe('UR:DCR-ACCOUNT/LPADAOCS');
  });

  it('keeps every distinct frame of a series, also those above the part count', () => {
    let c = addUrPart(null, 'UR:DCR-SIGNED-TX/445-2/MIXA');
    expect(urIsSingle(c)).toBe(false);
    expect(urPartsHave(c)).toBe(1);
    c = addUrPart(c, 'UR:DCR-SIGNED-TX/2-2/BBBB');
    const again = addUrPart(c, 'UR:DCR-SIGNED-TX/2-2/BBBB');
    expect(again).toBe(c);
    expect(addUrPart(c, 'ur:dcr-signed-tx/445-2/mixa')).toBe(c);
    c = addUrPart(c, 'UR:DCR-SIGNED-TX/9-2/MIXB');
    expect(urParts(c)).toEqual(['UR:DCR-SIGNED-TX/2-2/BBBB', 'UR:DCR-SIGNED-TX/9-2/MIXB', 'UR:DCR-SIGNED-TX/445-2/MIXA']);
    expect(urPartsText(c)).toBe('UR:DCR-SIGNED-TX/2-2/BBBB UR:DCR-SIGNED-TX/9-2/MIXB UR:DCR-SIGNED-TX/445-2/MIXA');
  });

  it('starts over when a code of another type or series shows up', () => {
    let c = addUrPart(null, 'UR:DCR-SIGNED-TX/1-3/AAAA');
    c = addUrPart(c, 'UR:DCR-SIGNED-TX/1-2/CCCC');
    expect(c?.total).toBe(2);
    expect(urParts(c)).toEqual(['UR:DCR-SIGNED-TX/1-2/CCCC']);
    c = addUrPart(c, 'UR:DCR-SIGNATURE/DDDD');
    expect(urIsSingle(c)).toBe(true);
    expect(urPartsText(c)).toBe('UR:DCR-SIGNATURE/DDDD');
    c = addUrPart(c, 'UR:DCR-SIGNATURE/7-2/EEEE');
    expect(urParts(c)).toEqual(['UR:DCR-SIGNATURE/7-2/EEEE']);
  });

  it('starts over when a series took more frames than the node reads for it', () => {
    let c = null as ReturnType<typeof addUrPart>;
    // Four times the parts plus 32 frames are kept.
    for (let seq = 1; seq <= 40; seq++) c = addUrPart(c, `UR:DCR-SIGNED-TX/${seq}-2/AAAA`);
    expect(urPartsHave(c)).toBe(40);
    c = addUrPart(c, 'UR:DCR-SIGNED-TX/41-2/AAAA');
    expect(urParts(c)).toEqual(['UR:DCR-SIGNED-TX/41-2/AAAA']);
  });

  it('ignores text that is not a UR code or lies outside what the node reads', () => {
    const c = addUrPart(null, 'UR:DCR-SIGNED-TX/1-2/AAAA');
    for (const text of [
      '',
      'https://example.org',
      'UR:DCR-SIGNED-TX/0-2/AAAA',
      'UR:DCR-SIGNED-TX/1-0/AAAA',
      'UR:DCR-SIGNED-TX/1-513/AAAA',
      'UR:DCR-SIGNED-TX/4294967296-2/AAAA',
      'UR:DCR-SIGNED-TX/1-2/AA11',
      'UR:/AAAA',
    ]) {
      expect(addUrPart(c, text)).toBe(c);
      expect(addUrPart(null, text)).toBeNull();
    }
    expect(urPartsHave(addUrPart(null, 'UR:DCR-SIGNED-TX/4294967295-512/AAAA'))).toBe(1);
  });

  it('gives nothing for nothing', () => {
    expect(urParts(null)).toEqual([]);
    expect(urPartsText(null)).toBe('');
    expect(urIsSingle(null)).toBe(false);
  });
});

describe('isUrCode', () => {
  it('tells a UR code from other text', () => {
    expect(isUrCode('UR:DCR-ACCOUNT/ABCD')).toBe(true);
    expect(isUrCode('ur:x/1-3/aaaa')).toBe(true);
    expect(isUrCode('dpubZF4LSCdF7y8x8CX1mGz4DEKHGTy9Jd5jMmhJPfTqPqTc')).toBe(false);
  });
});
