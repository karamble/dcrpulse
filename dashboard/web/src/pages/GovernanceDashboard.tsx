// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useState, useEffect } from 'react';
import { TreasuryValueCard } from '../components/governance/TreasuryValueCard';
import { TreasuryPaymentsCard } from '../components/governance/TreasuryPaymentsCard';
import { TreasuryStats } from '../components/governance/TreasuryStats';
import { ActiveTreasuryVotes } from '../components/governance/ActiveTreasuryVotes';
import { TreasurySpendLimitCard } from '../components/governance/TreasurySpendLimitCard';
import type { TreasuryScanNote } from '../components/governance/TreasuryScanProgressBar';
import { useVisiblePoll } from '../hooks/useVisiblePoll';
import {
  BalanceSample,
  getTreasuryBalanceHistory,
  getTreasuryInfo,
  getTreasuryScanProgress,
  getTreasuryScanResults,
  triggerTreasuryScan,
  TreasuryScanKind,
  TreasuryScanProgress,
  TreasuryScanResults,
  TSpend,
} from '../services/treasuryApi';
import {
  applyFlowsResults,
  applyPaymentsResults,
  nextFlowsHeight,
  nextPaymentsHeight,
  syncWithSnapshot,
} from '../services/treasuryStorage';
import { useAlert, useConfirm } from '../components/common/DialogProvider';

// takeResults stores each part of a finished scan that continues the stored data.
const takeResults = (r: TreasuryScanResults) => {
  if (r.payments) applyPaymentsResults(r.payments);
  if (r.flows) applyFlowsResults(r.flows);
};

export const GovernanceDashboard = () => {
  const confirmAction = useConfirm();
  const showAlert = useAlert();
  // The running scan: its kind from the start, its progress once polled.
  const [scanKind, setScanKind] = useState<TreasuryScanKind | null>(null);
  const [scanProgress, setScanProgress] = useState<TreasuryScanProgress | null>(null);
  const [scanNote, setScanNote] = useState<TreasuryScanNote | null>(null);
  const [refreshTrigger, setRefreshTrigger] = useState(0);

  // One treasury fetch for the whole page. Each card used to poll this same
  // endpoint on its own timer, including in background tabs.
  const [treasuryBalance, setTreasuryBalance] = useState<number | null>(null);
  const [treasuryBalanceAtoms, setTreasuryBalanceAtoms] = useState<number | null>(null);
  const [activeTSpends, setActiveTSpends] = useState<TSpend[]>([]);
  const [treasuryLoaded, setTreasuryLoaded] = useState(false);
  const [balanceSeries, setBalanceSeries] = useState<BalanceSample[]>([]);

  useVisiblePoll(() => {
    getTreasuryInfo()
      .then((i) => {
        setTreasuryBalance(i.balance);
        setTreasuryBalanceAtoms(i.balanceAtoms);
        setActiveTSpends(i.activeTSpends ?? []);
      })
      .catch(() => {})
      .finally(() => setTreasuryLoaded(true));
  }, 60000);

  useEffect(() => {
    getTreasuryBalanceHistory().then(setBalanceSeries).catch(() => {});
  }, []);

  // Load the shipped snapshot, then take in a scan that finished while the
  // page was closed, or follow one still running.
  useEffect(() => {
    const initializeData = async () => {
      const snapshotResult = await syncWithSnapshot();
      if (!snapshotResult.success) {
        console.warn('Failed to sync with snapshot:', snapshotResult.error);
      }
      try {
        const progress = await getTreasuryScanProgress();
        if (progress.isScanning && progress.kind) {
          setScanKind(progress.kind);
          setScanProgress(progress);
        } else {
          takeResults(await getTreasuryScanResults());
        }
      } catch (error) {
        console.error('Failed to check scan status:', error);
      }
      setRefreshTrigger((prev) => prev + 1);
    };

    initializeData();
  }, []);

  // Follow the running scan; when it ends, store what it read. The results end
  // before a block a pass could not read, so the next refresh starts there.
  useEffect(() => {
    if (!scanKind) return;

    const interval = setInterval(async () => {
      try {
        const progress = await getTreasuryScanProgress();
        setScanProgress(progress);
        if (progress.isScanning) return;

        clearInterval(interval);
        try {
          takeResults(await getTreasuryScanResults());
        } catch (syncError) {
          console.error('Failed to take in the scan results:', syncError);
        }
        setScanNote({ kind: scanKind, text: progress.message, warn: (progress.failedBlocks ?? 0) > 0 });
        setScanKind(null);
        setScanProgress(null);
        setRefreshTrigger((prev) => prev + 1);
      } catch (error) {
        console.error('Failed to fetch scan progress:', error);
      }
    }, 1000);

    return () => clearInterval(interval);
  }, [scanKind]);

  const startScan = async (kind: TreasuryScanKind) => {
    if (scanKind) return;
    if (kind === 'flows') {
      const confirmed = await confirmAction({
        title: 'Refresh the treasury flows?',
        body:
          `Brings the payments up to date, then reads every block from ${nextFlowsHeight().toLocaleString()} ` +
          'to the current height for the block reward and contributions. It runs in the background and can take minutes.',
        confirmLabel: 'Refresh',
      });
      if (!confirmed) return;
    }
    setScanNote(null);
    try {
      const started = await triggerTreasuryScan(kind, nextPaymentsHeight(), nextFlowsHeight());
      if (started.upToDate) {
        setScanNote({ kind, text: 'Already up to date with the chain tip', warn: false });
        return;
      }
      setScanKind(kind);
    } catch (error) {
      console.error('Failed to start the treasury scan:', error);
      void showAlert({ title: 'Scan failed', body: error instanceof Error ? error.message : 'Failed to start scan.' });
    }
  };
  const scan = scanKind ? { kind: scanKind, progress: scanProgress } : null;

  return (
    <div className="space-y-6">
        {/* Statistics, charts + active votes (top) */}
        <TreasuryStats
          balanceAtoms={treasuryBalanceAtoms}
          series={balanceSeries}
          refreshKey={refreshTrigger}
          scan={scan}
          note={scanNote?.kind === 'flows' ? scanNote : null}
          onRefresh={() => void startScan('flows')}
        />
        <ActiveTreasuryVotes active={activeTSpends} loaded={treasuryLoaded} />
        <TreasurySpendLimitCard />

        {/* Treasury Cards */}
        <div className="grid grid-cols-1 lg:grid-cols-2 gap-6">
          <TreasuryValueCard balance={treasuryBalance} series={balanceSeries} />
          <TreasuryPaymentsCard
            refreshKey={refreshTrigger}
            scan={scan}
            note={scanNote?.kind === 'payments' ? scanNote : null}
            onRefresh={() => void startScan('payments')}
          />
        </div>
      </div>
  );
};

