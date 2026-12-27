// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useEffect, useState } from 'react';
import { QRCodeSVG } from 'qrcode.react';
import { Modal } from '../common/Modal';

// Time one part stays on screen, long enough for the device camera to read it.
const FRAME_MS = 400;

const controlClass =
  'px-2.5 py-1 rounded-lg border border-border text-xs text-muted-foreground hover:text-foreground hover:border-primary/50 transition-colors';

interface AnimatedQrProps {
  // UR codes: one for a small payload, or the parts of a series.
  parts: string[];
  size?: number;
  caption?: string;
}

// AnimatedQr shows UR codes as a QR code, cycling through the parts of a
// series so a camera collects all of them.
export const AnimatedQr = ({ parts, size = 256, caption }: AnimatedQrProps) => {
  const [frame, setFrame] = useState(0);
  // paused holds the series on one part until it is resumed or stepped.
  const [paused, setPaused] = useState(false);
  // enlarged shows the same code in a dialog for a camera that needs it bigger.
  const [enlarged, setEnlarged] = useState(false);

  useEffect(() => {
    setFrame(0);
    setPaused(false);
  }, [parts]);

  useEffect(() => {
    if (parts.length < 2 || paused) return;
    const timer = setInterval(() => setFrame((f) => (f + 1) % parts.length), FRAME_MS);
    return () => clearInterval(timer);
  }, [parts, paused]);

  if (parts.length === 0) return null;
  const index = frame % parts.length;
  const series = parts.length > 1;
  const code = (
    <QRCodeSVG
      value={parts[index].toUpperCase()}
      size={size}
      level="M"
      title={caption ?? 'QR code for the device'}
      style={{ width: '100%', height: 'auto' }}
    />
  );
  const counter = series && (
    <span className="text-xs text-muted-foreground">
      part {index + 1} of {parts.length}
    </span>
  );
  return (
    <div className="flex flex-col items-center gap-2">
      <div className="w-full rounded-lg bg-white p-4" style={{ maxWidth: size + 32 }}>
        {code}
      </div>
      {caption && <p className="text-xs text-muted-foreground text-center">{caption}</p>}
      <div className="flex flex-wrap items-center justify-center gap-2">
        {counter}
        {series && (
          <button type="button" onClick={() => setPaused((p) => !p)} className={controlClass}>
            {paused ? 'Resume' : 'Pause'}
          </button>
        )}
        {series && paused && (
          <button type="button" onClick={() => setFrame((f) => (f + 1) % parts.length)} className={controlClass}>
            Next part
          </button>
        )}
        <button type="button" onClick={() => setEnlarged(true)} className={controlClass}>
          Enlarge
        </button>
      </div>
      {enlarged && (
        <Modal
          backdrop="dark"
          closeOnBackdrop
          onClose={() => setEnlarged(false)}
          className="flex max-h-full flex-col items-center gap-3 overflow-y-auto"
        >
          <div className="rounded-lg bg-white p-4" style={{ width: 'min(80vmin, 480px)' }}>
            {code}
          </div>
          {caption && <p className="text-sm text-white text-center">{caption}</p>}
          <div className="flex flex-wrap items-center justify-center gap-3">
            {series && (
              <span className="text-sm text-white/80">
                part {index + 1} of {parts.length}
              </span>
            )}
            <button
              type="button"
              onClick={() => setEnlarged(false)}
              className="px-4 py-2 rounded-lg border border-white/40 text-sm text-white hover:bg-white/10 transition-colors"
            >
              Close
            </button>
          </div>
        </Modal>
      )}
    </div>
  );
};
