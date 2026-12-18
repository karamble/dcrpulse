// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useEffect, useId, useState, type ReactNode } from 'react';
import { AlertCircle, Lock, X } from 'lucide-react';
import { apiError } from '../../utils/apiError';
import { SecretInput } from '../common/SecretInput';
import { Modal } from '../common/Modal';

interface PassphraseModalProps {
  isOpen: boolean;
  title: string;
  description?: string;
  submitLabel: string;
  busyLabel?: string;
  // label names the secret; defaults to the wallet passphrase.
  label?: string;
  // children render above the field, e.g. a summary of what is being signed.
  children?: ReactNode;
  onSubmit: (passphrase: string) => Promise<void>;
  onClose: () => void;
}

export const PassphraseModal = ({
  isOpen,
  title,
  description,
  submitLabel,
  busyLabel,
  label = 'Wallet passphrase',
  children,
  onSubmit,
  onClose,
}: PassphraseModalProps) => {
  const [passphrase, setPassphrase] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const titleId = useId();

  useEffect(() => {
    if (!isOpen) {
      setPassphrase('');
      setError(null);
      setSubmitting(false);
    }
  }, [isOpen]);

  if (!isOpen) return null;

  const handleClose = () => {
    if (submitting) return;
    onClose();
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!passphrase || submitting) return;
    setSubmitting(true);
    setError(null);
    try {
      await onSubmit(passphrase);
    } catch (err: any) {
      // A rejected secret is cleared, so the next try starts from an empty field.
      setPassphrase('');
      setError(apiError(err, 'Operation failed'));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Modal
      onClose={handleClose}
      busy={submitting}
      labelledBy={titleId}
      className="w-full max-w-md rounded-xl bg-card border border-border/50 shadow-xl max-h-[90vh] overflow-y-auto"
    >
      <div className="flex items-center justify-between p-6 border-b border-border/50">
        <h3 id={titleId} className="text-lg font-semibold flex items-center gap-2">
          <Lock className="h-5 w-5 text-primary" />
          {title}
        </h3>
        <button
          onClick={handleClose}
          disabled={submitting}
          className="text-muted-foreground hover:text-foreground disabled:opacity-50"
          aria-label="Close"
        >
          <X className="h-5 w-5" />
        </button>
      </div>

      <form onSubmit={handleSubmit} className="p-6 space-y-4">
        {description && (
          <p className="text-sm text-muted-foreground">{description}</p>
        )}

        {children}

        <div>
          <label
            className="block text-sm text-muted-foreground mb-1"
            htmlFor="passphrase-modal-input"
          >
            {label}
          </label>
          <SecretInput
            id="passphrase-modal-input"
            autoFocus
            value={passphrase}
            onChange={(e) => setPassphrase(e.target.value)}
            disabled={submitting}
            className="w-full px-3 py-2 rounded-lg bg-background border border-border text-foreground focus:outline-none focus:border-primary disabled:opacity-50"
          />
        </div>

        {error && (
          <div className="flex items-start gap-2 text-sm text-destructive">
            <AlertCircle className="h-4 w-4 mt-0.5 shrink-0" />
            <span>{error}</span>
          </div>
        )}

        <div className="flex justify-end gap-2 pt-2">
          <button
            type="button"
            onClick={handleClose}
            disabled={submitting}
            className="px-4 py-2 rounded-lg bg-muted/20 hover:bg-muted/30 transition-colors text-sm disabled:opacity-50"
          >
            Cancel
          </button>
          <button
            type="submit"
            disabled={!passphrase || submitting}
            className="px-4 py-2 rounded-lg bg-gradient-primary text-white font-semibold transition text-sm disabled:opacity-50 disabled:cursor-not-allowed"
          >
            {submitting ? busyLabel || `${submitLabel}…` : submitLabel}
          </button>
        </div>
      </form>
    </Modal>
  );
};
