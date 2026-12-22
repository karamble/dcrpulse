// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { describe, expect, it } from 'vitest';
import {
  FrameAssembler,
  MAX_PAYLOAD,
  VIDEO_HEADER_LEN,
  encodeAudio,
  encodeVideo,
  parseMedia,
  type VideoPiece,
} from './mediaFrame';

const bytes = (n: number, seed = 1) => Uint8Array.from({ length: n }, (_, i) => (i * 7 + seed) & 0xff);
const pieces = (frame: Uint8Array, frameNo: number, key = false): VideoPiece[] =>
  encodeVideo(frame, { key, droppable: false, frameNo, ts: frameNo * 66 }).map((p) => {
    const m = parseMedia(p);
    if (m?.kind !== 'video') throw new Error('not video');
    return m;
  });

describe('media framing', () => {
  it('round-trips an audio frame', () => {
    const m = parseMedia(encodeAudio(Uint8Array.of(42, 43)));
    expect(m).toEqual({ kind: 'audio', data: Uint8Array.of(42, 43) });
  });

  it('cuts a video frame into pieces that fit one datagram and keep their meta', () => {
    const frame = bytes(3 * (MAX_PAYLOAD - VIDEO_HEADER_LEN) + 5);
    const out = encodeVideo(frame, { key: true, droppable: true, frameNo: 70000, ts: 123456 });
    expect(out).toHaveLength(4);
    for (const p of out) expect(p.byteLength).toBeLessThanOrEqual(MAX_PAYLOAD);
    const last = parseMedia(out[3]);
    expect(last).toMatchObject({ kind: 'video', key: true, droppable: true, frameNo: 70000 & 0xffff, piece: 3, pieces: 4, ts: 123456 });
    expect(last?.data.byteLength).toBe(5);
  });

  it('rejects bare Opus, other versions and broken headers', () => {
    expect(parseMedia(Uint8Array.of(0x78, 1, 2, 3))).toBeNull();
    expect(parseMedia(Uint8Array.of(0x01, 0x01, 9))).toBeNull();
    expect(parseMedia(Uint8Array.of(0x02, 0x07, 9))).toBeNull();
    const p = encodeVideo(bytes(10), { key: false, droppable: false, frameNo: 1, ts: 0 })[0];
    p[5] = 1; // piece 1 of 1 does not exist
    expect(parseMedia(p)).toBeNull();

    // Oversized KIND_VIDEO datagrams (> MAX_PAYLOAD) must be rejected.
    const oversized = new Uint8Array(MAX_PAYLOAD + 1);
    oversized[0] = 0x02;
    oversized[1] = 0x02;
    oversized[6] = 2; // pieces = 2, piece = 0
    expect(parseMedia(oversized)).toBeNull();
  });
});

describe('FrameAssembler', () => {
  it('puts a frame back together whatever order its pieces come in', () => {
    const now = Date.now();
    const frame = bytes(2500);
    const ps = pieces(frame, 5, true);
    const a = new FrameAssembler();
    expect(a.push(ps[2], now)).toBeNull();
    expect(a.push(ps[0], now)).toBeNull();
    const out = a.push(ps[1], now);
    expect(out?.key).toBe(true);
    expect(out?.data).toEqual(frame);
  });

  it('drops a frame that misses a piece for too long and moves on', () => {
    const now = Date.now();
    const a = new FrameAssembler(300);
    const lost = pieces(bytes(2500), 1);
    a.push(lost[0], now);
    a.push(lost[2], now);
    const next = pieces(bytes(500, 3), 2)[0];
    expect(a.push(next, now + 301)?.frameNo).toBe(2);
    expect(a.dropped).toBe(1);
    // A late piece of the dropped frame changes nothing.
    expect(a.push(lost[1], now + 302)).toBeNull();
  });

  it('forgets an incomplete frame that is too old even when nothing completes', () => {
    const now = Date.now();
    const a = new FrameAssembler(300);
    a.push(pieces(bytes(2500), 1)[0], now);
    expect(a.push(pieces(bytes(2500), 2)[0], now + 301)).toBeNull();
    expect(a.dropped).toBe(1);
  });

  it('gives up an older frame once a newer one is complete', () => {
    const now = Date.now();
    const a = new FrameAssembler();
    a.push(pieces(bytes(2500), 1)[0], now);
    expect(a.push(pieces(bytes(10), 2)[0], now)?.frameNo).toBe(2);
    expect(a.dropped).toBe(1);
  });

  it('follows frame numbers across their wrap and accepts a restarted peer', () => {
    const now = Date.now();
    const a = new FrameAssembler(300, 1000);
    expect(a.push(pieces(bytes(10), 65535)[0], now)?.frameNo).toBe(65535);
    expect(a.push(pieces(bytes(10), 0)[0], now + 66)?.frameNo).toBe(0);
    expect(a.push(pieces(bytes(10), 0)[0], now + 132)).toBeNull();
    a.push(pieces(bytes(10), 500)[0], now + 200);
    // A peer that reloaded counts from zero again.
    expect(a.push(pieces(bytes(10), 3, true)[0], now + 1300)?.frameNo).toBe(3);
  });

  it('caps concurrent incomplete frames per peer so partial-frame floods cannot pin unbounded memory', () => {
    const now = Date.now();
    const a = new FrameAssembler(300);
    const allPieces: VideoPiece[][] = [];
    for (let i = 0; i < 50; i++) {
      const ps = pieces(bytes(1500, i + 1), i + 1);
      allPieces.push(ps);
      expect(a.push(ps[0], now)).toBeNull();
    }
    // At least 42 oldest partial frames were evicted immediately without waiting for maxAgeMs.
    expect(a.dropped).toBeGreaterThanOrEqual(42);
    // Completing evicted frame #1 must return null, while recent frame #50 completes.
    expect(a.push(allPieces[0][1], now)).toBeNull();
    expect(a.push(allPieces[49][1], now)?.frameNo).toBe(50);
  });
});
