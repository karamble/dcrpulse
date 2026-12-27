// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useEffect, useRef, useState } from 'react';
import { Camera, X } from 'lucide-react';
import { scanQrFrame } from '../../services/api';
import { blobToB64 } from '../../utils/base64';
import { addUrPart, urPartsHave, urPartsText, type UrCollection } from '../../utils/urParts';

// Pause between two frames sent for reading.
const SCAN_INTERVAL_MS = 250;
// Longest side of a frame sent for reading; larger camera pictures are scaled.
const MAX_FRAME_SIDE = 1024;

// canScanQr reports whether the page may open the camera: browsers allow it
// on HTTPS and localhost only.
export const canScanQr = (): boolean =>
  typeof window !== 'undefined' && window.isSecureContext && !!navigator.mediaDevices?.getUserMedia;

const grabFrame = (video: HTMLVideoElement, canvas: HTMLCanvasElement): Promise<Blob | null> => {
  const scale = Math.min(1, MAX_FRAME_SIDE / Math.max(video.videoWidth, video.videoHeight));
  canvas.width = Math.round(video.videoWidth * scale);
  canvas.height = Math.round(video.videoHeight * scale);
  const ctx = canvas.getContext('2d');
  if (!ctx) return Promise.resolve(null);
  ctx.drawImage(video, 0, 0, canvas.width, canvas.height);
  return new Promise((resolve) => canvas.toBlob(resolve, 'image/jpeg', 0.8));
};

interface ScannerViewProps {
  onResult: (text: string) => void;
  onClose: () => void;
}

// ScannerView shows the camera picture and reads UR codes from it until one
// code, or every part of a series, was seen.
const ScannerView = ({ onResult, onClose }: ScannerViewProps) => {
  const videoRef = useRef<HTMLVideoElement>(null);
  const [progress, setProgress] = useState<{ have: number; total: number } | null>(null);
  const [error, setError] = useState<string | null>(null);
  const onResultRef = useRef(onResult);
  onResultRef.current = onResult;

  useEffect(() => {
    let alive = true;
    let stream: MediaStream | null = null;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let collected: UrCollection | null = null;
    const canvas = document.createElement('canvas');

    const tick = async () => {
      const video = videoRef.current;
      try {
        if (video && video.videoWidth > 0) {
          const blob = await grabFrame(video, canvas);
          const text = blob ? await scanQrFrame(await blobToB64(blob)) : '';
          if (!alive) return;
          if (text) {
            collected = addUrPart(collected, text);
            if (collected) setProgress({ have: urPartsHave(collected), total: collected.total });
            const done = urPartsText(collected);
            if (done) {
              onResultRef.current(done);
              return;
            }
          }
        }
      } catch {
        // A frame that could not be sent or read is skipped; the next one follows.
      }
      if (alive) timer = setTimeout(tick, SCAN_INTERVAL_MS);
    };

    navigator.mediaDevices
      .getUserMedia({ video: { facingMode: 'environment', width: { ideal: 1280 } }, audio: false })
      .then((s) => {
        if (!alive) {
          s.getTracks().forEach((t) => t.stop());
          return;
        }
        stream = s;
        const video = videoRef.current;
        if (video) {
          video.srcObject = s;
          void video.play()?.catch(() => {});
        }
        timer = setTimeout(tick, SCAN_INTERVAL_MS);
      })
      .catch(() => {
        if (alive) setError('The camera could not be opened. Allow camera access for this page, or use the file instead.');
      });

    return () => {
      alive = false;
      if (timer) clearTimeout(timer);
      stream?.getTracks().forEach((t) => t.stop());
    };
  }, []);

  return (
    <div className="mt-3 p-3 rounded-lg bg-background border border-border space-y-2">
      <div className="flex items-center justify-between gap-2">
        <span className="text-sm text-muted-foreground">
          {progress && progress.total > 1
            ? `Read ${progress.have} of ${progress.total} parts - keep the code in view`
            : 'Hold the QR code of the device in front of the camera'}
        </span>
        <button
          type="button"
          onClick={onClose}
          aria-label="Stop scanning"
          className="p-1.5 rounded-lg border border-border text-muted-foreground hover:text-foreground transition-colors shrink-0"
        >
          <X className="h-4 w-4" />
        </button>
      </div>
      {error ? (
        <p className="text-sm text-destructive">{error}</p>
      ) : (
        <video ref={videoRef} muted playsInline className="w-full max-w-md mx-auto rounded-lg bg-black" />
      )}
    </div>
  );
};

interface QrScannerProps {
  // onResult gets one UR code, or the parts of a series separated by spaces.
  onResult: (text: string) => void;
  label?: string;
  disabled?: boolean;
}

// QrScanner reads the QR codes of an air-gapped device with the camera of
// this computer. It renders nothing where the browser gives no camera access.
export const QrScanner = ({ onResult, label = 'Scan with the camera', disabled }: QrScannerProps) => {
  const [open, setOpen] = useState(false);
  if (!canScanQr()) return null;
  return (
    <div>
      {!open && (
        <button
          type="button"
          disabled={disabled}
          onClick={() => setOpen(true)}
          className="px-4 py-2 rounded-lg border border-border/50 hover:border-primary/50 hover:bg-muted/10 transition inline-flex items-center gap-2 text-sm disabled:opacity-50"
        >
          <Camera className="h-4 w-4" />
          {label}
        </button>
      )}
      {open && (
        <ScannerView
          onClose={() => setOpen(false)}
          onResult={(text) => {
            setOpen(false);
            onResult(text);
          }}
        />
      )}
    </div>
  );
};
