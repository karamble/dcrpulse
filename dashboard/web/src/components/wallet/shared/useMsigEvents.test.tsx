import { renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { BisonrelayLiveEvent } from '../../../services/bisonrelayApi';

const listeners = new Set<(evt: BisonrelayLiveEvent) => void>();

vi.mock('../../bisonrelay/BisonrelayLiveProvider', () => ({
  useBisonrelayLive: () => ({
    addListener: (fn: (evt: BisonrelayLiveEvent) => void) => {
      listeners.add(fn);
      return () => listeners.delete(fn);
    },
  }),
}));

import { MSIG_EVENT_DEBOUNCE_MS, useMsigEvents } from './useMsigEvents';

const emit = (type: BisonrelayLiveEvent['type']) => {
  for (const fn of listeners) fn({ type, payload: {} });
};

beforeEach(() => {
  vi.useFakeTimers({ now: Date.now() });
});

afterEach(() => {
  vi.useRealTimers();
  listeners.clear();
});

describe('useMsigEvents', () => {
  it('loads once at once and once per burst of shared-wallet events', () => {
    const load = vi.fn();
    renderHook(() => useMsigEvents(load));
    expect(load).toHaveBeenCalledTimes(1);

    emit('msig');
    vi.advanceTimersByTime(MSIG_EVENT_DEBOUNCE_MS / 2);
    emit('msig-state');
    emit('msig');
    expect(load).toHaveBeenCalledTimes(1);
    vi.advanceTimersByTime(MSIG_EVENT_DEBOUNCE_MS);
    expect(load).toHaveBeenCalledTimes(2);
  });

  it('ignores events that are not about shared wallets', () => {
    const load = vi.fn();
    renderHook(() => useMsigEvents(load));
    emit('pm');
    vi.advanceTimersByTime(MSIG_EVENT_DEBOUNCE_MS * 2);
    expect(load).toHaveBeenCalledTimes(1);
  });

  it('polls only when asked to', () => {
    const polled = vi.fn();
    const quiet = vi.fn();
    renderHook(() => useMsigEvents(polled, { pollMs: 30_000 }));
    renderHook(() => useMsigEvents(quiet));
    vi.advanceTimersByTime(30_000 * 2);
    expect(polled).toHaveBeenCalledTimes(3);
    expect(quiet).toHaveBeenCalledTimes(1);
  });

  it('drops a pending reload and its listener when unmounted', () => {
    const load = vi.fn();
    const { unmount } = renderHook(() => useMsigEvents(load, { pollMs: 30_000 }));
    emit('msig');
    unmount();
    vi.advanceTimersByTime(30_000 * 2);
    expect(load).toHaveBeenCalledTimes(1);
    expect(listeners.size).toBe(0);
  });

  it('reloads at once when load changes, as a new wallet id does', () => {
    const first = vi.fn();
    const second = vi.fn();
    const { rerender } = renderHook(({ fn }) => useMsigEvents(fn), { initialProps: { fn: first } });
    rerender({ fn: second });
    expect(second).toHaveBeenCalledTimes(1);
    emit('msig');
    vi.advanceTimersByTime(MSIG_EVENT_DEBOUNCE_MS);
    expect(second).toHaveBeenCalledTimes(2);
    expect(first).toHaveBeenCalledTimes(1);
  });
});
