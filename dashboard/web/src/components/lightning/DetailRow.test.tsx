// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { DetailRow } from './DetailRow';

let writeText: ReturnType<typeof vi.fn>;
beforeEach(() => {
  writeText = vi.fn(async () => {});
  Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
});
afterEach(cleanup);

it('shows label and value, with no copy button unless asked', () => {
  render(<DetailRow label="Status" value="SETTLED" />);
  expect(screen.getByText('Status')).toBeTruthy();
  expect(screen.getByText('SETTLED')).toBeTruthy();
  expect(screen.queryByRole('button')).toBeNull();
});

it('copies the full value while showing a shortened one', async () => {
  render(<DetailRow label="Hash" value="ab12…ef90" copyValue="ab12cd34ef90" mono />);
  expect(screen.getByText('ab12…ef90').className).toContain('font-mono');
  await act(async () => {
    fireEvent.click(screen.getByRole('button'));
  });
  expect(writeText).toHaveBeenCalledWith('ab12cd34ef90');
});
