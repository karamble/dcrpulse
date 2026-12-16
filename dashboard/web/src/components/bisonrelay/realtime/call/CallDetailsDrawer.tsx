// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useEffect, useState, type ReactNode } from 'react';
import { Coins } from 'lucide-react';
import type { RTDTSession } from '../../../../services/bisonrelayApi';

export interface CallStats {
  packetsSent: number;
  packetsInbound: number;
  livePeers: number;
  allowanceRefreshes: number;
  allowanceAddedMatoms: number;
  lastRefreshAt: number | null;
  rttMs: number | null;
}

const CounterTile = ({ label, value, hint }: { label: string; value: number; hint?: string }) => (
  <div className="rounded-lg border border-border/50 bg-background/40 p-3">
    <div className="text-[10px] text-muted-foreground uppercase tracking-wide">{label}</div>
    <div className="text-xl font-semibold text-foreground tabular-nums mt-0.5">{value}</div>
    {hint && <div className="text-[10px] text-muted-foreground mt-0.5">{hint}</div>}
  </div>
);

// AllowanceTile shows last refresh delta + how long ago the BR server
// top-up landed. We can't show a true bar because BR doesn't expose the
// current remaining allowance balance.
const AllowanceTile = ({
  refreshes,
  addedMatoms,
  lastRefreshAt,
}: {
  refreshes: number;
  addedMatoms: number;
  lastRefreshAt: number | null;
}) => {
  const [, force] = useState(0);
  // Re-render every 5s so the "X ago" label freshens.
  useEffect(() => {
    const id = setInterval(() => force((n) => n + 1), 5000);
    return () => clearInterval(id);
  }, []);
  const dcr = addedMatoms / 1e11;
  const since = lastRefreshAt
    ? Math.max(0, Math.floor((Date.now() - lastRefreshAt) / 1000))
    : null;
  const sinceStr =
    since === null
      ? 'awaiting first refresh'
      : since < 60
        ? `${since}s ago`
        : since < 3600
          ? `${Math.floor(since / 60)}m ago`
          : `${Math.floor(since / 3600)}h ago`;
  return (
    <div className="rounded-lg border border-border/50 bg-background/40 p-3">
      <div className="text-[10px] text-muted-foreground uppercase tracking-wide flex items-center gap-1">
        <Coins className="h-3 w-3" /> Allowance
      </div>
      <div className="text-xl font-semibold text-foreground tabular-nums mt-0.5">
        {refreshes > 0 ? `+${dcr.toFixed(5).replace(/0+$/, '').replace(/\.$/, '')} DCR` : 'None yet'}
      </div>
      <div className="text-[10px] text-muted-foreground mt-0.5">{sinceStr}</div>
    </div>
  );
};

const Row = ({ label, children }: { label: string; children: ReactNode }) => (
  <div className="flex items-start justify-between gap-3 py-1.5">
    <dt className="text-xs text-muted-foreground shrink-0">{label}</dt>
    <dd className="text-xs text-foreground text-right min-w-0 break-words">{children}</dd>
  </div>
);

// CallDetailsDrawer is the technical side of the call: link quality, packet
// counters, the allowance Bison Relay tops up, and which session this is.
export const CallDetailsDrawer = ({
  rv,
  session,
  connection,
  stats,
}: {
  rv: string;
  session: RTDTSession | null;
  connection: string;
  stats: CallStats;
}) => (
  <div className="space-y-3 p-3">
    <dl className="divide-y divide-border/30">
      <Row label="Connection">{connection}</Row>
      <Row label="Round trip to the relay">
        <span className="tabular-nums">
          {stats.rttMs !== null ? `${Math.round(stats.rttMs)}ms` : 'No sample yet'}
        </span>
      </Row>
    </dl>
    <div className="grid grid-cols-2 gap-2">
      <CounterTile label="Sent (out)" value={stats.packetsSent} hint="opus packets" />
      <CounterTile
        label="Received"
        value={stats.packetsInbound}
        hint={`${stats.livePeers} active peer${stats.livePeers === 1 ? '' : 's'}`}
      />
      <div className="col-span-2">
        <AllowanceTile
          refreshes={stats.allowanceRefreshes}
          addedMatoms={stats.allowanceAddedMatoms}
          lastRefreshAt={stats.lastRefreshAt}
        />
      </div>
    </div>
    <dl className="divide-y divide-border/30">
      {session?.description && <Row label="Room">{session.description}</Row>}
      {session && (
        <Row label="Capacity">
          {session.members.length} of {session.size}
        </Row>
      )}
      <Row label="Session">
        <span className="font-mono text-[10px] break-all">{rv}</span>
      </Row>
    </dl>
  </div>
);
