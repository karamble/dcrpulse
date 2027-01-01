// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { centreCrop, createFrameFitter, sendSize } from './frameShape';

const drawImage = vi.fn();

class FakeVideoFrame {
  displayWidth: number;
  displayHeight: number;
  timestamp: number;
  constructor(canvas: HTMLCanvasElement, init: { timestamp: number }) {
    this.displayWidth = canvas.width;
    this.displayHeight = canvas.height;
    this.timestamp = init.timestamp;
  }
}

const cameraFrame = (displayWidth: number, displayHeight: number, marks: object = {}) =>
  ({ displayWidth, displayHeight, timestamp: 42, close: vi.fn(), ...marks }) as unknown as VideoFrame;

beforeEach(() => {
  drawImage.mockReset();
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue({ drawImage } as never);
  vi.stubGlobal('VideoFrame', FakeVideoFrame);
});
afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe('send size and crop', () => {
  it('keeps upright pictures upright and everything else landscape', () => {
    expect(sendSize(240, 320)).toEqual({ width: 240, height: 320 });
    expect(sendSize(720, 1280)).toEqual({ width: 240, height: 320 });
    expect(sendSize(640, 480)).toEqual({ width: 320, height: 240 });
    expect(sendSize(500, 500)).toEqual({ width: 320, height: 240 });
  });

  it('cuts the sides of a wide picture and the ends of a tall one', () => {
    expect(centreCrop(640, 360, { width: 320, height: 240 })).toEqual({ x: 80, y: 0, width: 480, height: 360 });
    expect(centreCrop(360, 640, { width: 240, height: 320 })).toEqual({ x: 0, y: 80, width: 360, height: 480 });
    expect(centreCrop(640, 480, { width: 320, height: 240 })).toEqual({ x: 0, y: 0, width: 640, height: 480 });
  });
});

describe('createFrameFitter', () => {
  it.each([[320, 240], [240, 320]])('hands a %ix%i frame on untouched', (w, h) => {
    const f = cameraFrame(w, h);
    expect(createFrameFitter().fitFrame(f)).toBe(f);
    expect(f.close).not.toHaveBeenCalled();
    expect(drawImage).not.toHaveBeenCalled();
  });

  it('redraws a frame the camera only marked as rotated, and closes it', () => {
    const f = cameraFrame(240, 320, { rotation: 90 });
    const out = createFrameFitter().fitFrame(f);
    expect(out).toMatchObject({ displayWidth: 240, displayHeight: 320, timestamp: 42 });
    expect(drawImage).toHaveBeenCalledWith(f, 0, 0, 240, 320, 0, 0, 240, 320);
    expect(f.close).toHaveBeenCalledTimes(1);
  });

  it('follows the picture when the phone is turned', () => {
    const { fitImage } = createFrameFitter();
    const video = document.createElement('video');
    expect(fitImage(video, 480, 640, 1)).toMatchObject({ displayWidth: 240, displayHeight: 320 });
    expect(fitImage(video, 1280, 720, 2)).toMatchObject({ displayWidth: 320, displayHeight: 240 });
    expect(drawImage).toHaveBeenLastCalledWith(video, 160, 0, 960, 720, 0, 0, 320, 240);
    expect(fitImage(video, 0, 0, 3)).toBeNull();
  });
});
