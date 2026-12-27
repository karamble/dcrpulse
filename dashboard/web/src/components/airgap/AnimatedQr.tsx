// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useEffect, useState } from 'react';
import { QRCodeSVG } from 'qrcode.react';

// Time one part stays on screen, long enough for the device camera to read it.
const FRAME_MS = 400;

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

  useEffect(() => {
    setFrame(0);
    if (parts.length < 2) return;
    const timer = setInterval(() => setFrame((f) => (f + 1) % parts.length), FRAME_MS);
    return () => clearInterval(timer);
  }, [parts]);

  if (parts.length === 0) return null;
  const index = frame % parts.length;
  return (
    <div className="flex flex-col items-center gap-2">
      <div className="rounded-lg bg-white p-3">
        <QRCodeSVG value={parts[index].toUpperCase()} size={size} level="M" />
      </div>
      <p className="text-xs text-muted-foreground">
        {caption}
        {parts.length > 1 && (
          <span>
            {caption ? ' · ' : ''}part {index + 1} of {parts.length}
          </span>
        )}
      </p>
    </div>
  );
};
