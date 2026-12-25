// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useEffect, useState } from 'react';
import { Bell } from 'lucide-react';
import { getAlertsSettings, saveAlertsSettings } from '../../services/api';
import { refreshAlertsSummary } from '../../hooks/useAlerts';
import { Toggle } from './Toggle';
import { CardHeader } from '../common/CardHeader';

const CATEGORIES: { key: string; label: string; description: string }[] = [
  { key: 'node', label: 'Node', description: 'dcrd unreachable, zero peers, stalled chain sync' },
  { key: 'wallet', label: 'Wallet', description: 'Incoming payments' },
  { key: 'staking', label: 'Staking', description: 'Ticket purchases, votes, misses, expiries, revocations' },
  { key: 'lightning', label: 'Lightning', description: 'Force-closed channels, peer connectivity' },
  { key: 'dex', label: 'DEX', description: 'Completed trades, bisonw connectivity' },
  { key: 'bisonrelay', label: 'Bison Relay', description: 'brclientd connectivity' },
  { key: 'system', label: 'System', description: 'Disk space on the data volumes' },
  {
    key: 'sharedwallet',
    label: 'Shared wallets',
    description:
      'Invitations, setup steps, payment requests, and payments sent, failed, expired or withdrawn',
  },
];

// AlertsSection is the per-category opt-out list. Disabled categories
// generate nothing at the source (the engine filters at raise time);
// disabling also resolves that category's active conditions. Already
// recorded entries stay until read.
export const AlertsSection = () => {
  const [disabled, setDisabled] = useState<Set<string>>(new Set());
  const [loaded, setLoaded] = useState(false);
  const [loadError, setLoadError] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  const loadSettings = async () => {
    setLoadError('');
    try {
      const s = await getAlertsSettings();
      setDisabled(new Set(s.disabled ?? []));
      setLoaded(true);
    } catch {
      setLoaded(false);
      setLoadError('Failed to load alert settings. Retry before changing toggles.');
    }
  };

  useEffect(() => {
    let cancelled = false;
    getAlertsSettings()
      .then((s) => {
        if (cancelled) return;
        setDisabled(new Set(s.disabled ?? []));
        setLoaded(true);
      })
      .catch(() => {
        if (cancelled) return;
        setLoaded(false);
        setLoadError('Failed to load alert settings. Retry before changing toggles.');
      });
    return () => {
      cancelled = true;
    };
  }, []);

  const toggle = async (key: string, enabled: boolean) => {
    if (!loaded || busy) return;
    const prev = disabled;
    const next = new Set(disabled);
    if (enabled) {
      next.delete(key);
    } else {
      next.add(key);
    }
    setDisabled(next);
    setBusy(true);
    setError('');
    try {
      await saveAlertsSettings({ schema: 1, disabled: Array.from(next) });
      refreshAlertsSummary();
    } catch {
      setError('Failed to save alert settings.');
      setDisabled(prev);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="p-6 rounded-xl bg-gradient-card border border-border/50 space-y-4">
      <CardHeader
        icon={Bell}
        title="Alerts"
        subtitle={
          <>
            Disabled categories stop producing alerts entirely; active conditions in a category
            resolve when it is turned off.
          </>
        }
      />
      {loadError && (
        <div className="flex items-center justify-between gap-3 text-sm text-destructive">
          <span>{loadError}</span>
          <button
            type="button"
            onClick={loadSettings}
            className="px-2.5 py-1 rounded border border-border text-foreground hover:bg-muted/50 text-xs"
          >
            Retry
          </button>
        </div>
      )}
      {error && <p className="text-sm text-destructive">{error}</p>}
      <div className="space-y-3">
        {CATEGORIES.map((c) => (
          <Toggle
            key={c.key}
            label={c.label}
            description={c.description}
            checked={!disabled.has(c.key)}
            disabled={!loaded || busy}
            onChange={(next) => toggle(c.key, next)}
          />
        ))}
      </div>
    </div>
  );
};
