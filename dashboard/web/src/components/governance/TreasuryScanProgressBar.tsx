// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import type { TreasuryScanKind, TreasuryScanProgress } from '../../services/treasuryApi';

// The scan a card started, while it runs.
export interface TreasuryScanState {
  kind: TreasuryScanKind;
  progress: TreasuryScanProgress | null;
}

// What a card says about its last refresh.
export interface TreasuryScanNote {
  kind: TreasuryScanKind;
  text: string;
  warn: boolean;
}

export const TreasuryScanProgressBar = ({ progress }: { progress: TreasuryScanProgress | null }) => (
  <div className="mt-3" role="status">
    <div className="relative w-full h-2 bg-muted rounded-full overflow-hidden">
      <div
        className="h-full bg-primary transition-all duration-300 ease-out"
        style={{ width: `${Math.min(progress?.progress ?? 0, 100)}%` }}
      />
    </div>
    <div className="flex items-center justify-between gap-2 text-xs text-muted-foreground mt-1">
      <span>{progress?.message ?? 'Starting'}</span>
      {progress && progress.totalHeight > 0 && (
        <span className="font-mono">
          Block {progress.currentHeight.toLocaleString()} of {progress.totalHeight.toLocaleString()}
        </span>
      )}
    </div>
  </div>
);

export const TreasuryScanNoteLine = ({ note }: { note: TreasuryScanNote | null }) =>
  note ? <p className={`text-xs mt-2 ${note.warn ? 'text-yellow-500' : 'text-muted-foreground'}`}>{note.text}</p> : null;
