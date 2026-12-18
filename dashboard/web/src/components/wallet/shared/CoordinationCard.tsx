// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useCallback, useEffect, useId, useRef, useState } from 'react';
import { QRCodeSVG } from 'qrcode.react';
import { ArrowDownToLine, ArrowLeftRight, ArrowUpFromLine, Check, Hourglass, QrCode } from 'lucide-react';
import { Alert } from '../../common/Alert';
import { CardHeader } from '../../common/CardHeader';
import { CopyButton } from '../../common/CopyButton';
import { useMsigEvents } from './useMsigEvents';
import { MsigImportForm } from './MsigImportForm';
import {
  MsigImportResult,
  MsigManualFrame,
  MsigWallet,
  getMsigOutbox,
  importMsigFrame,
  markMsigDelivered,
  msigFrameTypeLabel,
  msigMemberName,
  msigWaitingFor,
} from '../../../services/msigApi';
import { apiError } from '../../../utils/apiError';
import { downloadBlob } from '../../../utils/files';

// A frame small enough for one scannable QR; larger ones use the file.
const qrLimit = 1800;

// CoordinationCard is the whole manual transport in one place: outbound
// frames wait here as per-cosigner hand-over cards, and inbound frames
// are pasted or opened here, attributed to whoever handed them over.
export const CoordinationCard = ({
  wallet,
  refreshKey,
  onChanged,
}: {
  wallet: MsigWallet;
  // refreshKey changes when the page refreshes, which reloads the hand-over list.
  refreshKey?: number;
  onChanged: () => void;
}) => {
  const [frames, setFrames] = useState<MsigManualFrame[]>([]);
  const [qrFor, setQrFor] = useState<string | null>(null);
  // Attribution is deliberately unsticky: it IS the sender identity, so
  // every import must name its courier anew.
  const [fromUid, setFromUid] = useState('');
  const [err, setErr] = useState<string | null>(null);
  const fromId = useId();

  const load = useCallback(async () => {
    try {
      setFrames(await getMsigOutbox(wallet.tempId));
    } catch {
      // The card lives on a page that already surfaces wallet errors.
    }
  }, [wallet.tempId]);

  useMsigEvents(load, { pollMs: 30_000 });

  const seenKey = useRef(refreshKey);
  useEffect(() => {
    if (refreshKey === seenKey.current) return;
    seenKey.current = refreshKey;
    load();
  }, [refreshKey, load]);

  const done = async (f: MsigManualFrame) => {
    try {
      await markMsigDelivered(wallet.tempId, f.mid, f.toUid);
      await load();
    } catch (e: any) {
      setErr(apiError(e, 'Could not update the message'));
    }
  };

  const describeOutcome = (res: MsigImportResult, from: string): string => {
    const what = msigFrameTypeLabel(res.type).toLowerCase();
    switch (res.outcome) {
      case 'processed':
        return `Imported the ${what} from ${from}.`;
      case 'duplicate':
        return `This ${what} was already imported.`;
      default:
        return `The ${what} did not apply; it may be stale.`;
    }
  };

  const runImport = async (body: string) => {
    const res = await importMsigFrame({ body, id: wallet.tempId, fromUid });
    const from = wallet.peers.find((p) => p.uid === fromUid);
    setFromUid('');
    await load();
    onChanged();
    return describeOutcome(res, msigMemberName(from ?? { uid: fromUid }));
  };

  const waiting = msigWaitingFor(wallet);
  const byPeer = new Map<string, MsigManualFrame[]>();
  for (const f of frames) {
    byPeer.set(f.toUid, [...(byPeer.get(f.toUid) ?? []), f]);
  }

  return (
    <div className="p-6 rounded-xl bg-gradient-card border border-border/50 space-y-5">
      <CardHeader
        icon={ArrowLeftRight}
        title="Coordination"
        as="h2"
        subtitle="This wallet exchanges its messages by hand. Deliver each message below to its cosigner over any channel you trust, and import whatever they hand back."
      />

      {byPeer.size > 0 && (
        <div className="space-y-3">
          {[...byPeer.entries()].map(([uid, items]) => (
            <div key={uid} className="p-4 rounded-lg bg-background border border-border/50 space-y-3">
              <p className="text-sm font-medium flex items-center gap-2">
                <ArrowUpFromLine className="h-4 w-4 text-primary" />
                Hand to {msigMemberName({ uid, nick: items[0].toNick })}
              </p>
              {items.map((f) => (
                <div key={`${f.mid}:${f.toUid}`} className="space-y-2">
                  <p className="text-xs text-muted-foreground">{msigFrameTypeLabel(f.type)}</p>
                  <div className="flex items-center gap-2 flex-wrap">
                    <CopyButton text={f.body} label="Copy message" />
                    <button
                      type="button"
                      onClick={() => downloadBlob(f.body, `${wallet.label}-${f.type}.msig.txt`, 'text/plain')}
                      className="px-3 py-1.5 rounded-lg border border-border hover:bg-muted/30 text-sm inline-flex items-center gap-2"
                    >
                      <ArrowDownToLine className="h-4 w-4" />
                      Save as file
                    </button>
                    {f.body.length <= qrLimit && (
                      <button
                        type="button"
                        onClick={() => setQrFor(qrFor === `${f.mid}:${f.toUid}` ? null : `${f.mid}:${f.toUid}`)}
                        className="px-3 py-1.5 rounded-lg border border-border hover:bg-muted/30 text-sm inline-flex items-center gap-2"
                      >
                        <QrCode className="h-4 w-4" />
                        QR
                      </button>
                    )}
                    <button
                      type="button"
                      onClick={() => done(f)}
                      className="px-3 py-1.5 rounded-lg border border-border hover:bg-muted/30 text-sm inline-flex items-center gap-2 text-muted-foreground"
                    >
                      <Check className="h-4 w-4" />
                      Mark as handed over
                    </button>
                  </div>
                  {qrFor === `${f.mid}:${f.toUid}` && (
                    <div className="p-3 bg-white rounded-lg w-fit" aria-hidden="true">
                      <QRCodeSVG value={f.body} size={256} level="M" />
                    </div>
                  )}
                </div>
              ))}
            </div>
          ))}
        </div>
      )}
      {byPeer.size === 0 && (
        <p className="text-sm text-muted-foreground">Nothing waiting to be handed over.</p>
      )}

      {waiting.length > 0 && (
        <div className="space-y-1">
          <p className="text-sm font-medium flex items-center gap-2">
            <Hourglass className="h-4 w-4 text-primary" aria-hidden="true" />
            Waiting for
          </p>
          <ul className="text-sm text-muted-foreground space-y-1">
            {waiting.map((w, i) => (
              <li key={`${w.uid}:${i}`}>
                <span className="text-foreground">{w.name}</span>: {w.what}
              </li>
            ))}
          </ul>
        </div>
      )}

      <div className="space-y-2">
        <p className="text-sm font-medium flex items-center gap-2">
          <ArrowDownToLine className="h-4 w-4 text-primary" />
          Import a message
        </p>
        <MsigImportForm
          label="Coordination message"
          placeholder="Paste a --msig[...]-- coordination message..."
          ready={fromUid !== ''}
          errorFallback="Could not import the message"
          onImport={runImport}
          attribution={
            <>
              <label htmlFor={fromId} className="sr-only">
                Who handed you this message
              </label>
              <select
                id={fromId}
                value={fromUid}
                onChange={(e) => setFromUid(e.target.value)}
                className="px-2 py-2 rounded-lg bg-background border border-border text-sm focus:outline-none focus:border-primary"
              >
                <option value="" disabled>
                  Who handed you this?
                </option>
                {wallet.peers.map((p) => (
                  <option key={p.uid} value={p.uid}>
                    From {msigMemberName(p)}
                  </option>
                ))}
              </select>
            </>
          }
        />
        {err && (
          <Alert tone="error" size="sm">
            {err}
          </Alert>
        )}
      </div>
    </div>
  );
};

export default CoordinationCard;
