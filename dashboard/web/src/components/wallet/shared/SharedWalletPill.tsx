// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useState } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import { ArrowUpFromLine, UserPlus } from 'lucide-react';
import type { MsigPendingItem, MsigPendingRequest } from '../../../services/msigApi';
import { AuthorAvatar } from '../../bisonrelay/AuthorAvatar';
import { useNow } from '../../privacy/useNow';
import { formatAtomsDcr } from '../../../utils/amounts';
import { formatDuration, timeAgo } from '../../../utils/date';
import { useMsigPending } from './msigPendingStore';

// Ids the user put off with Later, kept for this browser session.
export const MSIG_LATER_KEY = 'dcrpulse.msigLater';

const readLater = (): string[] => {
  try {
    const ids = JSON.parse(sessionStorage.getItem(MSIG_LATER_KEY) ?? '[]');
    return Array.isArray(ids) ? ids.filter((id) => typeof id === 'string') : [];
  } catch {
    return [];
  }
};

type Waiting =
  | { id: string; tempId: string; request: MsigPendingRequest; invite?: undefined }
  | { id: string; tempId: string; invite: MsigPendingItem; request?: undefined };

// The shared wallet whose page is open, if any.
const openWallet = (pathname: string): string | null => {
  const m = pathname.match(/^\/wallet\/shared\/([^/]+)\/?$/);
  if (!m) return null;
  try {
    return decodeURIComponent(m[1]);
  } catch {
    return m[1];
  }
};

// SharedWalletPill shows what waits on this user in the active wallet's shared
// wallets from any page: payment requests to approve first, then invitations.
// It only leads to the wallet's page, where approving shows the full summary
// and asks for the passphrase.
export const SharedWalletPill = () => {
  const { requests, items } = useMsigPending();
  const { pathname } = useLocation();
  const [later, setLater] = useState<string[]>(readLater);

  const all: Waiting[] = [
    ...requests.map((r) => ({ id: `request:${r.tempId}:${r.txid}`, tempId: r.tempId, request: r })),
    ...items
      .filter((i) => i.kind === 'invite' && !i.needsSwitch)
      .map((i) => ({ id: `invite:${i.tempId}`, tempId: i.tempId, invite: i })),
  ];
  const open = openWallet(pathname);
  const waiting = all.filter((w) => w.tempId !== open && !later.includes(w.id));
  if (waiting.length === 0) return null;

  // Later covers everything waiting now; anything that arrives after shows again.
  const putOff = () => {
    const ids = all.map((w) => w.id);
    const next = Array.from(new Set([...later.filter((id) => ids.includes(id)), ...waiting.map((w) => w.id)]));
    try {
      sessionStorage.setItem(MSIG_LATER_KEY, JSON.stringify(next));
    } catch {
      // Without storage, Later still lasts until the page reloads.
    }
    setLater(next);
  };

  return <WaitingCard first={waiting[0]} more={waiting.length - 1} onLater={putOff} />;
};

const WaitingCard = ({ first, more, onLater }: { first: Waiting; more: number; onLater: () => void }) => {
  const navigate = useNavigate();
  const now = useNow(30_000);
  const page = `/wallet/shared/${encodeURIComponent(first.tempId)}`;
  const r = first.request;
  const inv = first.invite;
  const who = r ? r.fromNick || 'A cosigner' : inv?.initiatorNick || 'A contact';
  const dueIn = r?.answerBy ? r.answerBy - Math.floor(now / 1000) : 0;

  return (
    <section
      aria-label={r ? 'Payment request' : 'Shared wallet invitation'}
      className="pointer-events-auto w-full overflow-hidden rounded-2xl bg-card text-card-foreground shadow-2xl ring-2 ring-primary/60 sm:w-80"
    >
      <div className="flex items-center gap-2 px-4 py-2.5 bg-primary text-primary-foreground">
        {r ? <ArrowUpFromLine className="h-4 w-4" /> : <UserPlus className="h-4 w-4" />}
        <span className="text-xs font-semibold">{r ? 'Payment request' : 'Shared wallet invitation'}</span>
        {more > 0 && <span className="ml-auto text-[11px] opacity-80">+{more} waiting</span>}
      </div>

      <div className="px-4 py-3 space-y-3">
        <div className="flex items-center gap-3">
          <AuthorAvatar uid={r?.fromUid ?? ''} nick={who} size="md" />
          <div className="min-w-0">
            <p className="text-sm font-semibold truncate">{who}</p>
            <p className="text-[11px] text-muted-foreground">
              {r ? `Received ${timeAgo(r.createdAt * 1000)}` : 'Invited you to a shared wallet'}
            </p>
          </div>
        </div>
        <div className="text-xs space-y-1">
          <p className="truncate">
            <span className="text-muted-foreground">Shared wallet </span>
            <span className="font-medium">{r ? r.label : inv?.label}</span>
          </p>
          {r ? (
            <>
              <p>
                <span className="text-muted-foreground">Pays out </span>
                <span className="font-semibold">{formatAtomsDcr(r.amountAtoms)}</span>
              </p>
              {dueIn > 0 && <p className="text-muted-foreground">Answer due in {formatDuration(dueIn)}</p>}
            </>
          ) : (
            inv && (
              <p className="text-muted-foreground">
                Any {inv.m} of {inv.n} members can spend.
              </p>
            )
          )}
        </div>

        <div className="grid grid-cols-2 gap-2">
          <button
            type="button"
            onClick={onLater}
            className="inline-flex min-h-[44px] items-center justify-center rounded-full border border-border/60 px-3 text-sm text-foreground transition-colors hover:bg-muted/30"
          >
            Later
          </button>
          <button
            type="button"
            onClick={() => navigate(r ? `${page}#payments` : page)}
            className="inline-flex min-h-[44px] items-center justify-center rounded-full bg-primary px-3 text-sm font-semibold text-primary-foreground transition-opacity hover:opacity-90"
          >
            Review
          </button>
        </div>
      </div>
    </section>
  );
};
