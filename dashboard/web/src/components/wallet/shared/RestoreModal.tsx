// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useId, useRef, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Upload, X } from 'lucide-react';
import { PassphraseModal } from '../PassphraseModal';
import { MsigWallet, restoreMsigWallet } from '../../../services/msigApi';
import { apiError } from '../../../utils/apiError';
import { Alert } from '../../common/Alert';
import { Modal } from '../../common/Modal';
import { Spinner } from '../../common/Spinner';
import { passphraseRejected } from './passphraseRejected';

// readCard parses a backup card, or returns null for any other file.
const readCard = async (file: File): Promise<object | null> => {
  try {
    const card: unknown = JSON.parse(await file.text());
    return card && typeof card === 'object' && 'record' in card && 'cardVersion' in card ? card : null;
  } catch {
    return null;
  }
};

// RestoreModal restores a shared wallet from its backup card into the active
// wallet, then opens it. When the card's account does not exist yet, the
// wallet passphrase recreates it.
export const RestoreModal = ({ onClose, onRestored }: { onClose: () => void; onRestored: () => void }) => {
  const navigate = useNavigate();
  const titleId = useId();
  const fileRef = useRef<HTMLInputElement | null>(null);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const [awaitingPass, setAwaitingPass] = useState<object | null>(null);

  const opened = (rec: MsigWallet) => {
    onRestored();
    onClose();
    navigate(`/wallet/shared/${encodeURIComponent(rec.tempId)}`);
  };

  const restore = async (file: File) => {
    setErr(null);
    const card = await readCard(file);
    if (!card) {
      setErr('This file is not a shared wallet backup card.');
      return;
    }
    setBusy(true);
    try {
      opened(await restoreMsigWallet(card));
    } catch (e: any) {
      // Without a passphrase, 401 means the card's account has to be recreated.
      if (passphraseRejected(e)) setAwaitingPass(card);
      else setErr(apiError(e, 'Could not restore from that file'));
    } finally {
      setBusy(false);
    }
  };

  const restoreWithPass = async (passphrase: string) => {
    setBusy(true);
    try {
      const rec = await restoreMsigWallet(awaitingPass, passphrase);
      setAwaitingPass(null);
      opened(rec);
    } catch (e: any) {
      if (passphraseRejected(e)) throw e;
      setAwaitingPass(null);
      setErr(apiError(e, 'Could not restore from that file'));
    } finally {
      setBusy(false);
    }
  };

  return (
    <>
      <Modal
        onClose={onClose}
        busy={busy}
        labelledBy={titleId}
        className="w-full max-w-lg rounded-xl bg-card border border-border/50 shadow-xl"
      >
        <div className="p-6 border-b border-border/50 flex items-start justify-between gap-4">
          <h2 id={titleId} className="text-lg font-semibold">
            Restore from a backup card
          </h2>
          <button
            type="button"
            onClick={onClose}
            disabled={busy}
            aria-label="Close"
            className="p-1 rounded-lg hover:bg-muted/30 disabled:opacity-50"
          >
            <X className="h-5 w-5" />
          </button>
        </div>
        <div className="p-6 space-y-4">
          <p className="text-sm text-muted-foreground">
            A backup card holds a shared wallet's key set and every member's signature over it.
            With this wallet's seed it rebuilds the shared wallet here, and the chain is searched for
            its payments. The card holds no seed and cannot spend.
          </p>
          <input
            ref={fileRef}
            type="file"
            accept="application/json,.json"
            className="hidden"
            onChange={(e) => {
              const file = e.target.files?.[0];
              e.target.value = '';
              if (file) restore(file);
            }}
          />
          {busy ? (
            <p role="status" className="flex items-center gap-2 text-sm text-muted-foreground">
              <Spinner className="h-4 w-4" />
              Restoring. Importing this wallet's addresses can take a minute.
            </p>
          ) : (
            <button
              type="button"
              onClick={() => fileRef.current?.click()}
              className="px-4 py-2 rounded-lg bg-gradient-primary text-white font-semibold text-sm inline-flex items-center gap-2"
            >
              <Upload className="h-4 w-4" />
              Choose a backup card...
            </button>
          )}
          {err && <Alert tone="error">{err}</Alert>}
        </div>
      </Modal>

      <PassphraseModal
        isOpen={awaitingPass !== null}
        title="Recreate the wallet's account"
        description="This backup's dedicated account does not exist in this wallet yet. Your wallet passphrase recreates it from the seed."
        submitLabel="Restore"
        busyLabel="Restoring..."
        onSubmit={restoreWithPass}
        onClose={() => setAwaitingPass(null)}
      />
    </>
  );
};
