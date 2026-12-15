// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import type { ReactNode } from 'react';
import { AlertTriangle, CloudOff, Info, Layers, Loader2, Users, Wallet } from 'lucide-react';
import type { MixpoolRunning, MixpoolSnapshot } from '../../services/api';
import { RoundCountdown } from './RoundCountdown';
import { MixGroupList } from './MixGroupList';
import { MixRequestDetails } from './MixRequestDetails';
import { clockTime, fmtDcr, fmtDcrTrim, plural } from './format';

interface Props {
  // null until the first fetch lands.
  snapshot: MixpoolSnapshot | null;
  // The last fetch failed and there is no snapshot to show.
  failed: boolean;
  running: boolean;
}

const Note = ({ icon, children, busy }: { icon: ReactNode; children: ReactNode; busy?: boolean }) => (
  <div
    aria-busy={busy || undefined}
    className="flex items-start gap-3 p-4 rounded-lg bg-background/30 border border-border/30 text-sm text-muted-foreground"
  >
    <span className="mt-0.5 shrink-0" aria-hidden="true">
      {icon}
    </span>
    <div>{children}</div>
  </div>
);

// RunningRound shows the round still mixing; it goes once its requests drain.
const RunningRound = ({ running }: { running?: MixpoolRunning }) => {
  if (!running) return null;
  const yours = running.mine.requests;
  return (
    <div
      data-testid="running-round"
      className={`flex flex-wrap items-center gap-x-2 gap-y-1 px-4 py-2.5 rounded-lg border text-sm ${
        yours > 0 ? 'bg-primary/10 border-primary/40' : 'bg-background/30 border-border/40'
      }`}
    >
      <span className="relative flex h-2 w-2 shrink-0" aria-hidden="true">
        <span className="absolute inline-flex h-full w-full rounded-full bg-primary opacity-60 motion-safe:animate-ping" />
        <span className="relative inline-flex h-2 w-2 rounded-full bg-primary" />
      </span>
      <span className="text-foreground">
        {clockTime(running.epoch)} round is mixing: {plural(running.requests, 'request')}
        {yours > 0 && <span className="font-medium text-primary">, including {yours} of yours</span>}
      </span>
      {yours > 0 && <span className="text-xs text-muted-foreground">({fmtDcrTrim(running.mine.input)} DCR)</span>}
    </div>
  );
};

const YourCoins = ({ snapshot, running }: { snapshot: MixpoolSnapshot; running: boolean }) => {
  const { mine } = snapshot;
  return (
    <div
      data-testid="your-coins"
      className={`p-4 rounded-lg border space-y-1 ${mine.requests > 0 ? 'bg-primary/5 border-primary/30' : 'bg-background/40 border-border/40'}`}
    >
      <div className="flex items-center gap-2 text-xs uppercase tracking-wide text-muted-foreground">
        <Wallet className="h-3.5 w-3.5" aria-hidden="true" />
        Your coins waiting
      </div>
      {mine.requests > 0 ? (
        <>
          <p className="text-2xl font-semibold tabular-nums text-primary">
            {fmtDcr(mine.input)} <span className="text-base font-normal text-muted-foreground">DCR</span>
          </p>
          <p className="text-xs text-muted-foreground">
            {plural(mine.requests, 'request')}, {plural(mine.outputs, 'output')}
          </p>
        </>
      ) : (
        <p className="pt-1 text-sm text-muted-foreground">
          {running ? 'None right now.' : 'Start the mixer to queue your coins.'}
        </p>
      )}
    </div>
  );
};

const Body = ({ snapshot, failed, running }: Props) => {
  if (!snapshot || (!snapshot.available && snapshot.reason === 'loading')) {
    if (failed) {
      return (
        <Note icon={<CloudOff className="h-4 w-4" />}>Queue details are unavailable right now.</Note>
      );
    }
    return (
      <Note busy icon={<Loader2 className="h-4 w-4 motion-safe:animate-spin" />}>
        Reading the mixing queue…
      </Note>
    );
  }
  if (!snapshot.available) {
    if (snapshot.reason === 'unsupported') {
      return (
        <Note icon={<Info className="h-4 w-4" />}>
          <p>Mixing queue details need dcrd 2.2.</p>
          <p className="text-xs">Mixing itself still works with this dcrd.</p>
        </Note>
      );
    }
    if (snapshot.reason === 'error') {
      return (
        <Note icon={<AlertTriangle className="h-4 w-4" />}>
          <p>dcrd could not list the mixing queue.</p>
          {snapshot.error && <p className="text-xs break-words">{snapshot.error}</p>}
        </Note>
      );
    }
    return (
      <Note icon={<CloudOff className="h-4 w-4" />}>
        Queue details are unavailable: dcrd is not reachable right now.
      </Note>
    );
  }

  const { groups, totals, minPeers } = snapshot;
  return (
    <div className="space-y-5">
      <RunningRound running={snapshot.running} />
      <div className="grid gap-3 sm:grid-cols-2">
        <RoundCountdown nextEpoch={snapshot.nextEpoch} epochSeconds={snapshot.epochSeconds} />
        <YourCoins snapshot={snapshot} running={running} />
      </div>

      <div className="space-y-2">
        <div className="flex items-baseline justify-between gap-2">
          <h4 className="text-xs uppercase tracking-wide text-muted-foreground">Groups by amount</h4>
          <span className="text-xs text-muted-foreground">A group needs {minPeers} peers</span>
        </div>
        {groups.length === 0 ? (
          <Note icon={<Users className="h-4 w-4" />}>
            <p>Nothing is queued for the next round yet.</p>
            <p className="text-xs">Requests show up here as wallets queue coins for it.</p>
          </Note>
        ) : (
          <MixGroupList groups={groups} minPeers={minPeers} />
        )}
      </div>

      {groups.length > 0 && (
        <dl className="flex flex-wrap gap-x-6 gap-y-1 text-xs" data-testid="pool-totals" aria-label="Queued for the next round">
          {[
            ['Groups', String(groups.length)],
            ['Requests', String(totals.requests)],
            ['Outputs', String(totals.outputs)],
            ['Inputs', `${fmtDcrTrim(totals.input)} DCR`],
          ].map(([k, v]) => (
            <div key={k} className="flex gap-1.5">
              <dt className="text-muted-foreground">{k}</dt>
              <dd className="font-medium tabular-nums text-foreground">{v}</dd>
            </div>
          ))}
        </dl>
      )}

      {snapshot.requests && snapshot.requests.length > 0 && <MixRequestDetails requests={snapshot.requests} />}
    </div>
  );
};

export const MixQueuePanel = (props: Props) => {
  const updated = props.snapshot?.available ? new Date(props.snapshot.updatedAt) : null;
  return (
    <section aria-labelledby="mixqueue-title" className="rounded-xl bg-gradient-card border border-border/50">
      <div className="flex items-center justify-between gap-2 px-5 pt-5">
        <div className="flex items-center gap-2">
          <Layers className="h-4 w-4 text-primary" aria-hidden="true" />
          <h3 id="mixqueue-title" className="text-sm font-semibold">
            Mixing queue
          </h3>
        </div>
        {updated && !isNaN(updated.getTime()) && (
          <span className="text-xs text-muted-foreground">Updated {updated.toLocaleTimeString()}</span>
        )}
      </div>
      <div className="p-5">
        <Body {...props} />
      </div>
    </section>
  );
};
