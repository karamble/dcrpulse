// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

// Every payload dcrpulse peers exchange on the RTDT random stream starts with
// [version][kind]. Audio is one Opus frame per packet; a video frame is cut
// into pieces that fit one UDP datagram without fragmenting on the way.
//
//   audio: | 0x02 | 0x01 | opus |
//   video: | 0x02 | 0x02 | flags | frameNo u16 | piece u8 | pieces u8 | ts u32 | data |
//
// flags: bit 0 keyframe, bit 1 droppable (no later frame refers to it).
export const MEDIA_VERSION = 0x02;
export const KIND_AUDIO = 0x01;
export const KIND_VIDEO = 0x02;
export const VIDEO_HEADER_LEN = 11;
// MAX_PAYLOAD keeps a datagram, with RTDT's own framing and encryption added,
// under the common internet path MTU.
export const MAX_PAYLOAD = 1100;
export const MAX_PENDING_FRAMES = 8;

const FLAG_KEY = 0x01;
const FLAG_DROPPABLE = 0x02;

export interface VideoMeta {
  key: boolean;
  droppable: boolean;
  frameNo: number;
  ts: number;
}

export interface VideoPiece extends VideoMeta {
  piece: number;
  pieces: number;
  data: Uint8Array;
}

export type Media = { kind: 'audio'; data: Uint8Array } | ({ kind: 'video' } & VideoPiece);

export const encodeAudio = (opus: Uint8Array): Uint8Array => {
  const out = new Uint8Array(2 + opus.byteLength);
  out[0] = MEDIA_VERSION;
  out[1] = KIND_AUDIO;
  out.set(opus, 2);
  return out;
};

// encodeVideo cuts one encoded frame into payloads of at most maxPayload bytes.
export const encodeVideo = (frame: Uint8Array, meta: VideoMeta, maxPayload = MAX_PAYLOAD): Uint8Array[] => {
  const room = maxPayload - VIDEO_HEADER_LEN;
  const pieces = Math.max(1, Math.ceil(frame.byteLength / room));
  if (pieces > 255) throw new Error(`video frame of ${frame.byteLength} bytes is too large`);
  const out: Uint8Array[] = [];
  for (let i = 0; i < pieces; i++) {
    const part = frame.subarray(i * room, (i + 1) * room);
    const buf = new Uint8Array(VIDEO_HEADER_LEN + part.byteLength);
    const dv = new DataView(buf.buffer);
    buf[0] = MEDIA_VERSION;
    buf[1] = KIND_VIDEO;
    buf[2] = (meta.key ? FLAG_KEY : 0) | (meta.droppable ? FLAG_DROPPABLE : 0);
    dv.setUint16(3, meta.frameNo & 0xffff);
    buf[5] = i;
    buf[6] = pieces;
    dv.setUint32(7, meta.ts >>> 0);
    buf.set(part, VIDEO_HEADER_LEN);
    out.push(buf);
  }
  return out;
};

// parseMedia reads a payload from a peer; anything not in this format,
// including bare Opus from an older dcrpulse, is null.
export const parseMedia = (p: Uint8Array): Media | null => {
  if (p.byteLength < 3 || p[0] !== MEDIA_VERSION) return null;
  if (p[1] === KIND_AUDIO) return { kind: 'audio', data: p.subarray(2) };
  if (p[1] !== KIND_VIDEO || p.byteLength <= VIDEO_HEADER_LEN || p.byteLength > MAX_PAYLOAD) return null;
  const dv = new DataView(p.buffer, p.byteOffset, p.byteLength);
  const piece = p[5];
  const pieces = p[6];
  if (pieces === 0 || piece >= pieces) return null;
  return {
    kind: 'video',
    key: (p[2] & FLAG_KEY) !== 0,
    droppable: (p[2] & FLAG_DROPPABLE) !== 0,
    frameNo: dv.getUint16(3),
    piece,
    pieces,
    ts: dv.getUint32(7),
    data: p.subarray(VIDEO_HEADER_LEN),
  };
};

// newer compares 16-bit frame numbers across their wrap.
const newer = (a: number, b: number): boolean => ((a - b) & 0xffff) !== 0 && ((a - b) & 0xffff) < 0x8000;

export interface VideoFrameData extends VideoMeta {
  data: Uint8Array;
}

interface Pending {
  meta: VideoMeta;
  parts: (Uint8Array | undefined)[];
  got: number;
  firstAt: number;
}

// FrameAssembler puts a peer's pieces back together. A frame is handed out
// once all its pieces are in; one still incomplete after maxAgeMs, or older
// than a frame already handed out, is dropped, so the picture moves on rather
// than waiting for what UDP lost.
export class FrameAssembler {
  private pending = new Map<number, Pending>();
  private last: number | null = null;
  private lastAt = 0;
  dropped = 0;

  // restartMs: after this long without a finished frame, any frame number
  // is accepted again, since a peer that reloaded counts from zero.
  constructor(
    private maxAgeMs = 300,
    private restartMs = 1000,
  ) {}

  get pendingCount(): number {
    return this.pending.size;
  }

  prune(now: number): void {
    for (const [no, f] of this.pending) {
      if (now - f.firstAt > this.maxAgeMs) {
        this.pending.delete(no);
        this.dropped++;
      }
    }
  }

  push(pc: VideoPiece, now: number): VideoFrameData | null {
    this.prune(now);
    if (this.last !== null && now - this.lastAt > this.restartMs) this.last = null;
    if (this.last !== null && !newer(pc.frameNo, this.last)) return null;
    let f = this.pending.get(pc.frameNo);
    if (!f) {
      while (this.pending.size >= MAX_PENDING_FRAMES) {
        const oldest = this.pending.keys().next().value;
        if (oldest === undefined) break;
        this.pending.delete(oldest);
        this.dropped++;
      }
      f = { meta: pc, parts: new Array(pc.pieces), got: 0, firstAt: now };
      this.pending.set(pc.frameNo, f);
    }
    if (pc.pieces !== f.parts.length || f.parts[pc.piece]) return null;
    f.parts[pc.piece] = pc.data;
    f.got++;
    if (f.got < f.parts.length) return null;

    this.pending.delete(pc.frameNo);
    for (const no of this.pending.keys()) {
      if (!newer(no, pc.frameNo)) {
        this.pending.delete(no);
        this.dropped++;
      }
    }
    this.last = pc.frameNo;
    this.lastAt = now;
    const size = f.parts.reduce((n, part) => n + (part?.byteLength ?? 0), 0);
    const data = new Uint8Array(size);
    let at = 0;
    for (const part of f.parts) {
      data.set(part!, at);
      at += part!.byteLength;
    }
    return { key: f.meta.key, droppable: f.meta.droppable, frameNo: pc.frameNo, ts: f.meta.ts, data };
  }

  // reset forgets every partial frame, e.g. when the peer's video was hidden.
  reset(): void {
    this.pending.clear();
    this.last = null;
  }
}
