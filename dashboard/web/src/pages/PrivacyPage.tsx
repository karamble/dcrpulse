// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useChainMode } from '../hooks/useChainMode';
import { NeedsFullNode } from '../components/common/FullNodeGate';
import { useCallback, useRef, useState } from 'react';
import {
  AccountInfo,
  MixRound,
  MixpoolSnapshot,
  PrivacyStatus,
  getAccounts,
  getAutobuyerStatus,
  getMixpool,
  getMixpoolHistory,
  getPrivacyStatus,
} from '../services/api';
import { useVisiblePoll } from '../hooks/useVisiblePoll';
import { PrivacySetupCard } from '../components/privacy/PrivacySetupCard';
import { MixerHeader } from '../components/privacy/MixerHeader';
import { MixerControls } from '../components/privacy/MixerControls';
import { AutobuyerConflict } from '../components/privacy/AutobuyerConflict';
import { MixerBalanceCards } from '../components/privacy/MixerBalanceCards';
import { MixQueuePanel } from '../components/privacy/MixQueuePanel';
import { MixRoundHistory } from '../components/privacy/MixRoundHistory';
import { MixerEventLog } from '../components/privacy/MixerEventLog';
import { SendToUnmixedCard } from '../components/privacy/SendToUnmixedCard';
import { MixerDetails } from '../components/privacy/MixerDetails';
import { deriveMixerState } from '../components/privacy/mixerState';
import { useWalletReady } from '../hooks/useWalletReady';
import { WalletSyncGate } from '../components/common/WalletSyncGate';
import { WatchOnlyGate } from '../components/common/WatchOnlyGate';
import { Alert } from '../components/common/Alert';

// The backend refreshes the mixpool every 15 s and keeps rounds in memory.
const POOL_POLL_MS = 10000;
const HISTORY_POLL_MS = 60000;

export const PrivacyPage = () => {
  const [status, setStatus] = useState<PrivacyStatus | null>(null);
  const [accounts, setAccounts] = useState<AccountInfo[]>([]);
  // The autobuyer and the mixer both spend the mixed account, so the mixer
  // can't start while the autobuyer runs; polled with the privacy status.
  const [autobuyerRunning, setAutobuyerRunning] = useState(false);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [pool, setPool] = useState<MixpoolSnapshot | null>(null);
  const [poolFailed, setPoolFailed] = useState(false);
  const [rounds, setRounds] = useState<MixRound[] | null>(null);
  const lastEpoch = useRef(0);
  const wallet = useWalletReady();

  const load = useCallback(async () => {
    try {
      const [s, a, ab] = await Promise.all([
        getPrivacyStatus(),
        getAccounts(),
        getAutobuyerStatus().catch(() => null),
      ]);
      setStatus(s);
      setAccounts(a);
      setAutobuyerRunning(!!ab?.running);
      setError(null);
    } catch (err: any) {
      if (err?.response?.status === 503) {
        setError('Wallet is not loaded yet.');
      } else {
        setError('Failed to load privacy status');
      }
    } finally {
      setLoading(false);
    }
  }, []);

  const loadRounds = useCallback(async () => {
    try {
      setRounds(await getMixpoolHistory());
    } catch {
      setRounds((prev) => prev ?? []);
    }
  }, []);

  const loadPool = useCallback(async () => {
    try {
      const snap = await getMixpool();
      setPool(snap);
      setPoolFailed(false);
      // A new round just closed the previous one; pick it up now.
      if (snap.available && lastEpoch.current !== 0 && snap.nextEpoch !== lastEpoch.current) loadRounds();
      if (snap.available) lastEpoch.current = snap.nextEpoch;
    } catch {
      setPoolFailed(true);
    }
  }, [loadRounds]);

  const configured = !!status?.configured;
  // The mixpool view reads dcrd's mixpool, which SPV mode does not run; mixing
  // itself goes on through the wallet's peers.
  const { mode: chainMode } = useChainMode();
  const spv = chainMode === 'spv';
  useVisiblePoll(load, 5000);
  useVisiblePoll(loadPool, POOL_POLL_MS, { enabled: configured && !spv });
  useVisiblePoll(loadRounds, HISTORY_POLL_MS, { enabled: configured && !spv });

  const accountFor = (n: number | undefined) =>
    n === undefined ? undefined : accounts.find((a) => a.accountNumber === n);

  if (wallet.isWatchOnly) {
    return <WatchOnlyGate feature="Privacy mixing" />;
  }

  const running = !!status?.mixerRunning;
  const mixerState = deriveMixerState({ running, autobuyerRunning, snapshot: pool });
  const epochSeconds = pool?.epochSeconds ?? 0;
  const minPeers = pool?.minPeers ?? 0;
  // Without dcrd 2.2 there is no history to show; the queue panel says why.
  const showHistory = !(pool?.reason === 'unsupported' && (rounds?.length ?? 0) === 0);

  return (
    <div className="space-y-5">
      {error && (
        <Alert tone="error" size="lg">{error}</Alert>
      )}

      {loading ? (
        <div className="p-12 rounded-xl bg-gradient-card border border-border/50 text-center text-muted-foreground">
          Loading privacy status…
        </div>
      ) : !configured || !status ? (
        wallet.ready ? (
          <PrivacySetupCard onConfigured={load} />
        ) : (
          <WalletSyncGate feature="Privacy" message={wallet.message} progress={wallet.progress} />
        )
      ) : (
        <>
          <MixerHeader
            state={mixerState}
            epochSeconds={epochSeconds}
            minPeers={minPeers}
            controls={<MixerControls running={running} autobuyerRunning={autobuyerRunning} onChanged={load} />}
          />

          {!running && autobuyerRunning && <AutobuyerConflict onStopped={load} />}

          {status.lastError && !running && (
            <Alert tone="error">Last error: {status.lastError}</Alert>
          )}

          <MixerBalanceCards
            unmixed={accountFor(status.changeAccount)}
            mixed={accountFor(status.mixedAccount)}
            running={running}
          />

          {spv ? (
            <NeedsFullNode feature="The mixpool view" />
          ) : (
            <>
              <MixQueuePanel snapshot={pool} failed={poolFailed} running={running} />
              {showHistory && <MixRoundHistory rounds={rounds} epochSeconds={epochSeconds} />}
            </>
          )}

          <MixerEventLog />

          {status.mixedAccount !== undefined && status.changeAccount !== undefined && (
            <>
              <SendToUnmixedCard changeAccount={status.changeAccount} />
              <MixerDetails
                mixedAccount={status.mixedAccount}
                changeAccount={status.changeAccount}
                epochSeconds={epochSeconds}
                minPeers={minPeers}
              />
            </>
          )}
        </>
      )}
    </div>
  );
};
