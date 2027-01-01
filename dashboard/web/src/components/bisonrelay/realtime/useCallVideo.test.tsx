// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { act, renderHook } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { RealtimeAudioPipeline } from './AudioPipeline';
import { setStartWithCamera } from './callIntent';
import { useCallVideo } from './useCallVideo';

const made = vi.hoisted(() => [] as { pipeline: unknown; setCamera: ReturnType<typeof vi.fn>; stop: ReturnType<typeof vi.fn>; emit: (camera: string) => void; v: { chosenSide: string | null } }[]);
vi.mock('./VideoPipeline', () => ({
  VideoPipeline: class {
    private cb: (() => void) | null = null;
    private camera = 'off';
    chosenSide: string | null = null;
    setCamera = vi.fn(async (on: boolean) => {
      this.camera = on ? 'on' : 'off';
      this.cb?.();
    });
    stop = vi.fn();
    constructor(pipeline: unknown) {
      made.push({ pipeline, setCamera: this.setCamera, stop: this.stop, v: this, emit: (c) => { this.camera = c; this.cb?.(); } });
    }
    getState = () => ({ camera: this.camera });
    onChange = (cb: () => void) => {
      this.cb = cb;
      return () => {
        this.cb = null;
      };
    };
  },
}));

const rv = 'a'.repeat(64);
const pipe = () => ({}) as RealtimeAudioPipeline;

beforeEach(() => {
  made.length = 0;
});

describe('useCallVideo', () => {
  it('has no video before the media socket exists and starts camera off for an answered call', () => {
    const { result, rerender } = renderHook(({ p }) => useCallVideo(p, rv), { initialProps: { p: null as RealtimeAudioPipeline | null } });
    expect(result.current).toBeNull();
    const p = pipe();
    rerender({ p });
    expect(made[0].pipeline).toBe(p);
    expect(made[0].setCamera).not.toHaveBeenCalled();
  });

  it('turns the camera on for a video call and keeps it on when the socket is rebuilt', () => {
    setStartWithCamera(rv, true);
    const { rerender } = renderHook(({ p }) => useCallVideo(p, rv), { initialProps: { p: pipe() } });
    expect(made[0].setCamera).toHaveBeenCalledWith(true);
    rerender({ p: pipe() });
    expect(made[0].stop).toHaveBeenCalled();
    expect(made[1].setCamera).toHaveBeenCalledWith(true);
  });

  it('keeps the back camera when the socket is rebuilt', () => {
    setStartWithCamera(rv, true);
    const { rerender } = renderHook(({ p }) => useCallVideo(p, rv), { initialProps: { p: pipe() } });
    expect(made[0].v.chosenSide).toBeNull();
    made[0].v.chosenSide = 'environment';
    rerender({ p: pipe() });
    expect(made[1].v.chosenSide).toBe('environment');
  });

  it('remembers a camera the user switched off across a rebuilt socket', () => {
    setStartWithCamera(rv, true);
    const { rerender, unmount } = renderHook(({ p }) => useCallVideo(p, rv), { initialProps: { p: pipe() } });
    act(() => made[0].emit('off'));
    rerender({ p: pipe() });
    expect(made[1].setCamera).not.toHaveBeenCalled();
    unmount();
    expect(made[1].stop).toHaveBeenCalled();
  });
});
