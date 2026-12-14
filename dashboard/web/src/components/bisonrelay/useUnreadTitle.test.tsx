// Copyright (c) 2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { renderHook } from '@testing-library/react';
import { expect, it } from 'vitest';
import { useUnreadTitle } from './useUnreadTitle';

it('puts the unread count in front of the page title and takes it away again', () => {
  document.title = 'Decred Pulse';
  const { rerender, unmount } = renderHook(({ n }) => useUnreadTitle(n), { initialProps: { n: 3 } });
  expect(document.title).toBe('(3) Decred Pulse');
  rerender({ n: 120 });
  expect(document.title).toBe('(99+) Decred Pulse');
  rerender({ n: 0 });
  expect(document.title).toBe('Decred Pulse');
  rerender({ n: 1 });
  unmount();
  expect(document.title).toBe('Decred Pulse');
});
