// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { getBrNotifPrefs } from './brNotifPrefs';

beforeEach(() => {
  // jsdom here has no localStorage; a map stands in for it.
  const items = new Map<string, string>();
  vi.stubGlobal('localStorage', {
    getItem: (k: string) => items.get(k) ?? null,
    setItem: (k: string, v: string) => void items.set(k, v),
    removeItem: (k: string) => void items.delete(k),
  });
});
afterEach(() => vi.unstubAllGlobals());

it('rings for calls by default and leaves desktop notifications off', () => {
  const p = getBrNotifPrefs();
  expect(p.callRing).toBe(true);
  expect(p.callDesktop).toBe(false);
});

it('gives prefs saved before the call switches existed their defaults', () => {
  localStorage.setItem('dcrpulse.br.notif-prefs', JSON.stringify({ dms: false }));
  const p = getBrNotifPrefs();
  expect(p.dms).toBe(false);
  expect(p.callRing).toBe(true);
  expect(p.callDesktop).toBe(false);
});
