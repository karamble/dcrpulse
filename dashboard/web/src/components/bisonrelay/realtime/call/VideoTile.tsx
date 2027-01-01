// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useEffect, useRef, useState, type ReactNode } from 'react';
import { SwitchCamera } from 'lucide-react';
import { useIsPhone } from '../../../../hooks/useIsPhone';
import { MAX_RX_HEIGHT, MAX_RX_WIDTH } from '../VideoPipeline';
import { useVideoCall, type VideoCall } from '../videoCall';

// PeerVideo paints a peer's frames onto a canvas as they are decoded. The
// canvas takes each frame's display size; CSS fits it into the tile unstretched,
// whole or, with fill, cut to cover it. backdrop blurs the picture into the
// bars beside it. fallback shows until the first frame lands.
export const PeerVideo = ({
  video,
  peerID,
  label,
  fill,
  backdrop,
  fallback,
}: {
  video: VideoCall;
  peerID: number;
  label: string;
  fill?: boolean;
  backdrop?: boolean;
  fallback?: ReactNode;
}) => {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const backdropRef = useRef<HTMLCanvasElement | null>(null);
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
      const back = backdropRef.current;
      back?.getContext('2d')?.drawImage(frame, 0, 0, back.width, back.height);
      if (first) {
        first = false;
        setReady(true);
      }
    });
  }, [video, peerID]);

  return (
    <>
      {!ready && fallback}
      {backdrop && (
        <canvas
          ref={backdropRef}
          width={32}
          height={32}
          aria-hidden
          className="absolute inset-0 h-full w-full scale-125 opacity-50 blur-xl"
        />
      )}
      <canvas
        ref={canvasRef}
        role="img"
        aria-label={label}
        className={`absolute inset-0 h-full w-full transition-opacity duration-300 ${fill ? 'object-cover' : 'object-contain'} ${
          ready ? 'opacity-100' : 'opacity-0'
        }`}
      />
    </>
  );
};

// SelfVideo is our own camera. The front camera is mirrored the way people
// expect to see themselves, the back camera shows the scene as it is.
// whole shows all of the picture instead of covering the tile with it.
export const SelfVideo = ({ video, whole, fallback }: { video: VideoCall; whole?: boolean; fallback?: ReactNode }) => {
  const { localStream: stream, facing } = useVideoCall(video);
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
        className={`absolute inset-0 h-full w-full ${whole ? 'object-contain' : 'object-cover'} ${facing === 'user' ? '-scale-x-100' : ''}`}
      />
    </>
  );
};

// FlipButton changes between the front and back camera of a phone.
export const FlipButton = ({ video }: { video: VideoCall }) => {
  const { canFlip, flipping } = useVideoCall(video);
  const phone = useIsPhone();
  if (!phone || !canFlip) return null;
  return (
    <button
      type="button"
      aria-label="Switch camera"
      title="Switch between front and back camera"
      disabled={flipping}
      onClick={() => void video.flipCamera()}
      className="absolute right-1.5 top-1.5 z-10 inline-flex h-9 w-9 items-center justify-center rounded-full bg-background/75 text-foreground backdrop-blur-sm hover:bg-background disabled:opacity-60"
    >
      <SwitchCamera className={`h-4 w-4 ${flipping ? 'animate-pulse' : ''}`} />
    </button>
  );
};
