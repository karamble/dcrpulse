// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { KeyboardEvent, useEffect, useId, useRef, useState } from 'react';
import { AlertCircle, AlertTriangle, CircleDot, ScrollText } from 'lucide-react';
import { Link } from 'react-router-dom';
import { MixerEvent, subscribeMixerEvents } from '../../services/api';

// Kept per source, so wallet log chatter never pushes out dashboard events.
export const MAX_EVENTS = 200;

type Tab = 'activity' | 'wallet';

const levelText = (level: MixerEvent['level']) =>
  level === 'error' ? 'text-destructive' : level === 'warn' ? 'text-warning' : 'text-muted-foreground';

const LevelIcon = ({ level }: { level: MixerEvent['level'] }) => {
  const cls = 'h-4 w-4 shrink-0 mt-0.5';
  if (level === 'error') return <AlertCircle className={`${cls} text-destructive`} role="img" aria-label="Error" />;
  if (level === 'warn') return <AlertTriangle className={`${cls} text-warning`} role="img" aria-label="Warning" />;
  return <CircleDot className={`${cls} text-primary/70`} aria-hidden="true" />;
};

const append = (prev: MixerEvent[], ev: MixerEvent): MixerEvent[] => {
  const next = [...prev, ev];
  if (next.length > MAX_EVENTS) next.splice(0, next.length - MAX_EVENTS);
  return next;
};

const time = (ts: string) => new Date(ts).toLocaleTimeString();

export const MixerEventLog = () => {
  const [activity, setActivity] = useState<MixerEvent[]>([]);
  const [walletLog, setWalletLog] = useState<MixerEvent[]>([]);
  const [tab, setTab] = useState<Tab>('activity');
  const baseId = useId();
  const tabRefs = useRef<Record<Tab, HTMLButtonElement | null>>({ activity: null, wallet: null });

  useEffect(() => {
    const cleanup = subscribeMixerEvents(
      (ev) => {
        if (ev.source === 'wallet') setWalletLog((prev) => append(prev, ev));
        else setActivity((prev) => append(prev, ev));
      },
      {
        // The stream replays its recent history on every connect, so start
        // from empty or a reconnect appends a second copy of the log.
        onOpen: () => {
          setActivity([]);
          setWalletLog([]);
        },
        onError: (err) => console.error('Mixer events WebSocket error:', err),
      },
    );
    return cleanup;
  }, []);

  const tabs: { key: Tab; label: string; count: number }[] = [
    { key: 'activity', label: 'Activity', count: activity.length },
    { key: 'wallet', label: 'Wallet log', count: walletLog.length },
  ];

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return;
    e.preventDefault();
    const next: Tab = tab === 'activity' ? 'wallet' : 'activity';
    setTab(next);
    tabRefs.current[next]?.focus();
  };

  // Newest first in both views.
  const shown = [...(tab === 'activity' ? activity : walletLog)].reverse();

  return (
    <section aria-labelledby={`${baseId}-title`} className="rounded-xl bg-gradient-card border border-border/50 overflow-hidden">
      <div className="flex flex-wrap items-center justify-between gap-3 px-5 pt-4 pb-3 border-b border-border/30">
        <div className="flex items-center gap-2">
          <ScrollText className="h-4 w-4 text-primary" aria-hidden="true" />
          <h3 id={`${baseId}-title`} className="text-sm font-semibold">
            Mixer events
          </h3>
        </div>
        <div role="tablist" aria-label="Event source" onKeyDown={onKeyDown} className="inline-flex p-0.5 rounded-lg bg-muted/20 border border-border/40">
          {tabs.map((t) => (
            <button
              key={t.key}
              ref={(el) => {
                tabRefs.current[t.key] = el;
              }}
              type="button"
              role="tab"
              id={`${baseId}-tab-${t.key}`}
              aria-selected={tab === t.key}
              aria-controls={`${baseId}-panel`}
              tabIndex={tab === t.key ? 0 : -1}
              onClick={() => setTab(t.key)}
              className={`px-3 py-1 rounded-md text-xs font-medium transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary/60 ${
                tab === t.key ? 'bg-background text-foreground shadow-sm' : 'text-muted-foreground hover:text-foreground'
              }`}
            >
              {t.label} <span className="tabular-nums text-muted-foreground">{t.count}</span>
            </button>
          ))}
        </div>
      </div>

      <div
        role="tabpanel"
        id={`${baseId}-panel`}
        aria-labelledby={`${baseId}-tab-${tab}`}
        tabIndex={0}
        className="max-h-72 overflow-y-auto px-5 py-2 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-primary/40"
      >
        {shown.length === 0 ? (
          <p className="py-6 text-center text-sm text-muted-foreground">
            {tab === 'activity' ? (
              'No mixer activity yet. Queue and round updates appear here.'
            ) : (
              <>
                No wallet log lines yet. For more detail, turn on mixer debug logging in{' '}
                <Link to="/wallet/settings/privacy" className="text-primary hover:underline">
                  privacy settings
                </Link>
                .
              </>
            )}
          </p>
        ) : tab === 'activity' ? (
          <ul className="divide-y divide-border/20" data-testid="activity-list">
            {shown.map((ev, i) => (
              <li key={`${ev.timestamp}-${i}`} className="flex items-start gap-3 py-2">
                <LevelIcon level={ev.level} />
                <p className={`flex-1 min-w-0 text-sm ${ev.level === 'info' ? 'text-foreground' : levelText(ev.level)}`}>
                  {ev.message}
                </p>
                <time dateTime={ev.timestamp} className="shrink-0 text-xs text-muted-foreground tabular-nums">
                  {time(ev.timestamp)}
                </time>
              </li>
            ))}
          </ul>
        ) : (
          <ul className="py-1 space-y-1 font-mono text-xs" data-testid="wallet-log-list">
            {shown.map((ev, i) => (
              <li key={`${ev.timestamp}-${i}`} className="flex gap-2">
                <time dateTime={ev.timestamp} className="text-muted-foreground shrink-0">
                  {time(ev.timestamp)}
                </time>
                <span className={`shrink-0 uppercase ${levelText(ev.level)}`}>{ev.level}</span>
                <span className="text-foreground break-all">{ev.message}</span>
              </li>
            ))}
          </ul>
        )}
      </div>
    </section>
  );
};
