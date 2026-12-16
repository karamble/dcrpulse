// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { expect, it } from 'vitest';
import { shorten } from './text';

const hash = 'a'.repeat(8) + 'b'.repeat(48) + 'c'.repeat(8);

it('keeps head and tail around one ellipsis', () => {
  expect(shorten(hash)).toBe(`${'a'.repeat(8)}…${'c'.repeat(8)}`);
  expect(shorten(hash, 10, 6)).toBe(`${'a'.repeat(8)}bb…${'c'.repeat(6)}`);
  expect(shorten(hash, 12)).toBe(`${hash.slice(0, 12)}…${hash.slice(-12)}`);
  expect(shorten(hash, 12, 0)).toBe(`${hash.slice(0, 12)}…`);
});

it('leaves strings alone that would not get shorter', () => {
  expect(shorten('abc')).toBe('abc');
  const edge = 'x'.repeat(17);
  expect(shorten(edge)).toBe(edge);
  expect(shorten('x'.repeat(18))).toBe(`${'x'.repeat(8)}…${'x'.repeat(8)}`);
});
