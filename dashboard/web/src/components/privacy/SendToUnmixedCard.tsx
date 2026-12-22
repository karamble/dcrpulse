// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useEffect, useMemo, useRef, useState } from 'react';
import { AlertCircle, ArrowDown, Check, Send } from 'lucide-react';
import {
  AccountInfo,
  ConstructTransactionResponse,
  constructTransaction,
  getAccounts,
  getNextAddress,
} from '../../services/api';
import { nextAddressCache } from '../../services/nextAddressCache';
import { SendPassphraseModal } from '../wallet/SendPassphraseModal';
import { useLatestRequest } from '../../hooks/useLatestRequest';
import { formatAtoms, parseDcrAmount, validateDcrAmount } from '../../utils/amounts';
import { apiError } from '../../utils/apiError';
import { CollapsibleCard } from './CollapsibleCard';

const CONSTRUCT_DEBOUNCE_MS = 500;

interface Props {
  changeAccount: number;
}

// Collapsed by default; the form (and its address derivation) mounts on open.
export const SendToUnmixedCard = ({ changeAccount }: Props) => (
  <CollapsibleCard
    title="Send funds to the unmixed account"
    hint="Move coins from another account here so the mixer can mix them."
    icon={ArrowDown}
  >
    <SendToUnmixedForm changeAccount={changeAccount} />
  </CollapsibleCard>
);

const SendToUnmixedForm = ({ changeAccount }: Props) => {
  const [accounts, setAccounts] = useState<AccountInfo[]>([]);
  const [sourceAccount, setSourceAccount] = useState<number | null>(null);
  const [destAddress, setDestAddress] = useState<string | null>(null);
  const [deriveError, setDeriveError] = useState<string | null>(null);
  const [amount, setAmount] = useState('');
  const [sendAll, setSendAll] = useState(false);

  const [construct, setConstruct] = useState<ConstructTransactionResponse | null>(null);
  const [constructError, setConstructError] = useState<string | null>(null);
  const [constructing, setConstructing] = useState(false);

  const [modalOpen, setModalOpen] = useState(false);
  const [successTxHash, setSuccessTxHash] = useState<string | null>(null);
  const [deriveSeq, setDeriveSeq] = useState(0);
  const [topLevelError, setTopLevelError] = useState<string | null>(null);

  const constructTimerRef = useRef<number | null>(null);
  const constructReq = useLatestRequest();

  useEffect(() => {
    let cancelled = false;
    (async () => {
      try {
        const data = await getAccounts();
        if (cancelled) return;
        const visible = data
          .filter((a) =>
            a.accountName !== 'imported' &&
            a.accountNumber !== 2147483647 &&
            a.accountName !== 'mixed' &&
            a.accountName !== 'unmixed' &&
            !a.sharedWallet,
          )
          .sort((a, b) => a.accountNumber - b.accountNumber);
        setAccounts(visible);
        if (visible.length > 0) setSourceAccount(visible[0].accountNumber);
      } catch {
        // surface via constructError later if user tries to send
      }
    })();
    return () => {
      cancelled = true;
    };
  }, []);

  useEffect(() => {
    setDeriveError(null);
    const cached = nextAddressCache.get(changeAccount);
    if (cached) {
      setDestAddress(cached);
      return;
    }
    let cancelled = false;
    (async () => {
      try {
        const r = await getNextAddress(changeAccount);
        if (cancelled) return;
        nextAddressCache.set(changeAccount, 0, r.address);
        setDestAddress(r.address);
      } catch (err: any) {
        if (cancelled) return;
        setDeriveError(apiError(err, 'Failed to derive unmixed address'));
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [changeAccount, deriveSeq]);

  const amountError = sendAll ? null : validateDcrAmount(amount);
  const amountAtoms = sendAll ? 0 : parseDcrAmount(amount).atoms;

  const formReady = useMemo(() => {
    return (
      sourceAccount !== null &&
      destAddress !== null &&
      (sendAll || (!amountError && amountAtoms > 0))
    );
  }, [sourceAccount, destAddress, amountError, amountAtoms, sendAll]);

  useEffect(() => {
    // Any change to the form supersedes a build still in flight.
    const current = constructReq.start();
    if (constructTimerRef.current) window.clearTimeout(constructTimerRef.current);
    setConstructError(null);
    setConstructing(false);
    if (!formReady || sourceAccount === null || destAddress === null) {
      setConstruct(null);
      return;
    }
    constructTimerRef.current = window.setTimeout(async () => {
      setConstructing(true);
      try {
        const resp = await constructTransaction({
          sourceAccount,
          address: destAddress,
          amountAtoms,
          sendAll,
        });
        if (current()) setConstruct(resp);
      } catch (err: any) {
        if (!current()) return;
        setConstructError(apiError(err, 'Failed to construct transaction'));
        setConstruct(null);
      } finally {
        if (current()) setConstructing(false);
      }
    }, CONSTRUCT_DEBOUNCE_MS);
    return () => {
      if (constructTimerRef.current) window.clearTimeout(constructTimerRef.current);
    };
  }, [formReady, sourceAccount, destAddress, amountAtoms, sendAll, constructReq]);

  // The dialog and the Send guard use the built transaction's amount (outputs
  // minus change), so they always match what gets signed.
  const builtAmountAtoms = construct ? construct.outputsTotalAtoms - construct.changeAtoms : null;

  const handleSuccess = (txHash: string) => {
    // Cached address has just been consumed on-chain - drop both the cache and
    // component state so clicking "Send another" derives a fresh index.
    nextAddressCache.invalidate(changeAccount);
    setDestAddress(null);
    setSuccessTxHash(txHash);
    setModalOpen(false);
    setAmount('');
    setSendAll(false);
    setConstruct(null);
  };

  if (successTxHash) {
    return (
      <div className="py-2 text-center space-y-3">
        <div className="inline-flex items-center justify-center w-12 h-12 rounded-full bg-success/10 border border-success/30">
          <Check className="h-6 w-6 text-success" />
        </div>
        <p className="font-semibold">Funds sent to unmixed account</p>
        <p className="font-mono text-xs break-all text-muted-foreground">{successTxHash}</p>
        <button
          onClick={() => {
            setSuccessTxHash(null);
            setDeriveSeq((n) => n + 1);
          }}
          className="px-4 py-2 rounded-lg bg-muted/20 hover:bg-muted/30 transition-colors text-sm"
        >
          Send another
        </button>
      </div>
    );
  }

  return (
    <div className="space-y-4">
      {deriveError && (
        <div className="flex items-start gap-2 text-sm text-destructive">
          <AlertCircle className="h-4 w-4 mt-0.5 shrink-0" />
          <span>{deriveError}</span>
        </div>
      )}

      {accounts.length === 0 ? (
        <p className="text-sm text-muted-foreground">No source accounts available.</p>
      ) : (
        <div className="space-y-3">
          <div>
            <label className="block text-xs text-muted-foreground mb-1">From account</label>
            <select
              value={sourceAccount ?? ''}
              onChange={(e) => {
                setSourceAccount(Number(e.target.value));
                setConstruct(null);
              }}
              className="w-full px-3 py-2 rounded-lg bg-background border border-border text-foreground text-sm focus:outline-none focus:border-primary"
            >
              {accounts.map((a) => (
                <option key={a.accountNumber} value={a.accountNumber}>
                  {a.accountName} ({a.spendableBalance.toFixed(4)} DCR)
                </option>
              ))}
            </select>
          </div>

          <div>
            <div className="flex items-center justify-between mb-1">
              <label className="block text-xs text-muted-foreground">Amount (DCR)</label>
              <label className="flex items-center gap-2 text-xs text-muted-foreground">
                <input
                  type="checkbox"
                  checked={sendAll}
                  onChange={(e) => {
                    setSendAll(e.target.checked);
                    setConstruct(null);
                  }}
                  className="accent-primary"
                />
                Send all
              </label>
            </div>
            <input
              type="text"
              inputMode="decimal"
              value={sendAll ? '' : amount}
              onChange={(e) => setAmount(e.target.value)}
              disabled={sendAll}
              placeholder={sendAll ? 'Entire spendable balance' : '0.00000000'}
              className={`w-full px-3 py-2 rounded-lg bg-background border text-foreground text-sm focus:outline-none disabled:opacity-50 ${
                !sendAll && amountError && amount ? 'border-destructive' : 'border-border focus:border-primary'
              }`}
            />
            {!sendAll && amountError && amount && (
              <p className="mt-1 text-xs text-destructive">{amountError}</p>
            )}
          </div>
        </div>
      )}

      {(constructing || construct || constructError) && (
        <div className="p-3 rounded-lg bg-background border border-border text-sm space-y-1">
          {constructing ? (
            <p className="text-muted-foreground text-xs">Building transaction…</p>
          ) : constructError ? (
            <div className="flex items-start gap-2 text-xs text-destructive">
              <AlertCircle className="h-3.5 w-3.5 mt-0.5 shrink-0" />
              <span>{constructError}</span>
            </div>
          ) : construct ? (
            <>
              <div className="flex justify-between text-xs">
                <span className="text-muted-foreground">Network fee</span>
                <span>{formatAtoms(construct.feeAtoms)} DCR</span>
              </div>
              <div className="flex justify-between text-xs">
                <span className="text-muted-foreground">UTXO value used</span>
                <span>{formatAtoms(construct.inputsTotalAtoms)} DCR</span>
              </div>
              <div className="flex justify-between text-xs">
                <span className="text-muted-foreground">Change returned</span>
                <span>{formatAtoms(construct.changeAtoms)} DCR</span>
              </div>
              <div className="flex justify-between text-xs">
                <span className="text-muted-foreground">Total debited</span>
                <span className="font-semibold">{formatAtoms(construct.totalDebitedAtoms)} DCR</span>
              </div>
            </>
          ) : null}
        </div>
      )}

      {topLevelError && (
        <div className="flex items-start gap-2 text-sm text-destructive">
          <AlertCircle className="h-4 w-4 mt-0.5 shrink-0" />
          <span>{topLevelError}</span>
        </div>
      )}

      <div className="flex justify-end">
        <button
          onClick={() => {
            setTopLevelError(null);
            setModalOpen(true);
          }}
          disabled={
            !construct ||
            constructing ||
            sourceAccount === null ||
            (!sendAll && builtAmountAtoms !== null && amountAtoms !== builtAmountAtoms)
          }
          className="px-4 py-2 rounded-lg bg-gradient-primary text-white font-semibold text-sm transition inline-flex items-center gap-2 disabled:opacity-50 disabled:cursor-not-allowed"
        >
          <Send className="h-4 w-4" />
          Send to unmixed
        </button>
      </div>

      {construct && sourceAccount !== null && destAddress && (
        <SendPassphraseModal
          isOpen={modalOpen}
          sourceAccount={sourceAccount}
          recipient={destAddress}
          amountAtoms={builtAmountAtoms ?? 0}
          feeAtoms={construct.feeAtoms}
          unsignedTxHex={construct.unsignedTxHex}
          onClose={() => setModalOpen(false)}
          onSuccess={handleSuccess}
          onWatchOnly={(msg) => {
            setModalOpen(false);
            setTopLevelError(msg);
          }}
        />
      )}
    </div>
  );
};
