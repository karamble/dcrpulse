// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, render } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { encodeVideo, parseMedia, type VideoPiece } from './mediaFrame';
import { VideoPipeline, captureTrack, type VideoTransport } from './VideoPipeline';
import { PeerVideo } from './call/VideoTile';

class FakeDecoder {
  static instances: FakeDecoder[] = [];
  state = 'unconfigured';
  configure = vi.fn(() => {
    this.state = 'configured';
  });
  decode = vi.fn();
  close = vi.fn(() => {
    this.state = 'closed';
  });
  constructor(readonly init: { output: (f: unknown) => void; error: (e: unknown) => void }) {
    FakeDecoder.instances.push(this);
  }
}
class FakeEncoder {
  static instances: FakeEncoder[] = [];
  static supported = true;
  static isConfigSupported = vi.fn(async (config: unknown) => ({ supported: FakeEncoder.supported, config }));
  state = 'configured';
  encodeQueueSize = 0;
  configure = vi.fn();
  encode = vi.fn();
  close = vi.fn(() => {
    this.state = 'closed';
  });
  constructor(readonly init: { output: (c: unknown, m?: unknown) => void; error: (e: Error) => void }) {
    FakeEncoder.instances.push(this);
  }
}
class FakeChunk {
  constructor(readonly init: { type: string; data: Uint8Array }) {}
}

const last = <T,>(xs: T[]) => xs[xs.length - 1];
const frame = (displayWidth = 320, displayHeight = 240) => ({ close: vi.fn(), timestamp: 0, displayWidth, displayHeight });
const piece = (frameNo: number, key: boolean): VideoPiece => {
  const m = parseMedia(encodeVideo(Uint8Array.of(1, 2, 3), { key, droppable: false, frameNo, ts: frameNo })[0]);
  if (m?.kind !== 'video') throw new Error('not video');
  return m;
};

let sink: ((peerID: number, p: VideoPiece) => void) | null = null;
let transport: VideoTransport & { sendVideo: ReturnType<typeof vi.fn> };
let onFrame: ((f: unknown) => void) | null = null;
const stopCapture = vi.fn();
const capture = vi.fn((_t: unknown, _fps: number, fn: (f: unknown) => void) => {
  onFrame = fn;
  return stopCapture;
});
const track = { stop: vi.fn(), getSettings: () => ({}) };
const gum = vi.fn();
const enumerateDevices = vi.fn();
const cameras = (n: number) => [{ kind: 'audioinput' }, ...Array.from({ length: n }, () => ({ kind: 'videoinput' }))];
let t = 0;

const make = () => new VideoPipeline(transport, capture as never, () => t);

beforeEach(() => {
  t = Date.now();
  FakeDecoder.instances = [];
  FakeEncoder.instances = [];
  FakeEncoder.supported = true;
  sink = null;
  onFrame = null;
  stopCapture.mockReset();
  capture.mockClear();
  track.stop.mockReset();
  transport = {
    sendVideo: vi.fn(() => true),
    attachVideo: vi.fn((fn) => {
      sink = fn;
    }),
  };
  gum.mockReset().mockResolvedValue({ getTracks: () => [track], getVideoTracks: () => [track] });
  enumerateDevices.mockReset().mockResolvedValue(cameras(1));
  vi.stubGlobal('VideoDecoder', FakeDecoder);
  vi.stubGlobal('VideoEncoder', FakeEncoder);
  vi.stubGlobal('EncodedVideoChunk', FakeChunk);
  vi.stubGlobal('navigator', { mediaDevices: { getUserMedia: gum, enumerateDevices } });
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('receiving video', () => {
  it('decodes nothing before a keyframe, then paints the peer and lists them as on video', () => {
    const v = make();
    sink!(7, piece(1, false));
    expect(FakeDecoder.instances).toHaveLength(0);
    sink!(7, piece(2, true));
    sink!(7, piece(3, false));
    const dec = last(FakeDecoder.instances);
    expect(dec.decode.mock.calls.map((c) => (c[0] as FakeChunk).init.type)).toEqual(['key', 'delta']);

    const draw = vi.fn();
    v.subscribe(7, draw);
    const f = frame();
    dec.init.output(f);
    expect(draw).toHaveBeenCalledWith(f);
    expect(f.close).toHaveBeenCalled();
    expect(v.getState().videoPeers).toEqual([7]);
  });

  it('starts a peer over after a decoder error', () => {
    make();
    sink!(7, piece(1, true));
    last(FakeDecoder.instances).init.error(new Error('corrupt'));
    sink!(7, piece(2, false));
    expect(FakeDecoder.instances).toHaveLength(1);
    sink!(7, piece(3, true));
    expect(FakeDecoder.instances).toHaveLength(2);
    expect(last(FakeDecoder.instances).decode).toHaveBeenCalledTimes(1);
  });

  it('decodes nobody hidden, and brings them back with their next keyframe', () => {
    const v = make();
    v.setPeerVisible(7, false);
    sink!(7, piece(1, true));
    expect(FakeDecoder.instances).toHaveLength(0);
    v.setPeerVisible(7, true);
    sink!(7, piece(2, false));
    expect(FakeDecoder.instances).toHaveLength(0);
    sink!(7, piece(3, true));
    expect(last(FakeDecoder.instances).decode).toHaveBeenCalledTimes(1);
  });

  it('takes a peer off video a few seconds after their last picture', () => {
    vi.useFakeTimers();
    const v = make();
    sink!(7, piece(1, true));
    last(FakeDecoder.instances).init.output(frame());
    t += 2500;
    vi.advanceTimersByTime(1000);
    expect(v.getState().videoPeers).toEqual([7]);
    t += 600;
    vi.advanceTimersByTime(1000);
    expect(v.getState().videoPeers).toEqual([]);
    expect(FakeDecoder.instances[0].close).toHaveBeenCalled();
  });

  it('rejects oversized VP8 keyframes and oversized decoded VideoFrames and clamps PeerVideo canvas', () => {
    const vp8Keyframe = (w: number, h: number, scaleW = 0, scaleH = 0): Uint8Array => {
      const rawW = (w & 0x3fff) | ((scaleW & 0x3) << 14);
      const rawH = (h & 0x3fff) | ((scaleH & 0x3) << 14);
      return Uint8Array.of(
        0x10, 0x00, 0x00, // keyframe bit 0 == 0
        0x9d, 0x01, 0x2a, // RFC 6386 VP8 start code
        rawW & 0xff, (rawW >> 8) & 0xff,
        rawH & 0xff, (rawH >> 8) & 0xff,
        0x00, 0x00,
      );
    };
    const vp8Piece = (frameNo: number, data: Uint8Array): VideoPiece => {
      const m = parseMedia(encodeVideo(data, { key: true, droppable: false, frameNo, ts: frameNo })[0]);
      if (m?.kind !== 'video') throw new Error('not video');
      return m;
    };

    const v = make();
    const draw = vi.fn();
    v.subscribe(9, draw);

    // 1. 16383x16383 VP8 keyframe must be rejected before VideoDecoder.decode.
    sink!(9, vp8Piece(1, vp8Keyframe(16383, 16383)));
    expect(FakeDecoder.instances.reduce((n, d) => n + d.decode.mock.calls.length, 0)).toBe(0);

    // 2. 1200x900 with 2x VP8 scale (2400x1800 > 1920x1080) must also be rejected.
    sink!(9, vp8Piece(2, vp8Keyframe(1200, 900, 3, 3)));
    expect(FakeDecoder.instances.reduce((n, d) => n + d.decode.mock.calls.length, 0)).toBe(0);

    // 3. Valid 320x240 VP8 keyframe decodes normally.
    sink!(9, vp8Piece(3, vp8Keyframe(320, 240)));
    const dec = last(FakeDecoder.instances);
    expect(dec.decode).toHaveBeenCalledTimes(1);

    // 4. Oversized decoded VideoFrame emitted by VideoDecoder is closed without drawing.
    const hugeFrame = {
      codedWidth: 16383,
      codedHeight: 16383,
      displayWidth: 16383,
      displayHeight: 16383,
      close: vi.fn(),
    };
    dec.init.output(hugeFrame);
    expect(hugeFrame.close).toHaveBeenCalled();
    expect(draw).not.toHaveBeenCalled();

    // 5. Defense-in-depth: PeerVideo clamps canvas backing dimensions to <= 1920x1080.
    let directDraw: ((f: any) => void) | null = null;
    const fakeCall = {
      getState: () => v.getState(),
      onChange: () => () => {},
      setCamera: async () => {},
      setPeerVisible: () => {},
      subscribe: (_id: number, fn: (f: any) => void) => {
        directDraw = fn;
        return () => {};
      },
    };
    const { container } = render(<PeerVideo video={fakeCall as any} peerID={9} label="peer-9" />);
    const canvas = container.querySelector('canvas')!;
    vi.spyOn(canvas, 'getContext').mockReturnValue({ drawImage: vi.fn() } as any);
    directDraw!({ displayWidth: 16383, displayHeight: 16383 });
    expect(canvas.width).toBeLessThanOrEqual(1920);
    expect(canvas.height).toBeLessThanOrEqual(1080);
  });
});

describe('sending video', () => {
  it('sends the camera at 15 fps with a keyframe every 30 frames, cut into pieces', async () => {
    const v = make();
    await v.setCamera(true);
    expect(v.getState().camera).toBe('on');
    expect(capture).toHaveBeenCalledWith(track, 15, expect.any(Function));
    const enc = last(FakeEncoder.instances);
    expect(enc.configure).toHaveBeenCalledWith(expect.objectContaining({ codec: 'vp8', bitrate: 150_000, scalabilityMode: 'L1T2' }));

    for (let i = 0; i < 31; i++) onFrame!(frame());
    const keys = enc.encode.mock.calls.map((c) => (c[1] as { keyFrame: boolean }).keyFrame);
    expect(keys[0]).toBe(true);
    expect(keys.slice(1, 30).every((k) => !k)).toBe(true);
    expect(keys[30]).toBe(true);

    const chunk = (type: string, n: number) => ({ type, byteLength: n, timestamp: 66_000, copyTo: (d: Uint8Array) => d.fill(5) });
    enc.init.output(chunk('key', 2000));
    expect(transport.sendVideo).toHaveBeenCalledTimes(2);
    expect(parseMedia(transport.sendVideo.mock.calls[0][0])).toMatchObject({ kind: 'video', key: true, frameNo: 0, pieces: 2 });
    enc.init.output(chunk('delta', 300), { svc: { temporalLayerId: 1 } });
    expect(parseMedia(last(transport.sendVideo.mock.calls)[0])).toMatchObject({ key: false, droppable: true, frameNo: 1 });
  });

  it('stops sending a frame once the budget refuses a piece of it', async () => {
    const v = make();
    await v.setCamera(true);
    transport.sendVideo.mockReturnValue(false);
    last(FakeEncoder.instances).init.output({ type: 'key', byteLength: 3000, timestamp: 0, copyTo: () => undefined });
    expect(transport.sendVideo).toHaveBeenCalledTimes(1);
  });

  it('skips frames while the encoder is backed up', async () => {
    const v = make();
    await v.setCamera(true);
    const enc = last(FakeEncoder.instances);
    enc.encodeQueueSize = 3;
    const f = frame();
    onFrame!(f);
    expect(enc.encode).not.toHaveBeenCalled();
    expect(f.close).toHaveBeenCalled();
  });

  it('sends a turned phone in its new shape, starting with a keyframe', async () => {
    const v = make();
    await v.setCamera(true);
    const enc = last(FakeEncoder.instances);
    const size = () => last(enc.configure.mock.calls)[0];
    const wasKey = () => (last(enc.encode.mock.calls)[1] as { keyFrame: boolean }).keyFrame;
    onFrame!(frame());
    onFrame!(frame());
    expect(enc.configure).toHaveBeenCalledTimes(1);
    expect(size()).toMatchObject({ width: 320, height: 240 });

    onFrame!(frame(240, 320));
    expect(size()).toMatchObject({ codec: 'vp8', width: 240, height: 320, bitrate: 150_000, scalabilityMode: 'L1T2' });
    expect(wasKey()).toBe(true);
    onFrame!(frame(240, 320));
    expect(enc.configure).toHaveBeenCalledTimes(2);
    expect(wasKey()).toBe(false);

    // A backed-up encoder is left alone; the turn is picked up afterwards.
    enc.encodeQueueSize = 3;
    onFrame!(frame());
    expect(enc.configure).toHaveBeenCalledTimes(2);
    enc.encodeQueueSize = 0;
    onFrame!(frame());
    expect(size()).toMatchObject({ width: 320, height: 240 });
    expect(wasKey()).toBe(true);
  });

  it('encodes without layers where the browser has none', async () => {
    FakeEncoder.supported = false;
    await make().setCamera(true);
    expect(last(FakeEncoder.instances).configure.mock.calls[0][0]).not.toHaveProperty('scalabilityMode');
  });

  it('turns the camera off completely', async () => {
    const v = make();
    await v.setCamera(true);
    const enc = last(FakeEncoder.instances);
    await v.setCamera(false);
    expect(stopCapture).toHaveBeenCalled();
    expect(track.stop).toHaveBeenCalled();
    expect(enc.close).toHaveBeenCalled();
    expect(v.getState()).toMatchObject({ camera: 'off', localStream: null });
  });

  it('says so when the camera is refused', async () => {
    gum.mockRejectedValue(Object.assign(new Error('no'), { name: 'NotAllowedError' }));
    const v = make();
    await v.setCamera(true);
    expect(v.getState()).toMatchObject({ camera: 'denied', cameraError: 'Camera access was refused.' });
    expect(FakeEncoder.instances).toHaveLength(0);
  });
});

describe('switching between front and back camera', () => {
  const streamFrom = (facingMode?: string) => {
    const tr = { stop: vi.fn(), getSettings: () => ({ facingMode }) };
    return { tr, getTracks: () => [tr], getVideoTracks: () => [tr] };
  };
  const asked = () => (last(gum.mock.calls)[0] as { video: MediaTrackConstraints }).video.facingMode;

  it('leaves the first camera to the browser and offers a switch only with a second one', async () => {
    const v = make();
    await v.setCamera(true);
    expect(asked()).toBeUndefined();
    await vi.waitFor(() => expect(enumerateDevices).toHaveBeenCalled());
    expect(v.getState()).toMatchObject({ canFlip: false, facing: 'user' });

    enumerateDevices.mockResolvedValue(cameras(2));
    await v.setCamera(false);
    await v.setCamera(true);
    await vi.waitFor(() => expect(v.getState().canFlip).toBe(true));
  });

  it('stops the running camera, then opens the other side without leaving the call stage', async () => {
    const front = streamFrom('user');
    const back = streamFrom('environment');
    gum.mockResolvedValueOnce(front);
    const v = make();
    await v.setCamera(true);
    const seen: string[] = [];
    v.onChange(() => seen.push(`${v.getState().camera} ${v.getState().flipping}`));
    gum.mockImplementationOnce(async () => {
      expect(front.tr.stop).toHaveBeenCalled();
      return back;
    });
    await v.flipCamera();
    expect(asked()).toEqual({ exact: 'environment' });
    expect(v.getState()).toMatchObject({ camera: 'on', facing: 'environment', flipping: false, localStream: back });
    expect(seen.slice(0, 2)).toEqual(['on true', 'on false']);
    onFrame!(frame());
    expect(last(FakeEncoder.instances).encode.mock.calls[0][1]).toEqual({ keyFrame: true });

    // Off and on again keeps the chosen side, and another switch goes back.
    await v.setCamera(false);
    await v.setCamera(true);
    expect(asked()).toEqual({ ideal: 'environment' });
    await v.flipCamera();
    expect(asked()).toEqual({ exact: 'user' });
    expect(v.getState().facing).toBe('user');
  });

  it('goes back to the previous camera when the other one does not start', async () => {
    const v = make();
    await v.setCamera(true);
    const again = streamFrom('user');
    gum.mockRejectedValueOnce(new Error('in use')).mockResolvedValueOnce(again);
    await v.flipCamera();
    expect(asked()).toEqual({ ideal: 'user' });
    expect(v.getState()).toMatchObject({ camera: 'on', facing: 'user', flipping: false, localStream: again });
    expect(v.chosenSide).toBeNull();

    gum.mockRejectedValue(new Error('gone'));
    await v.flipCamera();
    expect(v.getState()).toMatchObject({ camera: 'error', cameraError: 'gone', flipping: false, localStream: null });
  });

  it('lets switching the camera off win over a switch still under way', async () => {
    const v = make();
    await v.setCamera(true);
    const late = streamFrom('environment');
    let arrive: (s: unknown) => void = () => undefined;
    gum.mockReturnValueOnce(new Promise((r) => { arrive = r; }));
    const flip = v.flipCamera();
    await v.flipCamera();
    expect(gum).toHaveBeenCalledTimes(2);
    await v.setCamera(false);
    arrive(late);
    await flip;
    expect(late.tr.stop).toHaveBeenCalled();
    expect(v.getState()).toMatchObject({ camera: 'off', flipping: false, localStream: null });
    expect(v.chosenSide).toBeNull();
  });
});

describe('reading the camera', () => {
  const drawImage = vi.fn();
  class FakeVideoFrame {
    displayWidth: number;
    displayHeight: number;
    constructor(canvas: HTMLCanvasElement) {
      this.displayWidth = canvas.width;
      this.displayHeight = canvas.height;
    }
  }
  beforeEach(() => {
    drawImage.mockReset();
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue({ drawImage } as never);
    vi.stubGlobal('VideoFrame', FakeVideoFrame);
  });
  afterEach(() => vi.restoreAllMocks());

  it('turns frames of a track processor upright before they are sent', async () => {
    const frames = [
      { ...frame(240, 320), rotation: 90 },
      { ...frame(), timestamp: 100_000 },
    ];
    vi.stubGlobal('MediaStreamTrackProcessor', class {
      readable = {
        getReader: () => ({
          read: async () => (frames.length ? { value: frames.shift(), done: false } : { done: true }),
          cancel: async () => undefined,
        }),
      };
    });
    const [rotated, plain] = frames;
    const got: unknown[] = [];
    captureTrack({} as MediaStreamTrack, 15, (f) => got.push(f));
    await vi.waitFor(() => expect(got).toHaveLength(2));
    expect(got[0]).toMatchObject({ displayWidth: 240, displayHeight: 320 });
    expect(got[0]).not.toBe(rotated);
    expect(rotated.close).toHaveBeenCalled();
    expect(got[1]).toBe(plain);
  });

  it('draws an upright video element without stretching it', () => {
    vi.useFakeTimers();
    vi.stubGlobal('MediaStream', class {});
    vi.spyOn(HTMLMediaElement.prototype, 'play').mockResolvedValue(undefined);
    vi.spyOn(HTMLMediaElement.prototype, 'readyState', 'get').mockReturnValue(4);
    vi.spyOn(HTMLVideoElement.prototype, 'videoWidth', 'get').mockReturnValue(480);
    vi.spyOn(HTMLVideoElement.prototype, 'videoHeight', 'get').mockReturnValue(640);
    Object.defineProperty(HTMLMediaElement.prototype, 'srcObject', { configurable: true, writable: true, value: null });
    const got: unknown[] = [];
    const stop = captureTrack({} as MediaStreamTrack, 15, (f) => got.push(f));
    vi.advanceTimersByTime(70);
    stop();
    expect(got).toHaveLength(1);
    expect(got[0]).toMatchObject({ displayWidth: 240, displayHeight: 320 });
    expect(drawImage).toHaveBeenCalledWith(expect.anything(), 0, 0, 480, 640, 0, 0, 240, 320);
  });
});
