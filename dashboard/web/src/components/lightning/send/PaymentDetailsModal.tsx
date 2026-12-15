import { useEffect, useState } from 'react';
import { toYMDTime } from '../../../utils/date';
import { X } from 'lucide-react';
import { decodeLnPayReq } from '../../../services/lightningApi';
import type { LightningPayment } from '../../../services/lightningApi';
import { formatAtomsDcr } from '../../../utils/amounts';
import { Modal } from '../../common/Modal';
import { DetailRow } from '../DetailRow';

const trunc = (s: string, head = 12, tail = 8) =>
  s.length <= head + tail + 1 ? s : `${s.slice(0, head)}…${s.slice(-tail)}`;
const fmtDate = (sec: number) => {
  if (!sec) return '-';
  return toYMDTime(new Date(sec * 1000));
};

interface Props {
  payment: LightningPayment;
  onClose: () => void;
}

export const PaymentDetailsModal = ({ payment, onClose }: Props) => {
  const [description, setDescription] = useState('');

  // The payment rows carry no memo; it lives inside the stored payment
  // request, so decode it here, best-effort.
  useEffect(() => {
    setDescription('');
    if (!payment.paymentRequest) return;
    let cancelled = false;
    decodeLnPayReq(payment.paymentRequest)
      .then((d) => {
        if (!cancelled && d.description) setDescription(d.description);
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [payment.paymentHash, payment.paymentRequest]);

  return (
    <Modal
      onClose={onClose}
      closeOnBackdrop
      className="w-full max-w-lg max-h-[85vh] overflow-y-auto rounded-xl bg-gradient-card border border-border/60 backdrop-blur-sm p-5 space-y-3"
    >
      <div className="flex items-center justify-between">
        <h3 className="text-lg font-semibold">Payment details</h3>
        <button
          onClick={onClose}
          className="text-muted-foreground hover:text-foreground"
          type="button"
          title="Close"
        >
          <X className="h-4 w-4" />
        </button>
      </div>

      <div>
        <DetailRow label="Status" value={payment.status} />
        <DetailRow label="Amount" value={formatAtomsDcr(payment.valueAtoms)} />
        <DetailRow label="Fee" value={formatAtomsDcr(payment.feeAtoms)} />
        <DetailRow label="Date" value={fmtDate(payment.creationDate)} />
        <DetailRow
          label="Hash"
          value={trunc(payment.paymentHash)}
          copyValue={payment.paymentHash}
          mono
        />
        {payment.destination && (
          <DetailRow
            label="Destination"
            value={trunc(payment.destination)}
            copyValue={payment.destination}
            mono
          />
        )}
        {description && <DetailRow label="Description" value={description} />}
        {payment.paymentPreimage && (
          <DetailRow
            label="Preimage"
            value={trunc(payment.paymentPreimage)}
            copyValue={payment.paymentPreimage}
            mono
          />
        )}
        {payment.failureReason && (
          <DetailRow
            label="Failure"
            value={<span className="text-destructive">{payment.failureReason}</span>}
          />
        )}
      </div>

      {payment.htlcs && payment.htlcs.length > 0 && (
        <div className="pt-2">
          <div className="text-xs uppercase tracking-wide text-muted-foreground mb-2">
            HTLC attempts
          </div>
          <div className="space-y-3">
            {payment.htlcs.map((htlc, i) => (
              <div
                key={i}
                className="p-3 rounded-lg bg-background/40 border border-border/60 space-y-2"
              >
                <div className="text-xs flex items-center justify-between">
                  <span className="text-muted-foreground">HTLC #{i + 1}</span>
                  <span>{htlc.status}</span>
                </div>
                <div className="text-xs text-muted-foreground">
                  Total {formatAtomsDcr(htlc.totalAmt)} · Fees {formatAtomsDcr(htlc.totalFees)}
                </div>
                {htlc.hops && htlc.hops.length > 0 && (
                  <ol className="text-xs space-y-1 list-decimal list-inside text-foreground/80">
                    {htlc.hops.map((hop, j) => (
                      <li key={j} className="font-mono">
                        {trunc(hop.pubKey, 8, 6)} <span className="text-muted-foreground">
                          fee {formatAtomsDcr(hop.feeAtoms)}
                        </span>
                      </li>
                    ))}
                  </ol>
                )}
              </div>
            ))}
          </div>
        </div>
      )}
    </Modal>
  );
};
