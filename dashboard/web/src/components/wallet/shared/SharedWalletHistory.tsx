// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useCallback, useState } from 'react';
import { Link } from 'react-router-dom';
import { ArrowDownLeft, ArrowUpRight, History } from 'lucide-react';
import { AddressGroups } from '../../AddressGroups';
import { Alert } from '../../common/Alert';
import { CardHeader } from '../../common/CardHeader';
import { CopyButton } from '../../common/CopyButton';
import { Spinner } from '../../common/Spinner';
import { StatusBadge } from '../../common/StatusBadge';
import { useChainMode } from '../../../hooks/useChainMode';
import {
  MsigHistory,
  MsigHistoryEntry,
  MsigHistoryMember,
  getMsigHistory,
  msigMemberName,
} from '../../../services/msigApi';
import { formatAtomsDcr } from '../../../utils/amounts';
import { apiError } from '../../../utils/apiError';
import { timeAgo } from '../../../utils/date';
import { useMsigEvents } from './useMsigEvents';

// The newest entries shown before "Show all".
const FIRST = 5;

const PARTS: Record<string, string> = {
  proposed: 'You proposed this payment.',
  approved: 'You approved this payment.',
  signed: 'You signed this payment.',
  not_asked: 'You were not asked to approve this payment.',
  not_signed: 'You did not sign this payment.',
};

const nameOf = (m: MsigHistoryMember): string => (m.you ? 'you' : msigMemberName(m));

// joinNames lists names as "a", "a and b" or "a, b and c".
const joinNames = (names: string[]): string =>
  names.length <= 1 ? names.join('') : `${names.slice(0, -1).join(', ')} and ${names[names.length - 1]}`;

// whoLine says who proposed a payment and whose signatures it carries.
const whoLine = (e: MsigHistoryEntry): string => {
  const parts: string[] = [];
  if (e.proposer) {
    const p = nameOf(e.proposer);
    parts.push(`Proposed by ${p}.`);
  }
  if (e.signers && e.signers.length > 0) {
    parts.push(`Signed by ${joinNames(e.signers.map(nameOf))}.`);
  }
  return parts.join(' ');
};

const Row = ({ e, explorer }: { e: MsigHistoryEntry; explorer: boolean }) => {
  const sent = e.kind === 'sent';
  const outputs = e.outputs ?? [];
  const recipients = outputs.filter((o) => !o.isChange);
  const back = outputs.filter((o) => o.isChange);
  const who = sent ? whoLine(e) : '';
  return (
    <li className="p-4 rounded-lg bg-background/40 border border-border/40 space-y-2">
      <div className="flex items-start justify-between gap-3 flex-wrap">
        <div className="flex items-start gap-2 min-w-0">
          {sent ? (
            <ArrowUpRight className="h-4 w-4 mt-0.5 shrink-0 text-warning" aria-hidden="true" />
          ) : (
            <ArrowDownLeft className="h-4 w-4 mt-0.5 shrink-0 text-success" aria-hidden="true" />
          )}
          <div className="min-w-0">
            <p className="font-semibold">
              {sent ? 'Sent' : 'Received'} {formatAtomsDcr(e.amountAtoms)}
            </p>
            <p className="text-xs text-muted-foreground">{timeAgo(e.timestamp * 1000)}</p>
          </div>
        </div>
        {e.confirmations > 0 ? (
          <StatusBadge tone="success">
            {e.confirmations} confirmation{e.confirmations === 1 ? '' : 's'}
          </StatusBadge>
        ) : (
          <StatusBadge tone="warning">Unconfirmed</StatusBadge>
        )}
      </div>

      {sent ? (
        <ul className="text-xs space-y-1.5">
          {recipients.map((o, i) => (
            <li key={`to-${i}`} className="flex flex-wrap items-start justify-between gap-x-3 gap-y-1">
              <AddressGroups value={o.address} wrap className="min-w-0" />
              <span className="whitespace-nowrap">{formatAtomsDcr(o.atoms)}</span>
            </li>
          ))}
          {back.map((o, i) => (
            <li key={`back-${i}`} className="flex flex-wrap items-start justify-between gap-x-3 gap-y-1">
              <span className="min-w-0">
                <span className="block text-muted-foreground">Back to this wallet</span>
                <AddressGroups value={o.address} variant="change" wrap />
              </span>
              <span className="whitespace-nowrap">{formatAtomsDcr(o.atoms)}</span>
            </li>
          ))}
          {e.feeAtoms ? (
            <li className="flex justify-between gap-3 text-muted-foreground">
              <span>Network fee</span>
              <span className="whitespace-nowrap">{formatAtomsDcr(e.feeAtoms)}</span>
            </li>
          ) : null}
        </ul>
      ) : (
        <ul className="text-xs space-y-1">
          {outputs.map((o, i) => (
            <li key={`in-${i}`}>
              <AddressGroups value={o.address} wrap />
            </li>
          ))}
        </ul>
      )}

      {sent && (who || e.part) && (
        <p className="text-xs text-muted-foreground">
          {who}
          {who && e.part ? ' ' : ''}
          {e.part ? PARTS[e.part] : ''}
        </p>
      )}
      {e.note && <p className="text-sm break-words">{e.note}</p>}

      {explorer ? (
        <p className="text-[10px] font-mono text-muted-foreground break-all">
          <Link to={`/explorer/tx/${e.txid}`} className="hover:text-primary">
            {e.txid}
          </Link>
        </p>
      ) : (
        <p className="flex items-center gap-1 text-[10px] text-muted-foreground">
          <span className="shrink-0">Transaction ID</span>
          <span className="font-mono break-all">{e.txid}</span>
          <CopyButton text={e.txid} label="Copy transaction ID" iconOnly />
        </p>
      )}
    </li>
  );
};

// SharedWalletHistory lists every deposit and payment of a shared wallet,
// read from this wallet's own records, so it works on a full node and in SPV
// mode alike. The explorer link shows only where a full node runs.
export const SharedWalletHistory = ({ walletId }: { walletId: string }) => {
  const [history, setHistory] = useState<MsigHistory | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [all, setAll] = useState(false);
  const { mode, loading } = useChainMode();
  const explorer = !loading && mode !== 'spv';

  const load = useCallback(async () => {
    try {
      setHistory(await getMsigHistory(walletId));
      setErr(null);
    } catch (e: any) {
      setErr(apiError(e, 'Could not load the history'));
    }
  }, [walletId]);

  useMsigEvents(load, { pollMs: 60_000 });

  const entries = history?.entries ?? [];
  const shown = all ? entries : entries.slice(0, FIRST);

  return (
    <div className="p-6 rounded-xl bg-gradient-card border border-border/50 space-y-4">
      <CardHeader
        icon={History}
        title="History"
        subtitle="Deposits and payments of this shared wallet, from your own wallet's records."
        as="h2"
      />
      {err && <Alert tone="error">{err}</Alert>}
      {!history && !err && <Spinner className="h-4 w-4" label="Loading the history" />}
      {history && entries.length === 0 && (
        <p className="text-sm text-muted-foreground">
          No transactions yet. Deposits and payments of this shared wallet appear here.
        </p>
      )}
      {shown.length > 0 && (
        <ul className="space-y-3">
          {shown.map((e) => (
            <Row key={e.txid} e={e} explorer={explorer} />
          ))}
        </ul>
      )}
      {!all && entries.length > FIRST && (
        <button
          type="button"
          onClick={() => setAll(true)}
          className="px-3 py-1.5 rounded-lg border border-border hover:bg-muted/30 text-sm"
        >
          Show all ({entries.length})
        </button>
      )}
    </div>
  );
};
