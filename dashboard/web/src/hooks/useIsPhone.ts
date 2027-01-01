// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useSyncExternalStore } from 'react';

// A touch screen whose short side is phone sized, held either way.
const PHONE = '(pointer: coarse) and (max-width: 639px), (pointer: coarse) and (max-height: 500px)';

const phoneQuery = () => (typeof window.matchMedia === 'function' ? window.matchMedia(PHONE) : null);

const subscribe = (cb: () => void) => {
  const query = phoneQuery();
  query?.addEventListener('change', cb);
  return () => query?.removeEventListener('change', cb);
};

// useIsPhone tells a phone from tablets and computers, whatever their window size.
export const useIsPhone = (): boolean => useSyncExternalStore(subscribe, () => phoneQuery()?.matches ?? false);
