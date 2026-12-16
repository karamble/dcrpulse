// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { startRinger } from './ringer';

const audios: { src: string; play: ReturnType<typeof vi.fn>; pause: ReturnType<typeof vi.fn> }[] = [];

beforeEach(() => {
  vi.useFakeTimers();
  audios.length = 0;
  vi.stubGlobal(
    'Audio',
    vi.fn(function (this: Record<string, unknown>, src: string) {
      const a = { src, play: vi.fn(() => Promise.resolve()), pause: vi.fn() };
      audios.push(a);
      return a;
    }),
  );
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('startRinger', () => {
  it('rings at once and then once per period until stopped', () => {
    const stop = startRinger('/sounds/x.mp3', 2000);
    expect(audios).toHaveLength(1);
    expect(audios[0].src).toBe('/sounds/x.mp3');
    expect(audios[0].play).toHaveBeenCalledTimes(1);

    vi.advanceTimersByTime(1999);
    expect(audios[0].play).toHaveBeenCalledTimes(1);
    vi.advanceTimersByTime(1);
    expect(audios[0].play).toHaveBeenCalledTimes(2);

    stop();
    expect(audios[0].pause).toHaveBeenCalled();
    vi.advanceTimersByTime(10000);
    expect(audios[0].play).toHaveBeenCalledTimes(2);
  });

  it('handles a blocked playback and keeps ringing', () => {
    // A blocked play() rejects; the ringer has to catch that rather than
    // leave an unhandled rejection behind on every ring.
    const caught = vi.fn();
    const stop = startRinger('/sounds/x.mp3', 1000);
    audios[0].play.mockImplementation(() => ({ catch: caught }));
    vi.advanceTimersByTime(2000);
    expect(audios[0].play).toHaveBeenCalledTimes(3);
    expect(caught).toHaveBeenCalledTimes(2);
    stop();
  });
});
