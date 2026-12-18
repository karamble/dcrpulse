// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useCallback, useEffect, useState } from 'react';
import { Link, useParams } from 'react-router-dom';
import { AlertCircle, ArrowLeft, Download, Loader2, XCircle } from 'lucide-react';
import { KeyEnds } from '../../AddressGroups';
import { ConfirmRosterCard } from './ConfirmRosterCard';
import { useBisonrelayLive } from '../../bisonrelay/BisonrelayLiveProvider';
import { CoordinationCard } from './CoordinationCard';
import { KeySetFingerprint } from './KeySetFingerprint';
import { ReceiveCard } from './ReceiveCard';
import {
  MsigDetail,
  cancelMsigRound,
  getMsigBackup,
  getMsigDetail,
  msigPeerLabel,
  msigStatusLabel,
} from '../../../services/msigApi';
import { ProposalComposePanel } from './ProposalComposePanel';
import { ProposalList } from './ProposalList';
import { formatAtoms } from '../../../utils/amounts';
import { apiError } from '../../../utils/apiError';
import { downloadBlob } from '../../../utils/files';
import { Alert } from '../../common/Alert';
import { shorten } from '../../../utils/text';


// SharedWalletDetailPage shows one multisig wallet: its address, funds,
// cosigner states and backup card.
export const SharedWalletDetailPage = () => {
  const { id = '' } = useParams();
  const [detail, setDetail] = useState<MsigDetail | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const { addListener } = useBisonrelayLive();

  const load = useCallback(async () => {
    try {
      setDetail(await getMsigDetail(id));
      setErr(null);
    } catch (e: any) {
      setErr(apiError(e, 'Could not load this shared wallet'));
    }
  }, [id]);

  useEffect(() => {
    load();
  }, [load]);

  // Reload on the frame's arrival AND on the engine's commit
  // (msig-state); the arrival event alone races the engine and would
  // render the pre-frame state. Debounced so a burst fetches once.
  useEffect(() => {
    let timer: ReturnType<typeof setTimeout> | null = null;
    const remove = addListener((evt) => {
      if (evt.type !== 'msig' && evt.type !== 'msig-state') return;
      if (timer) clearTimeout(timer);
      timer = setTimeout(load, 300);
    });
    return () => {
      if (timer) clearTimeout(timer);
      remove();
    };
  }, [addListener, load]);

  const backup = async () => {
    if (busy) return;
    setBusy(true);
    try {
      const card = await getMsigBackup(id);
      downloadBlob(JSON.stringify(card, null, 2), `shared-wallet-${detail?.record.label || id}.json`, 'application/json');
    } catch (e: any) {
      setErr(apiError(e, 'Could not export the backup'));
    } finally {
      setBusy(false);
    }
  };

  const cancel = async () => {
    if (busy) return;
    setBusy(true);
    try {
      await cancelMsigRound(id);
      await load();
    } catch (e: any) {
      setErr(apiError(e, 'Could not cancel'));
    } finally {
      setBusy(false);
    }
  };

  if (!detail) {
    return (
      <div className="p-6">
        <div className="flex items-center gap-2 text-sm text-muted-foreground">
          {err ? (
            <span className="flex items-start gap-2 text-destructive">
              <AlertCircle className="h-4 w-4 mt-0.5 shrink-0" />
              {err}
            </span>
          ) : (
            <>
              <Loader2 className="h-4 w-4 animate-spin" /> Loading...
            </>
          )}
        </div>
      </div>
    );
  }

  const rec = detail.record;
  const active = rec.status === 'active';
  // Signing, receiving and paying all need this record's own wallet to be the active one.
  const canAct = detail.isActiveWallet;
  const checkpoint = rec.status === 'reviewing' || rec.status === 'confirming';
  const fingerprint = detail.keySetFingerprint ?? [];
  const proposals = Object.values(rec.proposals ?? {}).sort((a, b) => b.createdAt - a.createdAt);

  return (
    <div className="p-6 space-y-6">
      <div className="flex items-center gap-3 flex-wrap">
        <Link
          to="/wallet/shared"
          className="px-3 py-2 rounded-lg border border-border hover:bg-muted/30 text-sm inline-flex items-center gap-2"
        >
          <ArrowLeft className="h-4 w-4" />
          Shared wallets
        </Link>
        <div className="flex-1 min-w-0">
          <h1 className="text-2xl font-bold truncate">{rec.label}</h1>
          <p className="text-sm text-muted-foreground">
            {rec.m} of {rec.n} signatures - {msigStatusLabel(rec.status)}
          </p>
        </div>
        {active && canAct && (
          <button
            type="button"
            onClick={backup}
            disabled={busy}
            className="px-3 py-2 rounded-lg border border-border hover:bg-muted/30 text-sm inline-flex items-center gap-2 disabled:opacity-50"
          >
            <Download className="h-4 w-4" />
            Backup card
          </button>
        )}
        {canAct && rec.role === 'initiator' && rec.status === 'inviting' && (
          <button
            type="button"
            onClick={cancel}
            disabled={busy}
            className="px-3 py-2 rounded-lg border border-border hover:bg-muted/30 text-sm inline-flex items-center gap-2 disabled:opacity-50"
          >
            <XCircle className="h-4 w-4" />
            Cancel round
          </button>
        )}
      </div>

      {!canAct && (
        <Alert
          tone="warning"
          title={`This shared wallet belongs to wallet ${detail.walletName}`}
          action={
            <Link
              to="/wallet/select"
              className="px-3 py-1.5 rounded-lg border border-border hover:bg-muted/30 text-sm whitespace-nowrap"
            >
              Switch wallet
            </Link>
          }
        >
          Switch to it to confirm, receive, send or approve payments.
        </Alert>
      )}

      {err && (
        <div className="flex items-start gap-2 text-sm text-destructive">
          <AlertCircle className="h-4 w-4 mt-0.5 shrink-0" />
          <span>{err}</span>
        </div>
      )}

      {rec.failReason && (
        <Alert tone="error" size="lg" icon={null}>{rec.failReason}</Alert>
      )}

      {active && rec.address && canAct && (
        <div className="grid gap-4 lg:grid-cols-5">
          <div className="lg:col-span-3">
            {detail.receive ? (
              <ReceiveCard walletId={rec.tempId} receive={detail.receive} m={rec.m} n={rec.n} />
            ) : (
              <div className="p-6 rounded-xl bg-gradient-card border border-border/50">
                <p className="text-sm font-medium mb-3">Receive</p>
                <p className="text-sm text-muted-foreground">
                  The receive address did not load. Refresh the page to try again.
                </p>
              </div>
            )}
          </div>

          <div className="p-6 rounded-xl bg-gradient-card border border-border/50 lg:col-span-2">
            <p className="text-sm font-medium mb-3">Funds</p>
            <p className="text-3xl font-bold">{formatAtoms(detail.balanceAtoms)} DCR</p>
            <p className="text-sm text-muted-foreground mt-1">
              {(detail.utxos ?? []).length} unspent output
              {(detail.utxos ?? []).length === 1 ? '' : 's'}
            </p>
            {(detail.utxos ?? []).some((u) => u.locked) && (
              <p className="text-xs text-warning mt-1">
                {formatAtoms(
                  (detail.utxos ?? [])
                    .filter((u) => u.locked)
                    .reduce((sum, u) => sum + u.atoms, 0),
                )}{' '}
                DCR committed to pending payments
              </p>
            )}
            {(detail.utxos ?? []).length > 0 && (
              <div className="mt-4 overflow-x-auto">
                <table className="w-full text-xs">
                  <thead className="text-muted-foreground">
                    <tr>
                      <th className="text-left font-medium py-1">Address</th>
                      <th className="text-right font-medium py-1">Amount</th>
                      <th className="text-right font-medium py-1">Confirmations</th>
                    </tr>
                  </thead>
                  <tbody>
                    {(detail.utxos ?? []).map((u) => (
                      <tr key={`${u.txid}:${u.vout}`} className="border-t border-border/50">
                        <td className="py-1 max-w-[16rem]" title={`${u.txid}:${u.vout}`}>
                          <span className="flex items-center gap-2 min-w-0">
                            <span className="font-mono truncate">
                              {shorten((u.address || u.txid))}
                            </span>
                            {u.locked && (
                              <span
                                className="px-1.5 py-0.5 rounded-full border border-warning/40 bg-warning/10 text-warning text-[10px] font-semibold whitespace-nowrap"
                                title="Reserved by a pending payment"
                              >
                                committed
                              </span>
                            )}
                          </span>
                        </td>
                        <td className="py-1 text-right">{formatAtoms(u.atoms)}</td>
                        <td className="py-1 text-right">{u.confirmations}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </div>
        </div>
      )}

      {checkpoint && (
        <ConfirmRosterCard rec={rec} fingerprint={fingerprint} canAct={canAct} onDone={load} />
      )}

      {!active && !checkpoint && (
        <div className="p-6 rounded-xl bg-gradient-card border border-border/50">
          <p className="text-sm text-muted-foreground">
            Receive addresses appear once every cosigner has confirmed their key. Do not
            send funds before then.
          </p>
        </div>
      )}

      {active && canAct && (
        <ProposalComposePanel wallet={rec} onProposed={load} />
      )}

      {active && (
        <div className="space-y-3">
          <p className="text-sm font-medium">Payments</p>
          <ProposalList wallet={rec} proposals={proposals} canAct={canAct} onChanged={load} />
        </div>
      )}

      {rec.transport === 'manual' && !['declined', 'failed', 'cancelled'].includes(rec.status) && (
        <CoordinationCard wallet={rec} onChanged={load} />
      )}

      <div className="p-6 rounded-xl bg-gradient-card border border-border/50">
        <p className="text-sm font-medium mb-3">Cosigners</p>
        <ul className="space-y-2 text-sm">
          <li className="flex items-center justify-between gap-3 py-2 border-b border-border/50">
            <span className="min-w-0">
              <span className="block truncate">You</span>
              {rec.ownHd && (
                <span className="block text-xs text-muted-foreground truncate">
                  <KeyEnds value={rec.ownHd.xpub} />
                </span>
              )}
            </span>
            <span className="text-xs text-muted-foreground whitespace-nowrap">
              {rec.role === 'initiator' ? 'Initiator' : 'Cosigner'}
            </span>
          </li>
          {rec.peers.map((p) => (
            <li key={p.uid} className="flex items-center justify-between gap-3 py-2 border-b border-border/50 last:border-0">
              <span className="min-w-0">
                <span className="block truncate">{p.nick || p.uid.slice(0, 12)}</span>
                {p.xpub ? (
                  <span className="block text-xs text-muted-foreground truncate">
                    <KeyEnds value={p.xpub} />
                  </span>
                ) : (
                  <span className="block text-xs font-mono text-muted-foreground truncate">
                    {p.uid.slice(0, 16)}
                  </span>
                )}
              </span>
              <span className="text-xs text-muted-foreground whitespace-nowrap">
                {msigPeerLabel(p.state)}
                {p.reason ? ` - ${p.reason}` : ''}
              </span>
            </li>
          ))}
        </ul>
        {!checkpoint && fingerprint.length > 0 && (
          <div className="mt-4">
            <KeySetFingerprint words={fingerprint} note="Read these words out when a cosigner asks to compare." />
          </div>
        )}
      </div>
    </div>
  );
};

export default SharedWalletDetailPage;
