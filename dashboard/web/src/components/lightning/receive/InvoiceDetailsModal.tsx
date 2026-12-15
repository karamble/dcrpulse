import { useState } from 'react';
import { toYMDTime } from '../../../utils/date';
import { Check, Copy, X } from 'lucide-react';
import type { LightningInvoice } from '../../../services/lightningApi';
import { cancelLnInvoice } from '../../../services/lightningApi';
import { apiError } from '../../../utils/apiError';
import { formatAtomsDcr } from '../../../utils/amounts';
import { Modal } from '../../common/Modal';
import { useClipboard } from '../../../hooks/useClipboard';
import { DetailRow } from '../DetailRow';

const trunc = (s: string, head = 12, tail = 8) =>
  s.length <= head + tail + 1 ? s : `${s.slice(0, head)}…${s.slice(-tail)}`;
const fmtDate = (sec: number) => (!sec ? '-' : toYMDTime(new Date(sec * 1000)));

const fmtExpiry = (creation: number, expiry: number): string => {
  if (!creation || !expiry) return '-';
  return toYMDTime(new Date((creation + expiry) * 1000));
};

interface Props {
  invoice: LightningInvoice;
  onClose: () => void;
  onCanceled?: () => void;
}

export const InvoiceDetailsModal = ({ invoice, onClose, onCanceled }: Props) => {
  const { copy, isCopied } = useClipboard();
  const [canceling, setCanceling] = useState(false);
  const [cancelError, setCancelError] = useState<string | null>(null);

  const onCancel = async () => {
    setCanceling(true);
    setCancelError(null);
    try {
      await cancelLnInvoice(invoice.rHashHex);
      onCanceled?.();
    } catch (err: any) {
      setCancelError(apiError(err, 'Cancel failed'));
    } finally {
      setCanceling(false);
    }
  };

  return (
    <Modal
      onClose={onClose}
      closeOnBackdrop
      className="w-full max-w-lg max-h-[85vh] overflow-y-auto rounded-xl bg-gradient-card border border-border/60 backdrop-blur-sm p-5 space-y-3"
    >
      <div className="flex items-center justify-between">
        <h3 className="text-lg font-semibold">Lightning invoice</h3>
        <button onClick={onClose} className="text-muted-foreground hover:text-foreground" type="button" title="Close">
          <X className="h-4 w-4" />
        </button>
      </div>

      <div>
        <DetailRow label="Status" value={invoice.status} />
        <DetailRow
          label="Requested"
          value={invoice.valueAtoms > 0 ? formatAtomsDcr(invoice.valueAtoms) : 'Open amount'}
        />
        {invoice.amtPaidAtoms > 0 && (
          <DetailRow label="Received" value={formatAtomsDcr(invoice.amtPaidAtoms)} />
        )}
        <DetailRow label="Created" value={fmtDate(invoice.creationDate)} />
        {invoice.status === 'settled' && invoice.settleDate ? (
          <DetailRow label="Settled" value={fmtDate(invoice.settleDate)} />
        ) : (
          <DetailRow label="Expires" value={fmtExpiry(invoice.creationDate, invoice.expiry)} />
        )}
        {invoice.memo && <DetailRow label="Memo" value={invoice.memo} />}
        <DetailRow
          label="Hash"
          value={trunc(invoice.rHashHex)}
          copyValue={invoice.rHashHex}
          mono
        />
      </div>

      <div>
        <div className="text-xs uppercase tracking-wide text-muted-foreground mb-1">
          Payment request
        </div>
        <div className="p-3 rounded-lg bg-background/40 border border-border/60 break-all font-mono text-xs">
          {invoice.paymentRequest}
        </div>
        <div className="flex justify-end mt-2">
          <button
            type="button"
            onClick={() => copy(invoice.paymentRequest, 'pr')}
            className="inline-flex items-center gap-1 text-xs text-muted-foreground hover:text-foreground"
          >
            {isCopied('pr') ? (
              <>
                <Check className="h-3.5 w-3.5 text-success" /> Copied
              </>
            ) : (
              <>
                <Copy className="h-3.5 w-3.5" /> Copy
              </>
            )}
          </button>
        </div>
      </div>

      {cancelError && <div className="text-sm text-destructive">{cancelError}</div>}

      <div className="flex justify-end gap-2 pt-2">
        <button
          type="button"
          onClick={onCancel}
          disabled={canceling || invoice.status !== 'open'}
          className="px-3 py-1.5 rounded-lg bg-destructive/15 text-destructive text-sm hover:bg-destructive/25 disabled:opacity-40 disabled:cursor-not-allowed"
        >
          {canceling ? 'Canceling…' : 'Cancel invoice'}
        </button>
      </div>
    </Modal>
  );
};
