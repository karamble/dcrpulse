// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { LANDSCAPE, createFrameFitter } from './frameShape';
import { FrameAssembler, encodeVideo, type VideoPiece } from './mediaFrame';
import { OFF_STATE, type Facing, type VideoCall, type VideoCallState } from './videoCall';

// VideoTransport is what the video side needs from the call's media socket.
export interface VideoTransport {
  sendVideo(payload: Uint8Array): boolean;
  attachVideo(sink: ((peerID: number, piece: VideoPiece) => void) | null): void;
}

// Capture turns a camera track into upright frames of a send size at about
// fps; it returns a stop.
export type Capture = (track: MediaStreamTrack, fps: number, onFrame: (f: VideoFrame) => void) => () => void;

export const MAX_RX_WIDTH = 1920;
export const MAX_RX_HEIGHT = 1080;

const vp8ScaledDim = (dim: number, scale: number): number => {
  switch (scale) {
    case 1:
      return Math.ceil((dim * 5) / 4);
    case 2:
      return Math.ceil((dim * 5) / 3);
    case 3:
      return dim * 2;
    default:
      return dim;
  }
};

// validVP8KeyframeDims enforces RFC 6386 Section 9.1 coded and scaled dimension
// bounds on VP8 keyframes carrying the 0x9d 0x01 0x2a start code.
const validVP8KeyframeDims = (data: Uint8Array): boolean => {
  if (data.byteLength < 10 || (data[0] & 1) !== 0) return true;
  if (data[3] !== 0x9d || data[4] !== 0x01 || data[5] !== 0x2a) return true;
  const rawW = data[6] | (data[7] << 8);
  const rawH = data[8] | (data[9] << 8);
  const codedW = rawW & 0x3fff;
  const codedH = rawH & 0x3fff;
  const dispW = vp8ScaledDim(codedW, (rawW >> 14) & 0x3);
  const dispH = vp8ScaledDim(codedH, (rawH >> 14) & 0x3);
  return (
    codedW > 0 &&
    codedH > 0 &&
    codedW <= MAX_RX_WIDTH &&
    codedH <= MAX_RX_HEIGHT &&
    dispW <= MAX_RX_WIDTH &&
    dispH <= MAX_RX_HEIGHT
  );
};

const validDecodedFrameDims = (frame: VideoFrame): boolean => {
  const check = (w: number | undefined, h: number | undefined) =>
    (w === undefined || (w > 0 && w <= MAX_RX_WIDTH)) &&
    (h === undefined || (h > 0 && h <= MAX_RX_HEIGHT));
  return (
    check(frame.codedWidth, frame.codedHeight) &&
    check(frame.displayWidth, frame.displayHeight)
  );
};
const FPS = 15;
const BITRATE = 150_000;
// A keyframe every 2 s erases the smear of lost frames and lets a late joiner
// or a re-shown tile start; nothing else asks for one.
const KEYFRAME_EVERY = 30;
// A tile falls back to the avatar after this long without a picture.
const VIDEO_STALE_MS = 3000;

interface PeerVideo {
  assembler: FrameAssembler;
  decoder: VideoDecoder | null;
  waitingKey: boolean;
  visible: boolean;
  lastFrameAt: number;
  lastSeenAt: number;
  draws: Set<(f: VideoFrame) => void>;
}

// VideoPipeline sends our camera and shows everyone else's, over the same
// socket and RTDT stream as the call audio.
export class VideoPipeline implements VideoCall {
  private state: VideoCallState = OFF_STATE;
  private listeners = new Set<() => void>();
  private peers = new Map<number, PeerVideo>();
  private sweep: ReturnType<typeof setInterval> | null = null;
  private encoder: VideoEncoder | null = null;
  private encoderConfig: VideoEncoderConfig | null = null;
  private stream: MediaStream | null = null;
  private stopCapture: (() => void) | null = null;
  private cameraGen = 0;
  private frameNo = 0;
  private framesEncoded = 0;
  // chosenSide is the camera the user changed to; null leaves it to the browser.
  chosenSide: Facing | null = null;

  constructor(
    private transport: VideoTransport,
    private capture: Capture = captureTrack,
    private now: () => number = () => performance.now(),
  ) {
    transport.attachVideo((peerID, piece) => this.receive(peerID, piece));
  }

  getState(): VideoCallState {
    return this.state;
  }

  onChange(cb: () => void): () => void {
    this.listeners.add(cb);
    return () => this.listeners.delete(cb);
  }

  private set(next: Partial<VideoCallState>): void {
    this.state = { ...this.state, ...next };
    this.listeners.forEach((fn) => fn());
  }

  async setCamera(on: boolean): Promise<void> {
    const gen = ++this.cameraGen;
    this.stopSending();
    if (!on) {
      this.set({ camera: 'off', cameraError: null, localStream: null, flipping: false });
      return;
    }
    this.set({ camera: 'starting', cameraError: null, flipping: false });
    try {
      await this.openCamera(gen, this.chosenSide ? { ideal: this.chosenSide } : undefined);
    } catch (err) {
      this.cameraFailed(gen, err);
    }
  }

  async flipCamera(): Promise<void> {
    const { camera, flipping, facing } = this.state;
    if (camera !== 'on' || flipping) return;
    const gen = ++this.cameraGen;
    const other: Facing = facing === 'user' ? 'environment' : 'user';
    // Many phones cannot run two cameras, so the old one stops first.
    this.stopSending();
    this.set({ flipping: true });
    try {
      await this.openCamera(gen, { exact: other });
      if (gen === this.cameraGen) this.chosenSide = other;
    } catch {
      if (gen !== this.cameraGen) return;
      try {
        await this.openCamera(gen, { ideal: facing });
      } catch (err) {
        this.cameraFailed(gen, err);
      }
    }
  }

  // openCamera starts the camera and its encoder, and throws when either
  // fails. A newer camera action makes it clean up and do nothing.
  private async openCamera(gen: number, facingMode?: ConstrainDOMStringParameters): Promise<void> {
    const stream = await navigator.mediaDevices.getUserMedia({
      audio: false,
      video: {
        width: { ideal: LANDSCAPE.width },
        height: { ideal: LANDSCAPE.height },
        frameRate: { ideal: FPS },
        resizeMode: 'crop-and-scale',
        ...(facingMode && { facingMode }),
      } as MediaTrackConstraints,
    });
    const drop = () => stream.getTracks().forEach((t) => t.stop());
    if (gen !== this.cameraGen) return drop();
    let made: { encoder: VideoEncoder; config: VideoEncoderConfig };
    try {
      made = await this.createEncoder();
    } catch (err) {
      drop();
      throw err;
    }
    if (gen !== this.cameraGen) {
      made.encoder.close();
      return drop();
    }
    this.encoder = made.encoder;
    this.encoderConfig = made.config;
    this.stream = stream;
    this.framesEncoded = 0;
    const track = stream.getVideoTracks()[0];
    this.stopCapture = this.capture(track, FPS, (f) => this.encode(f));
    const side = track.getSettings().facingMode ?? facingMode?.exact ?? facingMode?.ideal;
    this.set({ camera: 'on', localStream: stream, flipping: false, facing: side === 'environment' ? 'environment' : 'user' });
    void this.countCameras();
  }

  // countCameras runs once access was granted: before, browsers hide cameras.
  private async countCameras(): Promise<void> {
    const devices = await navigator.mediaDevices.enumerateDevices().catch(() => []);
    const canFlip = devices.filter((d) => d.kind === 'videoinput').length > 1;
    if (canFlip !== this.state.canFlip) this.set({ canFlip });
  }

  private cameraFailed(gen: number, err: any): void {
    if (gen !== this.cameraGen) return;
    const denied = err?.name === 'NotAllowedError' || err?.name === 'SecurityError';
    this.set({
      camera: denied ? 'denied' : 'error',
      cameraError: denied ? 'Camera access was refused.' : String(err?.message ?? err),
      localStream: null,
      flipping: false,
    });
  }

  private async createEncoder(): Promise<{ encoder: VideoEncoder; config: VideoEncoderConfig }> {
    const base: VideoEncoderConfig = {
      codec: 'vp8',
      ...LANDSCAPE,
      bitrate: BITRATE,
      framerate: FPS,
      latencyMode: 'realtime',
    };
    // Two temporal layers make every other frame one no later frame refers
    // to, so losing it costs one picture rather than smear.
    const layered: VideoEncoderConfig = { ...base, scalabilityMode: 'L1T2' };
    const config = (await VideoEncoder.isConfigSupported(layered)).supported ? layered : base;
    const encoder = new VideoEncoder({
      output: (chunk, meta) => this.send(chunk, meta),
      error: (err) => this.set({ camera: 'error', cameraError: err.message }),
    });
    encoder.configure(config);
    return { encoder, config };
  }

  private encode(frame: VideoFrame): void {
    const enc = this.encoder;
    // A backed-up encoder skips frames instead of piling up delay.
    if (!enc || enc.state !== 'configured' || enc.encodeQueueSize > 2) {
      frame.close();
      return;
    }
    // A turned phone changes the picture's shape: a new size needs a keyframe.
    const { displayWidth: width, displayHeight: height } = frame;
    if (this.encoderConfig && (this.encoderConfig.width !== width || this.encoderConfig.height !== height)) {
      this.encoderConfig = { ...this.encoderConfig, width, height };
      enc.configure(this.encoderConfig);
      this.framesEncoded = 0;
    }
    enc.encode(frame, { keyFrame: this.framesEncoded % KEYFRAME_EVERY === 0 });
    this.framesEncoded++;
    frame.close();
  }

  private send(chunk: EncodedVideoChunk, meta?: EncodedVideoChunkMetadata): void {
    const data = new Uint8Array(chunk.byteLength);
    chunk.copyTo(data);
    const key = chunk.type === 'key';
    const frameNo = this.frameNo;
    this.frameNo = (this.frameNo + 1) & 0xffff;
    const pieces = encodeVideo(data, {
      key,
      droppable: !key && ((meta as { svc?: { temporalLayerId?: number } } | undefined)?.svc?.temporalLayerId ?? 0) > 0,
      frameNo,
      ts: Math.round(chunk.timestamp / 1000),
    });
    // Once a piece is refused the rest of the frame is useless.
    for (const p of pieces) if (!this.transport.sendVideo(p)) break;
  }

  private stopSending(): void {
    this.stopCapture?.();
    this.stopCapture = null;
    this.stream?.getTracks().forEach((t) => t.stop());
    this.stream = null;
    if (this.encoder && this.encoder.state !== 'closed') this.encoder.close();
    this.encoder = null;
    this.encoderConfig = null;
  }

  private peer(peerID: number): PeerVideo {
    let p = this.peers.get(peerID);
    if (!p) {
      p = {
        assembler: new FrameAssembler(),
        decoder: null,
        waitingKey: true,
        visible: true,
        lastFrameAt: 0,
        lastSeenAt: 0,
        draws: new Set(),
      };
      this.peers.set(peerID, p);
    }
    return p;
  }

  private receive(peerID: number, piece: VideoPiece): void {
    const peer = this.peer(peerID);
    if (!peer.visible) return;
    const now = this.now();
    peer.lastSeenAt = now;
    const frame = peer.assembler.push(piece, now);
    if (peer.assembler.pendingCount > 0) this.startSweep();
    if (!frame || (peer.waitingKey && !frame.key)) return;
    if (frame.key && !validVP8KeyframeDims(frame.data)) {
      this.resetDecoder(peer);
      return;
    }
    const dec = this.decoderFor(peerID, peer);
    if (!dec) return;
    peer.waitingKey = false;
    try {
      dec.decode(new EncodedVideoChunk({ type: frame.key ? 'key' : 'delta', timestamp: frame.ts * 1000, data: frame.data }));
    } catch {
      this.resetDecoder(peer);
    }
  }

  private decoderFor(peerID: number, peer: PeerVideo): VideoDecoder | null {
    if (peer.decoder && peer.decoder.state !== 'closed') return peer.decoder;
    try {
      const dec = new VideoDecoder({
        output: (f) => this.show(peerID, f),
        error: () => this.resetDecoder(peer),
      });
      dec.configure({ codec: 'vp8', optimizeForLatency: true });
      peer.decoder = dec;
      return dec;
    } catch {
      return null;
    }
  }

  // resetDecoder starts a peer over: nothing is decoded until its next keyframe.
  private resetDecoder(peer: PeerVideo): void {
    try {
      if (peer.decoder && peer.decoder.state !== 'closed') peer.decoder.close();
    } catch {
      /* already closed */
    }
    peer.decoder = null;
    peer.waitingKey = true;
  }

  private show(peerID: number, frame: VideoFrame): void {
    try {
      const peer = this.peers.get(peerID);
      if (!peer?.visible) return;
      if (!validDecodedFrameDims(frame)) {
        this.resetDecoder(peer);
        return;
      }
      peer.lastFrameAt = this.now();
      peer.draws.forEach((draw) => draw(frame));
      if (!this.state.videoPeers.includes(peerID)) this.set({ videoPeers: [...this.state.videoPeers, peerID] });
      this.startSweep();
    } finally {
      frame.close();
    }
  }

  private startSweep(): void {
    if (this.sweep) return;
    this.sweep = setInterval(() => {
      const now = this.now();
      let hasActiveResources = false;
      for (const peer of this.peers.values()) {
        peer.assembler.prune(now);
        const lastActive = Math.max(peer.lastFrameAt, peer.lastSeenAt);
        if (now - lastActive >= VIDEO_STALE_MS) {
          if (peer.assembler.pendingCount > 0) peer.assembler.reset();
          if (peer.decoder) this.resetDecoder(peer);
        }
        if (peer.decoder !== null || peer.assembler.pendingCount > 0) {
          hasActiveResources = true;
        }
      }
      const live = this.state.videoPeers.filter((id) => now - (this.peers.get(id)?.lastFrameAt ?? 0) < VIDEO_STALE_MS);
      if (live.length !== this.state.videoPeers.length) this.set({ videoPeers: live });
      if (live.length === 0 && !hasActiveResources && this.sweep) {
        clearInterval(this.sweep);
        this.sweep = null;
      }
    }, 1000);
  }

  subscribe(peerID: number, draw: (frame: VideoFrame) => void): () => void {
    const peer = this.peer(peerID);
    peer.draws.add(draw);
    return () => peer.draws.delete(draw);
  }

  setPeerVisible(peerID: number, visible: boolean): void {
    const peer = this.peer(peerID);
    if (peer.visible === visible) return;
    peer.visible = visible;
    if (!visible) {
      this.resetDecoder(peer);
      peer.assembler.reset();
      if (this.state.videoPeers.includes(peerID)) this.set({ videoPeers: this.state.videoPeers.filter((id) => id !== peerID) });
    }
  }

  // dropPeer releases a peer that left the call.
  dropPeer(peerID: number): void {
    const peer = this.peers.get(peerID);
    if (!peer) return;
    this.resetDecoder(peer);
    this.peers.delete(peerID);
    if (this.state.videoPeers.includes(peerID)) this.set({ videoPeers: this.state.videoPeers.filter((id) => id !== peerID) });
  }

  // stop ends the call's video: camera off, every decoder closed.
  stop(): void {
    this.cameraGen++;
    this.stopSending();
    this.transport.attachVideo(null);
    for (const peer of this.peers.values()) this.resetDecoder(peer);
    this.peers.clear();
    if (this.sweep) clearInterval(this.sweep);
    this.sweep = null;
    this.set(OFF_STATE);
  }
}

// captureTrack reads camera frames at about fps: through a track processor
// where the browser has one, otherwise by drawing the camera into a canvas.
export const captureTrack: Capture = (track, fps, onFrame) => {
  const interval = 1000 / fps;
  const { fitImage, fitFrame } = createFrameFitter();
  const Processor = (window as any).MediaStreamTrackProcessor;
  if (Processor) {
    const reader = new Processor({ track }).readable.getReader() as ReadableStreamDefaultReader<VideoFrame>;
    let stopped = false;
    let nextAt = 0;
    void (async () => {
      while (!stopped) {
        const { value, done } = await reader.read();
        if (done || !value) break;
        const t = value.timestamp / 1000;
        if (t >= nextAt) {
          nextAt = t + interval;
          const frame = fitFrame(value);
          if (frame) onFrame(frame);
        } else {
          value.close();
        }
      }
    })().catch(() => undefined);
    return () => {
      stopped = true;
      void reader.cancel().catch(() => undefined);
    };
  }
  const video = document.createElement('video');
  video.muted = true;
  video.playsInline = true;
  video.srcObject = new MediaStream([track]);
  void video.play().catch(() => undefined);
  const start = performance.now();
  const id = setInterval(() => {
    if (video.readyState < 2) return;
    const frame = fitImage(video, video.videoWidth, video.videoHeight, Math.round((performance.now() - start) * 1000));
    if (frame) onFrame(frame);
  }, interval);
  return () => {
    clearInterval(id);
    video.srcObject = null;
  };
};
