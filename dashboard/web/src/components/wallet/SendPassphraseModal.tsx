// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { signPublishTransaction } from '../../services/api';
import { formatAtoms } from '../../utils/amounts';
import { apiError } from '../../utils/apiError';
import { PassphraseModal } from './PassphraseModal';

interface SendPassphraseModalProps {
  isOpen: boolean;
  sourceAccount: number;
  recipient: string;
  amountAtoms: number;
  feeAtoms: number;
  unsignedTxHex: string;
  onClose: () => void;
  onSuccess: (txHash: string) => void;
  onWatchOnly: (message: string) => void;
}

// SendPassphraseModal confirms a built send: the summary above the wallet
// passphrase, then sign and publish.
export const SendPassphraseModal = ({
  isOpen,
  sourceAccount,
  recipient,
  amountAtoms,
  feeAtoms,
  unsignedTxHex,
  onClose,
  onSuccess,
  onWatchOnly,
}: SendPassphraseModalProps) => {
  const submit = async (passphrase: string) => {
    try {
      const resp = await signPublishTransaction(sourceAccount, unsignedTxHex, passphrase);
      onSuccess(resp.txHash);
    } catch (err: any) {
      const msg = apiError(err, 'Failed to send');
      // A watch-only wallet cannot sign; the caller offers offline signing.
      if (err?.response?.status === 400 && /watch-?only/i.test(msg)) {
        onWatchOnly(msg);
        return;
      }
      throw new Error(msg);
    }
  };

  return (
    <PassphraseModal
      isOpen={isOpen}
      title="Confirm Send"
      submitLabel="Confirm & Send"
      busyLabel="Sending..."
      onSubmit={submit}
      onClose={onClose}
    >
      <div className="space-y-2 p-4 rounded-lg bg-background border border-border">
        <div className="flex justify-between text-sm">
          <span className="text-muted-foreground">To</span>
          <span className="font-mono text-xs break-all text-right ml-3">{recipient}</span>
        </div>
        <div className="flex justify-between text-sm">
          <span className="text-muted-foreground">Amount</span>
          <span className="font-semibold">{formatAtoms(amountAtoms)} DCR</span>
        </div>
        <div className="flex justify-between text-sm">
          <span className="text-muted-foreground">Network fee</span>
          <span>{formatAtoms(feeAtoms)} DCR</span>
        </div>
        <div className="flex justify-between text-sm pt-2 border-t border-border/50">
          <span className="text-muted-foreground">Total</span>
          <span className="font-semibold">{formatAtoms(amountAtoms + feeAtoms)} DCR</span>
        </div>
      </div>
    </PassphraseModal>
  );
};
