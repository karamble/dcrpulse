// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

export interface Size {
  width: number;
  height: number;
}

const LONG_SIDE = 320;
const SHORT_SIDE = 240;

export const LANDSCAPE: Size = { width: LONG_SIDE, height: SHORT_SIDE };
export const PORTRAIT: Size = { width: SHORT_SIDE, height: LONG_SIDE };

// sendSize is the size a camera picture is sent in: upright stays upright.
export const sendSize = (width: number, height: number): Size => (height > width ? PORTRAIT : LANDSCAPE);

// centreCrop is the largest centred part of a picture that has the shape of to.
export const centreCrop = (width: number, height: number, to: Size) => {
  const scale = Math.min(width / to.width, height / to.height);
  const w = to.width * scale;
  const h = to.height * scale;
  return { x: (width - w) / 2, y: (height - h) / 2, width: w, height: h };
};

// createFrameFitter returns functions that turn a camera picture into a frame
// of its send size. Drawing it also applies a rotation the camera only noted.
export const createFrameFitter = () => {
  const canvas = document.createElement('canvas');
  const ctx = canvas.getContext('2d');

  const fitImage = (image: CanvasImageSource, width: number, height: number, timestamp: number): VideoFrame | null => {
    if (!ctx || !(width > 0 && height > 0)) return null;
    const to = sendSize(width, height);
    if (canvas.width !== to.width || canvas.height !== to.height) {
      canvas.width = to.width;
      canvas.height = to.height;
    }
    const from = centreCrop(width, height, to);
    ctx.drawImage(image, from.x, from.y, from.width, from.height, 0, 0, to.width, to.height);
    return new VideoFrame(canvas, { timestamp });
  };

  // fitFrame takes over the frame: it comes back as it is when it already
  // fits, otherwise it is closed and a new one returned.
  const fitFrame = (frame: VideoFrame): VideoFrame | null => {
    const { displayWidth, displayHeight, timestamp } = frame;
    const { rotation = 0, flip = false } = frame as { rotation?: number; flip?: boolean };
    const to = sendSize(displayWidth, displayHeight);
    if (!rotation && !flip && displayWidth === to.width && displayHeight === to.height) return frame;
    try {
      return fitImage(frame, displayWidth, displayHeight, timestamp);
    } finally {
      frame.close();
    }
  };

  return { fitImage, fitFrame };
};
