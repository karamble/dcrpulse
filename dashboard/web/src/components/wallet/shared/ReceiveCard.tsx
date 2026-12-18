// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useEffect, useState } from 'react';
import { QRCodeSVG } from 'qrcode.react';
import { Loader2, QrCode, RefreshCw } from 'lucide-react';
import { AddressGroups } from '../../AddressGroups';
import { Alert } from '../../common/Alert';
import { CardHeader } from '../../common/CardHeader';
import { CopyButton } from '../../common/CopyButton';
import { MsigReceive, freshMsigAddress } from '../../../services/msigApi';
import { apiError } from '../../../utils/apiError';

// ReceiveCard shows the shared wallet's current receive address and
// mints the next one on demand. The ladder refuses to run more than a
// full gap window ahead of the last paid address, so every cosigner's
// wallet is guaranteed to be watching whatever address is handed out.
export const ReceiveCard = ({
  walletId,
  receive,
  m,
  n,
}: {
  walletId: string;
  receive: MsigReceive;
  m: number;
  n: number;
}) => {
  const [current, setCurrent] = useState<MsigReceive>(receive);
  const [exhausted, setExhausted] = useState(receive.gapExhausted);
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState<string | null>(null);

  // A reload brings the newest address and whether another may be handed out.
  useEffect(() => {
    setCurrent(receive);
    setExhausted(receive.gapExhausted);
    setNotice(null);
  }, [receive.address, receive.index, receive.gapExhausted]);

  const fresh = async () => {
    if (busy || exhausted) return;
    setBusy(true);
    setNotice(null);
    try {
      setCurrent(await freshMsigAddress(walletId));
    } catch (e: any) {
      // 409 is the backend refusing to run past the window of unpaid addresses.
      if (e?.response?.status === 409) setExhausted(true);
      else setNotice(apiError(e, 'Could not generate an address'));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="p-6 rounded-xl bg-gradient-card border border-border/50">
      <CardHeader icon={QrCode} title="Receive" as="h2" className="mb-4" />
      <div className="flex flex-col md:flex-row items-start gap-4">
        <div className="p-3 bg-white rounded-lg shrink-0" aria-hidden="true">
          <QRCodeSVG value={current.address} size={160} level="H" />
        </div>
        <div className="flex-1 min-w-0 w-full space-y-2">
          <AddressGroups value={current.address} wrap />
          <div className="flex items-center gap-2">
            <CopyButton text={current.address} label="Copy address" />
            <button
              type="button"
              onClick={fresh}
              disabled={busy || exhausted}
              className="px-3 py-1.5 rounded-lg border border-border hover:bg-muted/30 text-sm disabled:opacity-50 inline-flex items-center gap-2"
            >
              {busy ? <Loader2 className="h-4 w-4 animate-spin" /> : <RefreshCw className="h-4 w-4" />}
              New address
            </button>
          </div>
          <p className="text-xs text-muted-foreground">
            Every address belongs to this wallet; a fresh one per payer keeps deposits
            apart. Spending needs {m} of the {n} cosigner keys confirmed at setup.
          </p>
          {exhausted && (
            <Alert tone="warning" size="sm" role="status">
              A full window of earlier addresses is still unpaid; new ones unlock when one receives
              funds.
            </Alert>
          )}
          {notice && (
            <Alert tone="warning" size="sm" role="status">
              {notice}
            </Alert>
          )}
        </div>
      </div>
    </div>
  );
};

export default ReceiveCard;
