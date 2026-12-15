// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useState } from 'react';
import { Square, Ticket } from 'lucide-react';
import { stopAutobuyer } from '../../services/api';
import { apiError } from '../../utils/apiError';

interface Props {
  onStopped: () => void;
}

// AutobuyerConflict explains why Start is blocked and offers to stop the autobuyer.
export const AutobuyerConflict = ({ onStopped }: Props) => {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const handleStop = async () => {
    setBusy(true);
    setError(null);
    try {
      await stopAutobuyer();
      onStopped();
    } catch (err: any) {
      setError(apiError(err, 'Failed to stop the autobuyer'));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="p-4 rounded-xl bg-warning/10 border border-warning/30 flex flex-col gap-3 sm:flex-row sm:items-center">
      <div className="flex items-start gap-3 flex-1 min-w-0">
        <Ticket className="h-5 w-5 text-warning shrink-0 mt-0.5" aria-hidden="true" />
        <div className="space-y-0.5">
          <p className="text-sm font-medium text-foreground">The ticket autobuyer is running</p>
          <p className="text-xs text-muted-foreground">
            The mixer and the autobuyer both spend the mixed account, so only one runs at a time. While it
            runs, the autobuyer mixes its own ticket purchases.
          </p>
          {error && (
            <p role="alert" className="text-xs text-destructive">
              {error}
            </p>
          )}
        </div>
      </div>
      <button
        type="button"
        onClick={handleStop}
        disabled={busy}
        className="inline-flex items-center justify-center gap-2 px-3.5 py-2 rounded-lg border border-warning/40 bg-warning/15 hover:bg-warning/25 text-warning text-sm font-semibold transition-colors disabled:opacity-50 shrink-0 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-warning/50"
      >
        <Square className="h-3.5 w-3.5" aria-hidden="true" />
        {busy ? 'Stopping…' : 'Stop autobuyer'}
      </button>
    </div>
  );
};
