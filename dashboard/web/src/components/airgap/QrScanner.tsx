// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useEffect, useRef, useState } from 'react';
import { Camera } from 'lucide-react';
import { checkUrProgress, scanQrFrame } from '../../services/api';
import { blobToB64 } from '../../utils/base64';
import { addUrPart, isUrCode, urIsSingle, urParts, urPartsText, type UrCollection } from '../../utils/urParts';
import { Alert } from '../common/Alert';

// Pause between two frames sent for reading.
const SCAN_INTERVAL_MS = 250;
// Longest side of a frame sent for reading; larger camera pictures are scaled.
const MAX_FRAME_SIDE = 1024;
// Failed reads in a row after which the scanner says so.
const STALLED_AFTER = 8;

const OUTLINE_BUTTON =
  'rounded-lg border border-border/50 hover:border-primary/50 hover:bg-muted/10 transition text-sm disabled:opacity-50 disabled:cursor-not-allowed';

// cameraError words a getUserMedia failure by the name of its error.
const cameraError = (err: unknown): string => {
  switch ((err as { name?: string } | null)?.name) {
    case 'NotAllowedError':
      return "Camera access was denied. Allow it for this page in the browser's site settings, then try again.";
    case 'NotFoundError':
      return 'No camera was found on this computer. Use the file instead.';
    case 'NotReadableError':
      return 'The camera is in use by another program. Close it there, then try again.';
    default:
      return 'The camera could not be opened. Allow camera access for this page, or use the file instead.';
  }
};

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
// code, or enough frames of a series, were seen. The node says when the
// frames of a series suffice.
const ScannerView = ({ onResult, onClose }: ScannerViewProps) => {
  const videoRef = useRef<HTMLVideoElement>(null);
  const [playing, setPlaying] = useState(false);
  const [progress, setProgress] = useState<number | null>(null);
  const [stalled, setStalled] = useState(false);
  const [foreign, setForeign] = useState(false);
  const [error, setError] = useState<string | null>(null);
  // attempt counts camera starts; "Try again" raises it.
  const [attempt, setAttempt] = useState(0);
  const onResultRef = useRef(onResult);
  onResultRef.current = onResult;

  useEffect(() => {
    let alive = true;
    let stream: MediaStream | null = null;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let collected: UrCollection | null = null;
    // unasked is set while the node has not answered for the latest frames.
    let unasked = false;
    let failed = 0;
    const canvas = document.createElement('canvas');

    const tick = async () => {
      const video = videoRef.current;
      try {
        if (video && video.videoWidth > 0) {
          const blob = await grabFrame(video, canvas);
          const text = blob ? await scanQrFrame(await blobToB64(blob)) : '';
          if (!alive) return;
          failed = 0;
          setStalled(false);
          if (text) {
            setForeign(!isUrCode(text));
            const next = addUrPart(collected, text);
            if (next !== collected) {
              collected = next;
              unasked = true;
            }
          }
          if (urIsSingle(collected)) {
            onResultRef.current(urPartsText(collected));
            return;
          }
          if (collected && unasked) {
            const asked = collected;
            try {
              const answer = await checkUrProgress(urParts(asked));
              if (!alive) return;
              unasked = false;
              if (answer.complete) {
                onResultRef.current(urPartsText(asked));
                return;
              }
              setProgress(answer.fraction);
            } catch (err) {
              if (!alive) return;
              // Frames the node refuses cannot become one code: start over.
              // Anything else is asked again with the next frame.
              if ((err as { response?: { status?: number } } | null)?.response?.status !== 400) throw err;
              collected = null;
              unasked = false;
              setProgress(null);
            }
          }
        }
      } catch {
        // A frame that could not be sent or read is skipped; the next one follows.
        if (!alive) return;
        failed++;
        if (failed >= STALLED_AFTER) setStalled(true);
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
          void Promise.resolve(video.play())
            .catch(() => {})
            .then(() => {
              if (alive) setPlaying(true);
            });
        }
        timer = setTimeout(tick, SCAN_INTERVAL_MS);
      })
      .catch((err) => {
        if (alive) setError(cameraError(err));
      });

    return () => {
      alive = false;
      if (timer) clearTimeout(timer);
      stream?.getTracks().forEach((t) => t.stop());
    };
  }, [attempt]);

  const retry = () => {
    setError(null);
    setPlaying(false);
    setProgress(null);
    setStalled(false);
    setForeign(false);
    setAttempt((a) => a + 1);
  };

  const status = !playing
    ? 'Opening the camera…'
    : progress !== null
      ? `Reading the animated code: ${Math.floor(progress * 100)}%. Keep it in view.`
      : 'Hold the QR code of the device in front of the camera';

  return (
    <div
      role="group"
      aria-label="Camera scanner"
      onKeyDown={(e) => {
        if (e.key !== 'Escape') return;
        // Handled here, so a surrounding modal stays open.
        e.preventDefault();
        e.stopPropagation();
        onClose();
      }}
      className="p-3 rounded-lg bg-background border border-border space-y-2"
    >
      <div className="flex items-center justify-between gap-2">
        <span role="status" aria-live="polite" className="text-sm text-muted-foreground">
          {error ? '' : status}
        </span>
        <button type="button" autoFocus onClick={onClose} className={`px-3 py-1.5 shrink-0 ${OUTLINE_BUTTON}`}>
          Stop scanning
        </button>
      </div>
      {error ? (
        <Alert
          tone="error"
          action={
            <button type="button" onClick={retry} className={`px-3 py-1.5 ${OUTLINE_BUTTON}`}>
              Try again
            </button>
          }
        >
          {error}
        </Alert>
      ) : (
        <>
          <div className="relative w-full max-w-md mx-auto aspect-video rounded-lg bg-black overflow-hidden">
            <video ref={videoRef} muted playsInline className="absolute inset-0 h-full w-full object-contain" />
          </div>
          {stalled && (
            <Alert tone="warning" size="sm" role="status">
              The frames cannot be read right now. Check the connection to the dashboard, or use the file instead.
            </Alert>
          )}
          {foreign && (
            <Alert tone="warning" size="sm" role="status">
              This QR code is not one the dashboard reads. At pairing, use the first code the device shows, not the
              raw dpub code.
            </Alert>
          )}
        </>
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
// this computer. Where the browser gives no camera access it says so.
export const QrScanner = ({ onResult, label = 'Scan with the camera', disabled }: QrScannerProps) => {
  const [open, setOpen] = useState(false);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const wasOpen = useRef(false);

  // The trigger takes the focus back when the scanner closes.
  useEffect(() => {
    if (wasOpen.current && !open) triggerRef.current?.focus();
    wasOpen.current = open;
  }, [open]);

  if (!canScanQr()) {
    return (
      <p className="text-xs text-muted-foreground">
        {typeof window !== 'undefined' && !window.isSecureContext
          ? 'Camera scanning needs HTTPS or localhost. Use the file instead.'
          : 'This browser gives no camera access. Use the file instead.'}
      </p>
    );
  }
  return (
    <div className={open ? 'w-full' : undefined}>
      {!open && (
        <button
          ref={triggerRef}
          type="button"
          disabled={disabled}
          onClick={() => setOpen(true)}
          className={`px-4 py-2 inline-flex items-center gap-2 ${OUTLINE_BUTTON}`}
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
