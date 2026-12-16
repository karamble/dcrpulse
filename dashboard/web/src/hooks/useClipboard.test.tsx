// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { act, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { useClipboard } from './useClipboard';

const setClipboard = (value: unknown) =>
  Object.defineProperty(navigator, 'clipboard', { value, configurable: true });

describe('useClipboard', () => {
  let writeText: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    vi.useFakeTimers();
    writeText = vi.fn(async () => {});
    setClipboard({ writeText });
  });
  afterEach(() => {
    vi.useRealTimers();
    setClipboard(undefined);
  });

  it('writes the text and marks only its key', async () => {
    const { result } = renderHook(() => useClipboard());
    let ok = false;
    await act(async () => {
      ok = await result.current.copy('DsAddr', 'addr');
    });
    expect(ok).toBe(true);
    expect(writeText).toHaveBeenCalledWith('DsAddr');
    expect(result.current.isCopied('addr')).toBe(true);
    expect(result.current.isCopied('other')).toBe(false);
    expect(result.current.isCopied()).toBe(false);
  });

  it('clears the mark after the reset delay, restarting on each copy', async () => {
    const { result } = renderHook(() => useClipboard(1500));
    await act(async () => {
      await result.current.copy('a');
    });
    act(() => vi.advanceTimersByTime(1000));
    await act(async () => {
      await result.current.copy('b');
    });
    act(() => vi.advanceTimersByTime(1000));
    expect(result.current.isCopied()).toBe(true);
    act(() => vi.advanceTimersByTime(600));
    expect(result.current.isCopied()).toBe(false);
  });

  it('reports false and marks nothing without a clipboard or on a failed write', async () => {
    const { result } = renderHook(() => useClipboard());
    setClipboard(undefined);
    let ok = true;
    await act(async () => {
      ok = await result.current.copy('x');
    });
    expect(ok).toBe(false);
    expect(result.current.isCopied()).toBe(false);

    setClipboard({ writeText: vi.fn(async () => Promise.reject(new Error('denied'))) });
    await act(async () => {
      ok = await result.current.copy('x');
    });
    expect(ok).toBe(false);
    expect(result.current.isCopied()).toBe(false);
  });

  it('stops its timer on unmount', async () => {
    const clear = vi.spyOn(window, 'clearTimeout');
    const { result, unmount } = renderHook(() => useClipboard());
    await act(async () => {
      await result.current.copy('x');
    });
    const calls = clear.mock.calls.length;
    unmount();
    expect(clear.mock.calls.length).toBe(calls + 1);
    expect(vi.getTimerCount()).toBe(0);
  });
});
