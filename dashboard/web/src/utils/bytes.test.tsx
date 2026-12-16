// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { expect, it } from 'vitest';
import { formatBytes } from './bytes';

it('prints bytes, then binary units with one decimal below 10', () => {
  expect(formatBytes(512)).toBe('512 B');
  expect(formatBytes(1023)).toBe('1023 B');
  expect(formatBytes(1024)).toBe('1.0 KiB');
  expect(formatBytes(1536)).toBe('1.5 KiB');
  expect(formatBytes(150 * 1024)).toBe('150 KiB');
  expect(formatBytes(3 * 1024 * 1024)).toBe('3.0 MiB');
});

it('prints 0 B for zero, negative or invalid sizes', () => {
  expect(formatBytes(0)).toBe('0 B');
  expect(formatBytes(-1)).toBe('0 B');
  expect(formatBytes(Number.NaN)).toBe('0 B');
});
