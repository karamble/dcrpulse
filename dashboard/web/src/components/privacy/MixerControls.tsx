// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useState } from 'react';
import { Play, Square } from 'lucide-react';
import { startMixer, stopMixer } from '../../services/api';
import { PassphraseModal } from '../wallet/PassphraseModal';
import { apiError } from '../../utils/apiError';

interface Props {
  running: boolean;
  // The mixer and the autobuyer both spend the mixed account, so Start stays
  // blocked while the autobuyer runs; the parent's poll clears it.
  autobuyerRunning: boolean;
  onChanged: () => void;
}

export const MixerControls = ({ running, autobuyerRunning, onChanged }: Props) => {
  const [modalOpen, setModalOpen] = useState(false);
  const [stopping, setStopping] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const handleStart = async (passphrase: string) => {
    await startMixer(passphrase);
    setModalOpen(false);
    onChanged();
  };

  const handleStop = async () => {
    setStopping(true);
    setError(null);
    try {
      await stopMixer();
      onChanged();
    } catch (err: any) {
      setError(apiError(err, 'Failed to stop'));
    } finally {
      setStopping(false);
    }
  };

  return (
    <div className="flex flex-col items-stretch sm:items-end gap-1">
      {running ? (
        <button
          type="button"
          onClick={handleStop}
          disabled={stopping}
          className="inline-flex items-center justify-center gap-2 px-4 py-2 rounded-lg bg-destructive/15 hover:bg-destructive/25 border border-destructive/40 text-destructive font-semibold text-sm transition-colors disabled:opacity-50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-destructive/50"
        >
          <Square className="h-4 w-4" aria-hidden="true" />
          {stopping ? 'Stopping…' : 'Stop mixer'}
        </button>
      ) : (
        <button
          type="button"
          onClick={() => setModalOpen(true)}
          disabled={autobuyerRunning}
          title={autobuyerRunning ? 'Stop the ticket autobuyer first' : undefined}
          className="inline-flex items-center justify-center gap-2 px-4 py-2 rounded-lg bg-gradient-primary text-white font-semibold text-sm transition hover:opacity-90 disabled:opacity-50 disabled:cursor-not-allowed focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary/60"
        >
          <Play className="h-4 w-4" aria-hidden="true" />
          Start mixer
        </button>
      )}

      {error && (
        <p role="alert" className="text-xs text-destructive sm:max-w-xs sm:text-right">
          {error}
        </p>
      )}

      <PassphraseModal
        isOpen={modalOpen}
        title="Start mixer"
        description="Enter your wallet passphrase to start the StakeShuffle mixer."
        submitLabel="Start mixer"
        busyLabel="Starting…"
        onSubmit={handleStart}
        onClose={() => setModalOpen(false)}
      />
    </div>
  );
};
