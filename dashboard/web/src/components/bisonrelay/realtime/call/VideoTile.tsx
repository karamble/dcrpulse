// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useEffect, useRef, useState, type ReactNode } from 'react';
import { MAX_RX_HEIGHT, MAX_RX_WIDTH } from '../VideoPipeline';
import type { VideoCall } from '../videoCall';

// PeerVideo paints a peer's frames onto a canvas as they are decoded. The
// canvas takes each frame's display size; CSS fits it into the tile unstretched.
// fallback shows until the first frame lands.
export const PeerVideo = ({
  video,
  peerID,
  label,
  fallback,
}: {
  video: VideoCall;
  peerID: number;
  label: string;
  fallback?: ReactNode;
}) => {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const [ready, setReady] = useState(false);

  useEffect(() => {
    setReady(false);
    let ctx: CanvasRenderingContext2D | null = null;
    let first = true;
    // The frame is closed once draw returns, so it is painted right here.
    return video.subscribe(peerID, (frame) => {
      const canvas = canvasRef.current;
      if (!canvas) return;
      if (!(frame.displayWidth > 0 && frame.displayHeight > 0)) return;
      const w = Math.min(frame.displayWidth, MAX_RX_WIDTH);
      const h = Math.min(frame.displayHeight, MAX_RX_HEIGHT);
      if (canvas.width !== w || canvas.height !== h) {
        canvas.width = w;
        canvas.height = h;
      }
      if (!ctx) ctx = canvas.getContext('2d');
      ctx?.drawImage(frame, 0, 0, w, h);
      if (first) {
        first = false;
        setReady(true);
      }
    });
  }, [video, peerID]);

  return (
    <>
      {!ready && fallback}
      <canvas
        ref={canvasRef}
        role="img"
        aria-label={label}
        className={`absolute inset-0 h-full w-full object-contain transition-opacity duration-300 ${
          ready ? 'opacity-100' : 'opacity-0'
        }`}
      />
    </>
  );
};

// SelfVideo is our own camera, mirrored the way people expect to see themselves.
export const SelfVideo = ({ stream, fallback }: { stream: MediaStream | null; fallback?: ReactNode }) => {
  const ref = useRef<HTMLVideoElement | null>(null);

  useEffect(() => {
    const el = ref.current;
    if (el && el.srcObject !== stream) el.srcObject = stream;
  }, [stream]);

  return (
    <>
      {!stream && fallback}
      <video
        ref={ref}
        muted
        autoPlay
        playsInline
        aria-label="Your camera"
        className="absolute inset-0 h-full w-full -scale-x-100 object-cover"
      />
    </>
  );
};
