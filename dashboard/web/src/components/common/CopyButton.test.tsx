// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { CopyButton } from './CopyButton';

let writeText: ReturnType<typeof vi.fn>;
beforeEach(() => {
  vi.useFakeTimers();
  writeText = vi.fn(async () => {});
  Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

const click = async (name: string) => {
  await act(async () => {
    fireEvent.click(screen.getByRole('button', { name }));
  });
};

it('copies its text, says so, then reverts', async () => {
  render(<CopyButton text="txid123" label="Copy txid" />);
  expect(screen.getByText('Copy txid')).toBeTruthy();
  await click('Copy txid');
  expect(writeText).toHaveBeenCalledWith('txid123');
  expect(screen.getByText('Copied!')).toBeTruthy();
  act(() => vi.advanceTimersByTime(1500));
  expect(screen.queryByText('Copied!')).toBeNull();
  expect(screen.getByText('Copy txid')).toBeTruthy();
});

it('shows only icons when iconOnly, with the label as its name', async () => {
  render(<CopyButton text="seed words" label="Copy seed" iconOnly iconClassName="h-4 w-4" />);
  expect(screen.queryByText('Copy seed')).toBeNull();
  await click('Copy seed');
  expect(writeText).toHaveBeenCalledWith('seed words');
  expect(screen.queryByText('Copied!')).toBeNull();
  const icon = screen.getByRole('button', { name: 'Copy seed' }).querySelector('svg') as SVGElement;
  expect(icon.getAttribute('class')).toContain('h-4 w-4');
  expect(icon.getAttribute('class')).toContain('text-success');
});
