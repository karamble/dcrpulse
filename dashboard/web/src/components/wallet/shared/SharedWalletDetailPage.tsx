// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useCallback, useEffect, useState } from 'react';
import { Link, useLocation, useParams } from 'react-router-dom';
import { ArrowLeft, Download, ListChecks, QrCode, RefreshCw, Users, Wallet, XCircle } from 'lucide-react';
import { KeyEnds } from '../../AddressGroups';
import { ConfirmRosterCard } from './ConfirmRosterCard';
import { CoordinationCard } from './CoordinationCard';
import { InviteActions } from './InviteActions';
import { KeySetFingerprint } from './KeySetFingerprint';
import { ReceiveCard } from './ReceiveCard';
import { SharedWalletHistory } from './SharedWalletHistory';
import { SetupProgress } from './SetupProgress';
import { useMsigEvents } from './useMsigEvents';
import {
  MsigDetail,
  cancelMsigRound,
  getMsigBackup,
  getMsigDetail,
  msigFailReason,
  msigMemberName,
  msigMemberState,
  msigStatusLabel,
  refreshMsig,
} from '../../../services/msigApi';
import { getBisonrelayStatus } from '../../../services/bisonrelayApi';
import { useVisiblePoll } from '../../../hooks/useVisiblePoll';
import { ProposalComposePanel } from './ProposalComposePanel';
import { ProposalList } from './ProposalList';
import { formatAtoms, formatAtomsDcr, toDcr } from '../../../utils/amounts';
import { apiError } from '../../../utils/apiError';
import { downloadBlob } from '../../../utils/files';
import { toYMDTime } from '../../../utils/date';
import { Alert } from '../../common/Alert';
import { useConfirm } from '../../common/DialogProvider';
import { BigAmount } from '../../common/BigAmount';
import { CardHeader } from '../../common/CardHeader';
import { Spinner } from '../../common/Spinner';
import { StatusBadge } from '../../common/StatusBadge';
import { shorten } from '../../../utils/text';


// backupFileName names the card file after the wallet, keeping only safe characters.
export const backupFileName = (label: string): string => {
  const safe = label.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '');
  return `shared-wallet-${safe || 'wallet'}-backup-card.json`;
};

// SETTLING are the setup states after this member signed, while the words are compared.
const SETTLING = new Set(['activating', 'attested', 'pending_import']);

// SharedWalletDetailPage shows one shared wallet: its setup, funds,
// payments, cosigners and backup card.
export const SharedWalletDetailPage = () => {
  const { id = '' } = useParams();
  const [detail, setDetail] = useState<MsigDetail | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [refreshing, setRefreshing] = useState(false);
  // Bumped by Refresh so the Coordination card reloads its hand-over list too.
  const [refreshKey, setRefreshKey] = useState(0);
  const [brReady, setBrReady] = useState(true);
  const { hash } = useLocation();
  const confirm = useConfirm();

  const load = useCallback(async () => {
    try {
      setDetail(await getMsigDetail(id));
      setErr(null);
    } catch (e: any) {
      setErr(apiError(e, 'Could not load this shared wallet'));
    }
  }, [id]);

  useMsigEvents(load, { pollMs: 30_000 });

  // A link to a card on this page, such as #coordination, scrolls to it once loaded.
  const loaded = detail !== null;
  useEffect(() => {
    if (!loaded || !hash) return;
    document.getElementById(hash.slice(1))?.scrollIntoView?.({ block: 'start' });
  }, [hash, loaded]);

  // Only the active wallet's Bison Relay identity is online, so the relay is
  // checked for a relay-coordinated wallet of the active wallet that is still live.
  const watchRelay =
    !!detail &&
    detail.isActiveWallet &&
    detail.record.transport !== 'manual' &&
    detail.record.status !== 'failed' &&
    detail.record.status !== 'declined';
  const checkRelay = useCallback(async () => {
    try {
      setBrReady((await getBisonrelayStatus()).stage === 'ready');
    } catch {
      setBrReady(false);
    }
  }, []);
  useVisiblePoll(checkRelay, 30_000, { enabled: watchRelay });

  const manualRefresh = async () => {
    if (refreshing) return;
    setRefreshing(true);
    try {
      await refreshMsig();
      await load();
      setRefreshKey((k) => k + 1);
      if (watchRelay) await checkRelay();
    } catch (e: any) {
      setErr(apiError(e, 'Refresh failed'));
    } finally {
      setRefreshing(false);
    }
  };

  const backup = async () => {
    if (busy) return;
    setBusy(true);
    try {
      const card = await getMsigBackup(id);
      downloadBlob(JSON.stringify(card, null, 2), backupFileName(detail?.record.label ?? ''), 'application/json');
      await load();
    } catch (e: any) {
      setErr(apiError(e, 'Could not export the backup'));
    } finally {
      setBusy(false);
    }
  };

  const cancel = async () => {
    if (busy) return;
    const ok = await confirm({
      title: `Cancel the setup of ${detail?.record.label ?? 'this shared wallet'}?`,
      body: 'Every invited cosigner is told it is cancelled. To try again you start a new shared wallet.',
      confirmLabel: 'Cancel setup',
      cancelLabel: 'Keep waiting',
      tone: 'danger',
    });
    if (!ok) return;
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
    return err ? (
      <Alert tone="error">{err}</Alert>
    ) : (
      <div role="status" className="flex items-center gap-2 text-sm text-muted-foreground">
        <Spinner className="h-4 w-4" /> Loading...
      </div>
    );
  }

  const rec = detail.record;
  const active = rec.status === 'active';
  // Signing, receiving and paying all need this record's own wallet to be the active one.
  const canAct = detail.isActiveWallet;
  const checkpoint = rec.status === 'reviewing' || rec.status === 'confirming';
  const ended = rec.status === 'failed' || rec.status === 'declined';
  const fingerprint = detail.keySetFingerprint ?? [];
  const proposals = Object.values(rec.proposals ?? {}).sort((a, b) => b.createdAt - a.createdAt);
  const awaitingApproval = proposals.some((p) => p.status === 'incoming');
  const utxos = detail.utxos ?? [];
  const committedAtoms = utxos.filter((u) => u.locked).reduce((sum, u) => sum + u.atoms, 0);

  return (
    <div className="space-y-6">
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
            {rec.m} of {rec.n} signatures - {msigStatusLabel(rec.status, { needsSwitch: !canAct })}
          </p>
        </div>
        <button
          type="button"
          onClick={manualRefresh}
          disabled={refreshing}
          title="Check for coordination messages"
          className="px-3 py-2 rounded-lg border border-border hover:bg-muted/30 text-sm inline-flex items-center gap-2 disabled:opacity-50"
        >
          <RefreshCw className={`h-4 w-4 ${refreshing ? 'animate-spin' : ''}`} />
          Refresh
        </button>
        {active && canAct && (
          <button
            type="button"
            onClick={backup}
            disabled={busy}
            className="px-3 py-2 rounded-lg border border-border hover:bg-muted/30 text-sm inline-flex items-center gap-2 disabled:opacity-50"
          >
            <Download className="h-4 w-4" />
            Download backup card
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
            Cancel setup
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

      {watchRelay && !brReady && (
        <Alert
          tone="warning"
          action={
            <Link
              to="/br"
              className="px-3 py-1.5 rounded-lg border border-border hover:bg-muted/30 text-sm whitespace-nowrap"
            >
              Open Bison Relay
            </Link>
          }
        >
          Bison Relay is not connected. Messages to your cosigners wait until it is.
        </Alert>
      )}

      {err && <Alert tone="error">{err}</Alert>}

      {active && canAct && awaitingApproval && (
        <Alert
          tone="warning"
          title="A payment needs your approval"
          action={
            <Link
              to="#payments"
              className="px-3 py-1.5 rounded-lg border border-border hover:bg-muted/30 text-sm whitespace-nowrap"
            >
              Review
            </Link>
          }
        >
          Check what it pays before you approve or decline it.
        </Alert>
      )}

      {active && canAct && !rec.backupExportedAt && (
        <Alert
          tone="info"
          title="Download the backup card"
          action={
            <button
              type="button"
              onClick={backup}
              disabled={busy}
              className="px-3 py-1.5 rounded-lg border border-border hover:bg-muted/30 text-sm whitespace-nowrap disabled:opacity-50"
            >
              Download backup card
            </button>
          }
        >
          Your seed alone cannot recover this shared wallet. The card holds its key set and every
          member's signature over it. Keep it with your seed backup. It cannot spend, but anyone who
          has it can see this wallet's balance and history on the chain.
        </Alert>
      )}

      {canAct && rec.pendingRescan && (
        <Alert tone="info" role="status">
          Searching the chain for this wallet's payments. The balance may be incomplete until this
          finishes.
        </Alert>
      )}

      {rec.failReason && (
        <Alert tone="error" size="lg" icon={null}>{msigFailReason(rec.failReason)}</Alert>
      )}

      {active && rec.address && canAct && (
        <div className="grid grid-cols-1 gap-4 lg:grid-cols-5">
          <div className="lg:col-span-3">
            {detail.receive ? (
              <ReceiveCard walletId={rec.tempId} receive={detail.receive} m={rec.m} n={rec.n} />
            ) : (
              <div className="p-6 rounded-xl bg-gradient-card border border-border/50">
                <CardHeader icon={QrCode} title="Receive" as="h2" className="mb-4" />
                <p className="text-sm text-muted-foreground">
                  The receive address did not load. Refresh the page to try again.
                </p>
              </div>
            )}
          </div>

          <div className="p-6 rounded-xl bg-gradient-card border border-border/50 lg:col-span-2">
            <CardHeader icon={Wallet} title="Funds" as="h2" className="mb-4" />
            <p className="text-3xl font-bold">
              <BigAmount amount={toDcr(detail.balanceAtoms)} extraClassName="text-lg opacity-60" /> DCR
            </p>
            <p className="text-sm text-muted-foreground mt-1">
              {(detail.utxos ?? []).length} unspent output
              {(detail.utxos ?? []).length === 1 ? '' : 's'}
            </p>
            {committedAtoms > 0 && (
              <p className="text-xs text-warning mt-1">
                {formatAtomsDcr(committedAtoms)} committed to pending payments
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
                              <StatusBadge tone="warning" size="xs" title="Reserved by a pending payment">
                                committed
                              </StatusBadge>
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

      {active && canAct && <SharedWalletHistory walletId={rec.tempId} />}

      {!active && !ended && (
        <div className="p-6 rounded-xl bg-gradient-card border border-border/50 space-y-4">
          <CardHeader icon={ListChecks} title="Setup" as="h2" />
          <SetupProgress rec={rec} canAct={canAct} />
          {rec.status === 'invited' && canAct && (
            <InviteActions
              tempId={rec.tempId}
              label={rec.label}
              inviter={msigMemberName(rec.peers.find((p) => p.uid === rec.initiatorUid) ?? rec.peers[0] ?? {}) || 'the sender'}
              manual={rec.transport === 'manual'}
              onChanged={load}
            />
          )}
          {detail.setupExpiresAt ? (
            <p className="text-xs text-muted-foreground">
              Setup must finish by {toYMDTime(detail.setupExpiresAt * 1000)}.
            </p>
          ) : null}
          <p className="text-sm text-muted-foreground">
            Receive addresses appear once every cosigner has confirmed their key. Do not
            send funds before then.
          </p>
        </div>
      )}

      {checkpoint && (
        <ConfirmRosterCard rec={rec} fingerprint={fingerprint} canAct={canAct} onDone={load} />
      )}

      {active && canAct && (
        <ProposalComposePanel
          wallet={rec}
          spendableAtoms={detail.balanceAtoms - committedAtoms}
          expiry={{ blocks: detail.requestExpiryBlocks, blockSeconds: detail.blockSeconds }}
          onProposed={load}
        />
      )}

      {active && (
        <div id="payments" className="space-y-3 scroll-mt-4">
          <h2 className="text-sm font-medium">Payments</h2>
          <ProposalList
            wallet={rec}
            proposals={proposals}
            canAct={canAct}
            chain={{ tipHeight: detail.tipHeight, blockSeconds: detail.blockSeconds }}
            onChanged={load}
          />
        </div>
      )}

      {rec.transport === 'manual' && !ended && (
        <div id="coordination" className="scroll-mt-4">
          <CoordinationCard wallet={rec} refreshKey={refreshKey} onChanged={load} />
        </div>
      )}

      <div className="p-6 rounded-xl bg-gradient-card border border-border/50">
        <CardHeader icon={Users} title="Cosigners" as="h2" className="mb-4" />
        <ul className="space-y-2 text-sm">
          <li className="flex items-center justify-between gap-3 py-2 border-b border-border/50">
            <span className="min-w-0">
              <span className="block truncate">
                You
                {rec.role === 'initiator' && <span className="text-muted-foreground"> (initiator)</span>}
              </span>
              {rec.ownHd && (
                <span className="block text-xs text-muted-foreground truncate">
                  <KeyEnds value={rec.ownHd.xpub} />
                </span>
              )}
            </span>
            <span className="text-xs text-muted-foreground whitespace-nowrap">
              {msigMemberState({ xpub: rec.ownHd?.xpub, attestSig: rec.ownAttest })}
            </span>
          </li>
          {rec.peers.map((p) => (
            <li key={p.uid} className="flex items-center justify-between gap-3 py-2 border-b border-border/50 last:border-0">
              <span className="min-w-0">
                <span className="block truncate">
                  {msigMemberName(p)}
                  {p.uid === rec.initiatorUid && <span className="text-muted-foreground"> (initiator)</span>}
                </span>
                {p.xpub ? (
                  <span className="block text-xs text-muted-foreground truncate">
                    <KeyEnds value={p.xpub} />
                  </span>
                ) : (
                  <span className="block text-xs font-mono text-muted-foreground truncate">
                    {shorten(p.uid, 16, 0)}
                  </span>
                )}
              </span>
              <span className="text-xs text-muted-foreground whitespace-nowrap">
                {msigMemberState(p)}
                {p.reason ? ` - ${p.reason}` : ''}
              </span>
            </li>
          ))}
        </ul>
        {!checkpoint && fingerprint.length > 0 && (
          <div className="mt-4">
            <KeySetFingerprint
              words={fingerprint}
              note={
                active
                  ? 'Read these words out when a cosigner asks to compare.'
                  : SETTLING.has(rec.status)
                    ? 'Compare these words with every cosigner now. They must match word for word.'
                    : undefined
              }
            />
          </div>
        )}
      </div>
    </div>
  );
};

export default SharedWalletDetailPage;
