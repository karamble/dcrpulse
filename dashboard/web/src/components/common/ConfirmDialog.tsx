// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useState, type ReactNode } from 'react';
import { AlertCircle, X } from 'lucide-react';
import { Modal } from './Modal';
import { apiError } from '../../utils/apiError';

const confirmTone = {
  default: 'bg-gradient-primary text-white',
  danger: 'bg-destructive/20 text-destructive border border-destructive/40 hover:bg-destructive/30',
};

// ConfirmDialog asks before an action. onConfirm may be async: the dialog
// stays open and busy until it settles and shows its error if it throws.
export const ConfirmDialog = ({
  title,
  body,
  confirmLabel,
  cancelLabel = 'Cancel',
  tone = 'default',
  alertOnly,
  onClose,
  onConfirm,
  onSuccess,
  optimistic,
  confirmWord,
}: {
  title: string;
  body: ReactNode;
  confirmLabel: string;
  cancelLabel?: string;
  tone?: keyof typeof confirmTone;
  // alertOnly shows a single acknowledge button: an in-app alert.
  alertOnly?: boolean;
  onClose: () => void;
  onConfirm: () => Promise<void> | void;
  onSuccess?: () => void;
  // optimistic=true: don't await onConfirm and skip the dialog's error state.
  // The caller shows in-flight and outcome feedback elsewhere.
  optimistic?: boolean;
  // confirmWord gates the confirm button until the user types it exactly.
  confirmWord?: string;
}) => {
  const [submitting, setSubmitting] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const [typed, setTyped] = useState('');
  const typedOk = !confirmWord || typed === confirmWord;

  const handleConfirm = async () => {
    if (optimistic) {
      try {
        onConfirm();
      } catch {
        // Optimistic callers report errors themselves; still close.
      }
      onClose();
      onSuccess?.();
      return;
    }
    setSubmitting(true);
    setErr(null);
    try {
      await onConfirm();
      onClose();
      onSuccess?.();
    } catch (e: any) {
      setErr(apiError(e, 'Action failed'));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Modal
      onClose={onClose}
      busy={submitting}
      labelledBy="confirm-dialog-title"
      className="w-full max-w-sm rounded-xl bg-card border border-border/50 shadow-2xl p-5 space-y-4"
    >
      <div className="flex items-start justify-between">
        <h3 id="confirm-dialog-title" className="text-base font-semibold pr-4">
          {title}
        </h3>
        <button
          type="button"
          onClick={onClose}
          disabled={submitting}
          className="p-1 -mt-1 -mr-1 rounded text-muted-foreground hover:text-foreground hover:bg-muted/30 transition-colors disabled:opacity-50"
          aria-label="Close"
        >
          <X className="h-4 w-4" />
        </button>
      </div>
      <div className="text-xs text-muted-foreground whitespace-pre-line">{body}</div>
      {err && (
        <div className="flex items-start gap-2 text-sm text-destructive">
          <AlertCircle className="h-4 w-4 mt-0.5 shrink-0" />
          <span className="break-words">{err}</span>
        </div>
      )}
      {confirmWord && (
        <div className="space-y-1">
          <label className="text-xs text-muted-foreground">
            Type <span className="font-mono font-semibold text-foreground">{confirmWord}</span> to
            confirm
          </label>
          <input
            type="text"
            value={typed}
            onChange={(e) => setTyped(e.target.value)}
            autoFocus
            autoComplete="off"
            spellCheck={false}
            className="w-full px-3 py-1.5 rounded-lg bg-background border border-border/50 text-sm font-mono focus:outline-none focus:border-primary/50"
          />
        </div>
      )}
      <div className="flex justify-end gap-2 pt-1">
        {!alertOnly && (
          <button
            type="button"
            onClick={onClose}
            disabled={submitting}
            className="px-3 py-1.5 rounded-lg text-sm text-muted-foreground hover:text-foreground hover:bg-muted/30 transition-colors disabled:opacity-50"
          >
            {cancelLabel}
          </button>
        )}
        <button
          type="button"
          onClick={handleConfirm}
          disabled={submitting || !typedOk}
          autoFocus={!confirmWord}
          className={`px-3 py-1.5 rounded-lg text-sm font-semibold transition disabled:opacity-50 disabled:cursor-not-allowed ${confirmTone[tone]}`}
        >
          {submitting ? 'Working…' : confirmLabel}
        </button>
      </div>
    </Modal>
  );
};
