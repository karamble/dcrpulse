// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useId, useState, type ReactNode } from 'react';
import { X } from 'lucide-react';
import { Modal } from '../../common/Modal';
import { Alert } from '../../common/Alert';
import { apiError } from '../../../utils/apiError';

// MAX_DECLINE_REASON matches the backend's MaxReasonLen; a longer reason is cut there.
export const MAX_DECLINE_REASON = 200;

// DeclineModal asks before a decline that the other side is told about, with
// an optional reason sent along.
export const DeclineModal = ({
  title,
  body,
  recipient,
  confirmLabel,
  onDecline,
  onClose,
}: {
  title: string;
  body: ReactNode;
  // recipient names who receives the reason.
  recipient: string;
  confirmLabel: string;
  onDecline: (reason: string) => Promise<void>;
  onClose: () => void;
}) => {
  const [reason, setReason] = useState('');
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const titleId = useId();
  const reasonId = useId();

  const submit = async () => {
    if (busy) return;
    setBusy(true);
    setErr(null);
    try {
      await onDecline(reason.trim());
      onClose();
    } catch (e: any) {
      setErr(apiError(e, 'Could not decline'));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      onClose={onClose}
      busy={busy}
      labelledBy={titleId}
      className="w-full max-w-md rounded-xl bg-card border border-border/50 shadow-xl"
    >
      <div className="flex items-start justify-between gap-4 p-6 border-b border-border/50">
        <h3 id={titleId} className="text-lg font-semibold">
          {title}
        </h3>
        <button
          type="button"
          onClick={onClose}
          disabled={busy}
          aria-label="Close"
          className="text-muted-foreground hover:text-foreground disabled:opacity-50"
        >
          <X className="h-5 w-5" />
        </button>
      </div>
      <div className="p-6 space-y-4">
        <p className="text-sm text-muted-foreground">{body}</p>
        <div>
          <label htmlFor={reasonId} className="block text-sm font-medium mb-1">
            Reason, sent to {recipient} (optional)
          </label>
          <input
            id={reasonId}
            type="text"
            value={reason}
            maxLength={MAX_DECLINE_REASON}
            onChange={(e) => setReason(e.target.value)}
            disabled={busy}
            className="w-full px-3 py-2 rounded-lg bg-background border border-border focus:outline-none focus:border-primary disabled:opacity-50"
          />
        </div>
        {err && <Alert tone="error">{err}</Alert>}
        <div className="flex justify-end gap-2">
          <button
            type="button"
            onClick={onClose}
            disabled={busy}
            className="px-4 py-2 rounded-lg bg-muted/20 hover:bg-muted/30 text-sm disabled:opacity-50"
          >
            Cancel
          </button>
          <button
            type="button"
            onClick={submit}
            disabled={busy}
            className="px-4 py-2 rounded-lg text-sm font-semibold bg-destructive/20 text-destructive border border-destructive/40 hover:bg-destructive/30 disabled:opacity-50"
          >
            {busy ? 'Declining...' : confirmLabel}
          </button>
        </div>
      </div>
    </Modal>
  );
};
