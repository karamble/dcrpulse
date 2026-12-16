// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Network } from 'lucide-react';
import { getChainMode, setChainMode, type ChainModeStatus } from '../../services/api';
import { apiError } from '../../utils/apiError';
import { resetChainModeCache } from '../../hooks/useChainMode';
import { Alert } from '../common/Alert';
import { useConfirm } from '../common/DialogProvider';

type Mode = ChainModeStatus['mode'];

const OPTIONS: { mode: Mode; title: string; body: string }[] = [
  {
    mode: 'full',
    title: 'Full node',
    body: 'Everything, including the block explorer, treasury, node pages and agenda vote progress. Needs the whole chain on disk (about 24 GB) and hours for the first sync.',
  },
  {
    mode: 'spv',
    title: 'SPV',
    body: 'Wallet, staking, Lightning, DEX, Bison Relay and mixing, ready in minutes without the chain. No block explorer, treasury or node pages.',
  },
];

// SyncModeCard switches the stack between a full node and SPV. Switching to SPV
// restarts the wallet, so it then takes the user to the wallet page, where the
// wallet reopens (asking for its passphrase if it has one).
export const SyncModeCard = ({ redirectDelayMs = 1500 }: { redirectDelayMs?: number }) => {
  const confirm = useConfirm();
  const navigate = useNavigate();
  const [status, setStatus] = useState<ChainModeStatus | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  useEffect(() => {
    let alive = true;
    const load = () =>
      getChainMode()
        .then((s) => alive && setStatus(s))
        .catch(() => {});
    void load();
    const id = setInterval(() => void load(), 15000);
    return () => {
      alive = false;
      clearInterval(id);
    };
  }, []);

  const choose = async (mode: Mode) => {
    if (!status || busy || status.mode === mode) return;
    const ok = await confirm(
      mode === 'spv'
        ? {
            title: 'Switch to SPV?',
            body: "The wallet, Lightning and the DEX restart. You'll land on the wallet page: open the wallet if it asks for its passphrase, then unlock Lightning and the DEX.",
            confirmLabel: 'Switch to SPV',
          }
        : {
            title: 'Switch to the full node?',
            body: 'The node fetches the blocks it is missing. Your wallet stays on SPV until the node has caught up, then moves over by itself.',
            confirmLabel: 'Switch to full node',
          },
    );
    if (!ok) return;
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const next = await setChainMode(mode);
      resetChainModeCache();
      setStatus(next);
      if (mode === 'full' && !next.handover) {
        setNotice('Full node active. The wallet now syncs from your node.');
      }
      if (mode === 'spv') {
        setTimeout(() => navigate('/wallet'), redirectDelayMs);
      }
    } catch (err) {
      setError(apiError(err, 'Could not change the sync mode'));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="p-4 rounded-lg bg-muted/10 border border-border/50 space-y-3">
      <div>
        <div className="flex items-center gap-2 mb-1">
          <Network className="h-4 w-4 text-primary" />
          <span className="font-medium">Sync mode</span>
        </div>
        <p className="text-sm text-muted-foreground">
          How this box follows the Decred chain. Applies to every wallet.
        </p>
      </div>
      <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
        {OPTIONS.map((o) => {
          const active = status?.mode === o.mode;
          return (
            <button
              key={o.mode}
              type="button"
              onClick={() => void choose(o.mode)}
              disabled={!status || busy}
              aria-pressed={active}
              className={`text-left p-3 rounded-lg border transition-colors disabled:cursor-not-allowed ${
                active ? 'border-primary bg-primary/10' : 'border-border/50 hover:border-primary/40 disabled:opacity-60'
              }`}
            >
              <div className="font-medium text-sm">
                {o.title}
                {active && <span className="ml-2 text-xs text-primary">Active</span>}
              </div>
              <p className="text-xs text-muted-foreground mt-1">{o.body}</p>
            </button>
          );
        })}
      </div>
      {busy && <Alert tone="info" size="sm">Switching the sync mode. This can take a minute…</Alert>}
      {status?.mode === 'full' && status.handover && (
        <Alert tone="info" size="sm">
          Your wallet uses SPV until the node has caught up, then moves to the full node by itself.
        </Alert>
      )}
      {notice && <Alert tone="success" size="sm">{notice}</Alert>}
      {error && <Alert tone="error" size="sm">{error}</Alert>}
    </div>
  );
};
