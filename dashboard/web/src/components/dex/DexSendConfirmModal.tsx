// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useEffect, useState } from 'react';
import { Loader2 } from 'lucide-react';
import { estimateDexSendFee, sendDexWallet, type DexSendFee } from '../../services/dcrdexApi';
import { fmtAmt } from './dexFormat';
import { apiError } from '../../utils/apiError';
import { Alert } from '../common/Alert';
import { PassphraseModal } from '../wallet/PassphraseModal';

interface Props {
  assetID: number;
  symbol: string;
  address: string;
  value: number;
  decimals: number;
  subtract: boolean;
  onClose: () => void;
  onSent: (coin: string) => void;
}

// DexSendConfirmModal is the last step of a wallet send, like bisonw's confirm
// form: a fresh fee estimate, the full recipient, and the app password.
export const DexSendConfirmModal = ({ assetID, symbol, address, value, decimals, subtract, onClose, onSent }: Props) => {
  const [fee, setFee] = useState<DexSendFee | null>(null);
  const [feeErr, setFeeErr] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    estimateDexSendFee(assetID, value, address, subtract)
      .then((f) => !cancelled && setFee(f))
      .catch((e) => !cancelled && setFeeErr(apiError(e, 'estimate failed')));
    return () => {
      cancelled = true;
    };
  }, [assetID, value, address, subtract]);

  const submit = async (appPass: string) => {
    try {
      onSent(await sendDexWallet(assetID, value, address, appPass, subtract));
    } catch (e) {
      throw new Error(apiError(e, 'Send failed'));
    }
  };

  const feeSym = fee?.feeSymbol.toUpperCase() ?? '';
  const feeSource = subtract
    ? 'Taken out of the amount sent.'
    : feeSym && feeSym !== symbol
      ? `Paid on top of the amount, from your ${feeSym} balance.`
      : 'Paid on top of the amount.';

  return (
    <PassphraseModal
      isOpen
      title="Confirm send"
      label="Authorize the transfer with your DCRDEX app password."
      submitLabel="Confirm & Send"
      busyLabel="Sending..."
      onSubmit={submit}
      onClose={onClose}
    >
      <div className="space-y-2 p-4 rounded-lg bg-background border border-border text-sm">
        <div className="flex justify-between gap-3">
          <span className="text-muted-foreground shrink-0">To</span>
          <span className="font-mono text-xs break-all text-right">{address}</span>
        </div>
        <div className="flex justify-between gap-3">
          <span className="text-muted-foreground">Amount</span>
          <span className="font-semibold font-mono tabular-nums">
            {fmtAmt(value, decimals)} {symbol}
          </span>
        </div>
        <div className="flex justify-between gap-3">
          <span className="text-muted-foreground">Network fee (estimate)</span>
          {fee ? (
            <span className="font-mono tabular-nums">
              ~{fmtAmt(fee.fee, 8)} {feeSym}
            </span>
          ) : feeErr ? (
            <span className="text-warning text-right">Fee estimate not available</span>
          ) : (
            <Loader2 className="h-4 w-4 animate-spin text-muted-foreground" />
          )}
        </div>
        {feeErr && <p className="text-[11px] text-muted-foreground break-words">{feeErr}</p>}
        <p className="text-[11px] text-muted-foreground">{feeSource}</p>
        {fee && !fee.validAddress && <p className="text-[11px] text-warning">The address may be invalid.</p>}
      </div>

      <Alert tone="warning" size="sm">This spends real funds and cannot be undone.</Alert>
    </PassphraseModal>
  );
};
