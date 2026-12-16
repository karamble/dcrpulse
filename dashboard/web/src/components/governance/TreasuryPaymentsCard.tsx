// Copyright (c) 2015-2025 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useState, useEffect } from 'react';
import { timeAgo } from '../../utils/date';
import { shorten } from '../../utils/text';
import { 
  CheckCircle2,
  Coins,
  Download,
  RefreshCw,
  Upload,
  Trash2
} from 'lucide-react';
import { 
  getTreasuryStats, 
  exportTreasuryData,
  importTreasuryData,
  clearTreasuryData,
  getAllTSpends,
  TSpendRecord
} from '../../services/treasuryStorage';
import { downloadBlob } from '../../utils/files';
import { toDcr } from '../../utils/amounts';
import { BigAmount } from '../common/BigAmount';
import { useAlert, useConfirm } from '../common/DialogProvider';
import { IconTile } from '../common/IconTile';
import {
  TreasuryScanNote,
  TreasuryScanNoteLine,
  TreasuryScanProgressBar,
  TreasuryScanState,
} from './TreasuryScanProgressBar';

interface TreasuryPaymentsCardProps {
  // Bumped when a scan or snapshot sync writes new TSpends to localStorage.
  refreshKey?: number;
  scan?: TreasuryScanState | null;
  note?: TreasuryScanNote | null;
  onRefresh?: () => void;
}

export const TreasuryPaymentsCard = ({ refreshKey = 0, scan = null, note = null, onRefresh }: TreasuryPaymentsCardProps) => {
  const confirmAction = useConfirm();
  const showAlert = useAlert();
  const [localStats, setLocalStats] = useState(() => getTreasuryStats());
  const [storedTSpends, setStoredTSpends] = useState<TSpendRecord[]>(() => getAllTSpends());
  const [importText, setImportText] = useState('');
  const [showImport, setShowImport] = useState(false);

  // This card renders only localStorage-backed data. It used to await
  // getTreasuryInfo() every 60s and discard the response.
  const fetchData = () => {
    setStoredTSpends(getAllTSpends());
    setLocalStats(getTreasuryStats());
  };

  useEffect(() => {
    fetchData();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [refreshKey]);

  const handleExport = () => {
    downloadBlob(exportTreasuryData(), `treasury-data-${new Date().toISOString().split('T')[0]}.json`, 'application/json');
  };

  const handleImport = () => {
    if (!importText.trim()) {
      void showAlert({ title: 'Nothing to import', body: 'Paste JSON data to import.' });
      return;
    }

    const result = importTreasuryData(importText);
    if (result.success) {
      void showAlert({ title: 'Import complete', body: 'Treasury data imported.' });
      setImportText('');
      setShowImport(false);
      setLocalStats(getTreasuryStats());
      setStoredTSpends(getAllTSpends());
    } else {
      void showAlert({ title: 'Import failed', body: `Import failed: ${result.error}` });
    }
  };

  const handleClearDatabase = async () => {
    const ok = await confirmAction({
      title: 'Clear treasury data?',
      body: 'This deletes the locally stored treasury records; the shipped snapshot reloads with the page. This action cannot be undone.',
      confirmLabel: 'Clear',
      tone: 'danger',
    });
    if (!ok) return;

    try {
      clearTreasuryData();
      setLocalStats(getTreasuryStats());
      setStoredTSpends(getAllTSpends());
      void showAlert({ title: 'Treasury data cleared', body: 'Treasury database cleared successfully.' });
    } catch (error) {
      console.error('Failed to clear treasury data:', error);
      void showAlert({ title: 'Clear failed', body: 'Failed to clear treasury database.' });
    }
  };

  return (
    <div className="p-6 rounded-xl bg-gradient-card border border-border/50">
      {/* Header with Total Spent and Icon */}
      <div className="flex items-start justify-between mb-6">
        <div className="flex-1">
          <p className="text-sm text-muted-foreground mb-1">Treasury Payments</p>
          <h3 className="text-3xl font-bold mb-1">
            <BigAmount amount={toDcr(localStats.totalSpentAtoms)} extraClassName="text-lg opacity-70" />
            {' '}
            <span className="text-xl">DCR</span>
          </h3>
          <p className="text-xs text-muted-foreground">
            {localStats.count} payments, fees included • Synced through block {localStats.paymentsSyncHeight.toLocaleString()}
          </p>
        </div>
        <IconTile icon={Coins} />
      </div>

      {/* Action Buttons */}
      <div className="mb-6 pb-4 border-b border-border/50">
        <div className="flex items-center gap-2">
          <button
            onClick={onRefresh}
            disabled={scan !== null}
            className="flex items-center gap-2 px-3 py-1.5 text-sm rounded-lg border border-border/50 hover:bg-muted/10 transition-colors disabled:opacity-50 disabled:cursor-not-allowed"
            title={`Read the treasury vote blocks since block ${localStats.paymentsSyncHeight.toLocaleString()}`}
          >
            <RefreshCw className={`h-4 w-4 ${scan?.kind === 'payments' ? 'animate-spin' : ''}`} />
            Refresh
          </button>
          <button
            onClick={handleExport}
            className="flex items-center gap-2 px-3 py-1.5 text-sm rounded-lg border border-border/50 hover:bg-muted/10 transition-colors"
            title="Export treasury data as JSON"
          >
            <Download className="h-4 w-4" />
            Export
          </button>
          <button
            onClick={() => setShowImport(!showImport)}
            className="flex items-center gap-2 px-3 py-1.5 text-sm rounded-lg border border-border/50 hover:bg-muted/10 transition-colors"
            title="Import treasury data from JSON"
          >
            <Upload className="h-4 w-4" />
            Import
          </button>
          <button
            onClick={handleClearDatabase}
            className="flex items-center gap-2 px-3 py-1.5 text-sm rounded-lg border border-red-500/50 text-red-500 hover:bg-red-500/10 transition-colors"
            title="Clear all stored treasury data"
          >
            <Trash2 className="h-4 w-4" />
            Clear
          </button>
        </div>
        {scan?.kind === 'payments' && <TreasuryScanProgressBar progress={scan.progress} />}
        <TreasuryScanNoteLine note={note} />
      </div>

      {/* Import Section */}
      {showImport && (
        <div className="mb-6 p-4 rounded-lg bg-muted/5 border border-border/30">
          <h3 className="font-semibold mb-2">Import Treasury Data</h3>
          <textarea
            value={importText}
            onChange={(e: any) => setImportText(e.target.value)}
            placeholder="Paste JSON data here..."
            className="w-full h-32 p-3 rounded-lg bg-background border border-border/50 font-mono text-sm"
          />
          <div className="flex gap-2 mt-2">
            <button
              onClick={handleImport}
              className="px-4 py-2 rounded-lg bg-primary text-primary-foreground hover:bg-primary/90 transition-colors"
            >
              Import
            </button>
            <button
              onClick={() => {
                setShowImport(false);
                setImportText('');
              }}
              className="px-4 py-2 rounded-lg border border-border/50 hover:bg-muted/10 transition-colors"
            >
              Cancel
            </button>
          </div>
        </div>
      )}

      <>
          {/* Stored TSpends from localStorage */}
          {storedTSpends && storedTSpends.length > 0 && (
            <div>
              <div className="flex items-center gap-2 mb-3">
                <CheckCircle2 className="h-4 w-4 text-success" />
                <h3 className="font-semibold">Historical Treasury Spends</h3>
                <span className="text-xs text-muted-foreground">({storedTSpends.length} total)</span>
              </div>
              <div className="space-y-2 max-h-96 overflow-y-auto pr-1">
                {storedTSpends.map((tspend) => (
                  <div
                    key={tspend.txHash}
                    className="p-3 rounded-lg bg-muted/5 border border-border/30 hover:bg-muted/10 transition-colors"
                  >
                    <div className="flex items-center justify-between mb-2">
                      <code className="text-sm font-mono">{shorten(tspend.txHash)}</code>
                      <span className="text-sm font-semibold text-success">
                        <BigAmount amount={toDcr(tspend.amountAtoms)} extraClassName="text-xs opacity-70" />
                        {' DCR'}
                      </span>
                    </div>
                    <div className="flex items-center justify-between text-sm text-muted-foreground">
                      <span>To: {shorten(tspend.payee, 8, 6)}</span>
                      <span>Block {tspend.blockHeight.toLocaleString()} • {timeAgo(tspend.timestamp)}</span>
                    </div>
                  </div>
                ))}
              </div>
            </div>
          )}

          {/* Empty State */}
          {(!storedTSpends || storedTSpends.length === 0) && (
            <div className="text-center py-8 text-muted-foreground">
              <CheckCircle2 className="h-12 w-12 mx-auto mb-3 opacity-50" />
              <p>No treasury spends found</p>
              <p className="text-sm mt-1">Treasury spends will appear here when detected or scanned</p>
            </div>
          )}
      </>
    </div>
  );
};

