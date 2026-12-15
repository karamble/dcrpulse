import { useEffect, useState } from 'react';
import { AlertCircle, ChevronDown } from 'lucide-react';
import type { LightningDecodedPayReq } from '../../../services/lightningApi';
import { useVisiblePoll } from '../../../hooks/useVisiblePoll';
import { formatAtomsDcr, isDcrAmountInput } from '../../../utils/amounts';
import { DetailRow } from '../DetailRow';

const trunc = (s: string, head = 10, tail = 8) =>
  s.length <= head + tail + 1 ? s : `${s.slice(0, head)}…${s.slice(-tail)}`;

const fmtExpiry = (endSec: number, nowMs: number): { text: string; expired: boolean } => {
  const endMs = endSec * 1000;
  const diff = endMs - nowMs;
  const abs = Math.abs(diff);
  const m = Math.floor(abs / 60000);
  const s = Math.floor((abs % 60000) / 1000);
  const h = Math.floor(m / 60);
  let label: string;
  if (h > 0) label = `${h}h ${m % 60}m`;
  else if (m > 0) label = `${m}m ${s}s`;
  else label = `${s}s`;
  return diff >= 0
    ? { text: `Expires in ${label}`, expired: false }
    : { text: `Expired ${label} ago`, expired: true };
};

interface Props {
  decoded: LightningDecodedPayReq;
  // amountText is the amount as typed; the parent converts it to atoms.
  amountText: string;
  onAmountTextChange: (text: string) => void;
  onExpiredChange: (expired: boolean) => void;
}

export const DecodedPayRequest = ({
  decoded,
  amountText,
  onAmountTextChange,
  onExpiredChange,
}: Props) => {
  const [now, setNow] = useState<number>(Date.now());
  const [showDetails, setShowDetails] = useState(false);

  useVisiblePoll(() => setNow(Date.now()), 1000);

  const expiryAt = decoded.timestamp + decoded.expiry;
  const expiryInfo = fmtExpiry(expiryAt, now);
  useEffect(() => {
    onExpiredChange(expiryInfo.expired);
  }, [expiryInfo.expired, onExpiredChange]);

  return (
    <div className="p-4 rounded-xl bg-background/40 border border-border/60 space-y-1">
      <div className="flex items-start justify-between gap-3 py-2 border-b border-border/40">
        <span className="text-xs uppercase tracking-wide text-muted-foreground shrink-0">Amount</span>
        {decoded.numAtoms > 0 ? (
          <span className="text-base font-semibold text-right">{formatAtomsDcr(decoded.numAtoms)}</span>
        ) : (
          <span className="flex items-center gap-2">
            <input
              type="text"
              inputMode="decimal"
              autoFocus
              value={amountText}
              onChange={(e) => {
                const v = e.target.value.trim();
                if (isDcrAmountInput(v)) onAmountTextChange(v);
              }}
              placeholder="0.00000000"
              className="w-40 px-3 py-1.5 rounded-lg bg-background border border-border text-foreground text-right focus:outline-none focus:border-primary"
            />
            <span className="text-sm text-muted-foreground">DCR</span>
          </span>
        )}
      </div>
      <DetailRow label="Destination" value={trunc(decoded.destination)} copyValue={decoded.destination} mono />
      <DetailRow
        label="Expiration"
        value={
          <span className={expiryInfo.expired ? 'text-destructive' : 'text-foreground'}>
            {expiryInfo.expired ? (
              <span className="inline-flex items-center gap-1">
                <AlertCircle className="h-3.5 w-3.5" /> {expiryInfo.text}
              </span>
            ) : (
              expiryInfo.text
            )}
          </span>
        }
      />
      {decoded.description && <DetailRow label="Description" value={decoded.description} />}
      <DetailRow
        label="Payment hash"
        value={trunc(decoded.paymentHash)}
        copyValue={decoded.paymentHash}
        mono
      />

      <div className="pt-2">
        <button
          type="button"
          onClick={() => setShowDetails((v) => !v)}
          className="inline-flex items-center gap-1 text-xs text-muted-foreground hover:text-foreground"
        >
          <ChevronDown
            className={`h-3.5 w-3.5 transition-transform ${showDetails ? 'rotate-180' : ''}`}
          />
          {showDetails ? 'Hide' : 'Show'} invoice details
        </button>
      </div>
      {showDetails && (
        <div className="pt-1">
          <DetailRow label="CLTV expiry" value={String(decoded.cltvExpiry)} />
          {decoded.fallbackAddr && (
            <DetailRow label="Fallback addr" value={decoded.fallbackAddr} mono />
          )}
          {decoded.paymentAddr && (
            <DetailRow label="Payment addr" value={trunc(decoded.paymentAddr)} mono />
          )}
        </div>
      )}
    </div>
  );
};
