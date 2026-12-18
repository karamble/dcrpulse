// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useCallback, useId, useRef, useState } from 'react';
import { Link } from 'react-router-dom';
import { Info, Loader2, Mail, Plus, RefreshCw, Upload, Users, X } from 'lucide-react';
import {
  MsigWallet,
  hideMsigWallet,
  importMsigFrame,
  listMsigWallets,
  msigFailReason,
  msigStatusLabel,
  msigTone,
  refreshMsig,
  restoreMsigWallet,
} from '../../../services/msigApi';
import { PassphraseModal } from '../PassphraseModal';
import { IncomingInviteBanner } from './IncomingInviteBanner';
import { SharedWalletsHelpModal } from './SharedWalletsHelpModal';
import { SharedWalletCreateWizard } from './SharedWalletCreateWizard';
import { useMsigEvents } from './useMsigEvents';
import { formatAtomsDcr } from '../../../utils/amounts';
import { apiError } from '../../../utils/apiError';
import { Alert } from '../../common/Alert';
import { passphraseRejected } from './passphraseRejected';
import { Modal } from '../../common/Modal';
import { Spinner } from '../../common/Spinner';
import { StatusBadge } from '../../common/StatusBadge';

const hasPendingApproval = (wlt: MsigWallet): boolean =>
  Object.values(wlt.proposals ?? {}).some((p) => p.status === 'incoming');

const isEnded = (wlt: MsigWallet) => wlt.status === 'failed' || wlt.status === 'declined';

// A setup step only this member can take, or a payment waiting for its approval.
const needsYou = (wlt: MsigWallet) =>
  ['invited', 'reviewing', 'confirming'].includes(wlt.status) || hasPendingApproval(wlt);

const scheme = (wlt: MsigWallet) => (
  <p className="text-sm text-muted-foreground">
    {wlt.m} of {wlt.n} signatures
    {wlt.role === 'cosigner' && ' - you are a cosigner'}
  </p>
);

// WalletCard opens a live shared wallet; the whole card is the link.
const WalletCard = ({ wlt }: { wlt: MsigWallet }) => (
  <Link
    to={`/wallet/shared/${encodeURIComponent(wlt.tempId)}`}
    className="relative p-6 rounded-xl bg-gradient-card border border-border/50 hover:border-primary/40 transition-colors"
  >
    {hasPendingApproval(wlt) && (
      <span
        className="absolute -top-1 -right-1 h-2.5 w-2.5 rounded-full bg-primary ring-2 ring-background"
        aria-label="A payment needs your approval"
      />
    )}
    <div className="flex items-start justify-between gap-3">
      <div className="min-w-0">
        <p className="font-semibold truncate">{wlt.label}</p>
        {scheme(wlt)}
        {wlt.balanceAtoms !== undefined && (
          <p className="mt-1 text-sm font-medium">{formatAtomsDcr(wlt.balanceAtoms)}</p>
        )}
      </div>
      <StatusBadge tone={msigTone(wlt.status)}>{msigStatusLabel(wlt.status)}</StatusBadge>
    </div>
    {wlt.status !== 'active' && (
      <p className="mt-3 text-xs text-muted-foreground">Address appears once every cosigner confirms.</p>
    )}
  </Link>
);

// EndedCard shows a setup that ended, with a button to clear it from the list or bring it back.
const EndedCard = ({ wlt, onHide }: { wlt: MsigWallet; onHide: (wlt: MsigWallet, hidden: boolean) => void }) => (
  <div className="p-6 rounded-xl bg-gradient-card border border-border/50 space-y-3">
    <div className="flex items-start justify-between gap-3">
      <div className="min-w-0">
        <Link
          to={`/wallet/shared/${encodeURIComponent(wlt.tempId)}`}
          className="block font-semibold truncate hover:text-primary"
        >
          {wlt.label}
        </Link>
        {scheme(wlt)}
      </div>
      <StatusBadge tone={msigTone(wlt.status)}>{msigStatusLabel(wlt.status)}</StatusBadge>
    </div>
    {wlt.failReason && <p className="text-xs text-destructive">{msigFailReason(wlt.failReason)}</p>}
    <button
      type="button"
      onClick={() => onHide(wlt, !wlt.hidden)}
      aria-label={wlt.hidden ? `Restore ${wlt.label} to the list` : `Clear ${wlt.label} from the list`}
      className="px-3 py-1.5 rounded-lg border border-border hover:bg-muted/30 text-sm"
    >
      {wlt.hidden ? 'Restore to list' : 'Clear'}
    </button>
  </div>
);

const WalletSection = ({ title, wallets }: { title: string; wallets: MsigWallet[] }) =>
  wallets.length === 0 ? null : (
    <section className="space-y-3">
      <h2 className="text-sm font-semibold text-muted-foreground">{title}</h2>
      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
        {wallets.map((wlt) => (
          <WalletCard key={wlt.tempId} wlt={wlt} />
        ))}
      </div>
    </section>
  );

// SharedWalletsPage lists this wallet's multisig wallets and hosts the
// create wizard plus the incoming-invitation banners.
export const SharedWalletsPage = () => {
  const [wallets, setWallets] = useState<MsigWallet[] | null>(null);
  const [walletName, setWalletName] = useState('');
  const [showCleared, setShowCleared] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const [wizard, setWizard] = useState(false);
  const [refreshing, setRefreshing] = useState(false);
  const [restoreCard, setRestoreCard] = useState<unknown>(null);
  const [showHelp, setShowHelp] = useState(false);
  const [importing, setImporting] = useState(false);
  const [importText, setImportText] = useState('');
  const [fromLabel, setFromLabel] = useState('');
  const [importBusy, setImportBusy] = useState(false);
  const [importErr, setImportErr] = useState<string | null>(null);
  const importFileRef = useRef<HTMLInputElement | null>(null);
  const restoreFileRef = useRef<HTMLInputElement | null>(null);
  const importTitleId = useId();
  const importTextId = useId();
  const fromLabelId = useId();

  const load = useCallback(async () => {
    try {
      const { walletName: name, wallets: list } = await listMsigWallets();
      setWallets(list);
      setWalletName(name ?? '');
      setErr(null);
    } catch (e: any) {
      setErr(apiError(e, 'Could not load shared wallets'));
      setWallets([]);
    }
  }, []);

  useMsigEvents(load, { pollMs: 30_000 });

  const all = wallets ?? [];
  const needsYouList = all.filter((w) => !isEnded(w) && needsYou(w));
  const activeList = all.filter((w) => w.status === 'active' && !needsYou(w));
  const setupList = all.filter((w) => !isEnded(w) && w.status !== 'active' && !needsYou(w));
  const endedAll = all.filter(isEnded);
  const clearedCount = endedAll.filter((w) => w.hidden).length;
  const endedShown = showCleared ? endedAll : endedAll.filter((w) => !w.hidden);

  const setHidden = async (wlt: MsigWallet, hidden: boolean) => {
    setErr(null);
    try {
      await hideMsigWallet(wlt.tempId, hidden);
      await load();
    } catch (e: any) {
      setErr(apiError(e, 'Could not update the list'));
    }
  };

  // Restoring re-imports the ladder and rescans from the recorded
  // creation height. When the card's dedicated account no longer exists
  // (fresh seed restore), the backend asks for the wallet passphrase to
  // recreate it and the modal re-runs the restore with it.
  const restore = async (file: File) => {
    setErr(null);
    try {
      const card = JSON.parse(await file.text());
      await restoreMsigWallet(card);
      await load();
    } catch (e: any) {
      if (e?.response?.status === 401) {
        setRestoreCard(JSON.parse(await file.text()));
        return;
      }
      setErr(apiError(e, 'Could not restore from that file'));
    }
  };

  const restoreWithPass = async (passphrase: string) => {
    try {
      await restoreMsigWallet(restoreCard, passphrase);
      setRestoreCard(null);
      await load();
    } catch (e: any) {
      if (passphraseRejected(e)) throw e;
      setRestoreCard(null);
      setErr(apiError(e, 'Could not restore from that file'));
    }
  };

  const closeImport = () => {
    setImporting(false);
    setImportText('');
    setFromLabel('');
    setImportErr(null);
  };

  // Manually coordinated invitations arrive as hand-carried blobs; the
  // importer names the sender because the wire itself carries no identity.
  const runImport = async () => {
    if (importBusy || !importText.trim() || !fromLabel.trim()) return;
    setImportBusy(true);
    setImportErr(null);
    try {
      await importMsigFrame({ body: importText, fromLabel: fromLabel.trim() });
      closeImport();
      await load();
    } catch (e: any) {
      setImportErr(
        apiError(e, 'Could not import the invitation'),
      );
    } finally {
      setImportBusy(false);
    }
  };

  const manualRefresh = async () => {
    if (refreshing) return;
    setRefreshing(true);
    try {
      await refreshMsig();
      await load();
    } catch (e: any) {
      setErr(apiError(e, 'Refresh failed'));
    } finally {
      setRefreshing(false);
    }
  };

  return (
    <div className="space-y-6">
      <div className="flex items-start justify-between gap-4 flex-wrap">
        <div>
          <div className="flex items-center gap-2">
            <h1 className="text-2xl font-bold">Shared wallets</h1>
            <button
              type="button"
              onClick={() => setShowHelp(true)}
              className="text-muted-foreground hover:text-foreground"
              aria-label="About shared wallets"
              title="About shared wallets"
            >
              <Info className="h-4 w-4" />
            </button>
          </div>
          {walletName && (
            <p className="text-sm text-muted-foreground mt-1">
              Shared wallets of wallet <span className="font-medium text-foreground">{walletName}</span>.
            </p>
          )}
          <p className="text-sm text-muted-foreground mt-1">
            Multisig wallets you run together with Bison Relay contacts. Each payment needs
            approval from enough cosigners before it can be broadcast.
          </p>
        </div>
        <div className="flex items-center gap-2 flex-wrap">
          <button
            type="button"
            onClick={manualRefresh}
            disabled={refreshing}
            title="Check for coordination messages"
            className="px-3 py-2 rounded-lg border border-border hover:bg-muted/30 text-sm inline-flex items-center gap-2 disabled:opacity-50"
          >
            <RefreshCw className={`h-4 w-4 ${refreshing ? 'animate-spin' : ''}`} />
            Refresh
          </button>
          <button
            type="button"
            onClick={() => restoreFileRef.current?.click()}
            className="px-3 py-2 rounded-lg border border-border hover:bg-muted/30 text-sm inline-flex items-center gap-2"
          >
            <Upload className="h-4 w-4" />
            Restore
          </button>
          <input
            ref={restoreFileRef}
            type="file"
            accept="application/json,.json"
            className="hidden"
            onChange={(e) => {
              const file = e.target.files?.[0];
              e.target.value = '';
              if (file) restore(file);
            }}
          />
          <button
            type="button"
            onClick={() => setImporting(true)}
            className="px-3 py-2 rounded-lg border border-border hover:bg-muted/30 text-sm inline-flex items-center gap-2"
          >
            <Mail className="h-4 w-4" />
            Import invitation
          </button>
          <button
            type="button"
            onClick={() => setWizard(true)}
            className="px-4 py-2 rounded-lg bg-gradient-primary text-white font-semibold text-sm inline-flex items-center gap-2"
          >
            <Plus className="h-4 w-4" />
            New shared wallet
          </button>
        </div>
      </div>

      <IncomingInviteBanner onChanged={load} />

      {err && <Alert tone="error">{err}</Alert>}

      {wallets === null ? (
        <div role="status" className="flex items-center gap-2 text-sm text-muted-foreground">
          <Spinner className="h-4 w-4" /> Loading...
        </div>
      ) : wallets.length === 0 ? (
        <div className="p-8 rounded-xl bg-gradient-card border border-border/50 text-center">
          <div className="inline-flex p-3 rounded-lg bg-primary/10 border border-primary/20 mb-3">
            <Users className="h-6 w-6 text-primary" />
          </div>
          <p className="font-medium">No shared wallets yet</p>
          <p className="text-sm text-muted-foreground mt-1 max-w-lg mx-auto">
            Create one to hold funds jointly with people you already have as Bison Relay contacts.
            Invitations, key exchange and approvals all travel over your existing encrypted
            connection.
          </p>
        </div>
      ) : (
        <div className="space-y-6">
          <WalletSection title="Needs you" wallets={needsYouList} />
          <WalletSection title="Active" wallets={activeList} />
          <WalletSection title="Setting up" wallets={setupList} />
          {endedAll.length > 0 && (
            <details>
              <summary className="cursor-pointer text-sm font-semibold text-muted-foreground hover:text-foreground">
                Ended ({endedShown.length})
              </summary>
              <div className="mt-3 space-y-3">
                {clearedCount > 0 && (
                  <label className="flex items-center gap-2 text-sm text-muted-foreground">
                    <input
                      type="checkbox"
                      checked={showCleared}
                      onChange={(e) => setShowCleared(e.target.checked)}
                      className="accent-primary"
                    />
                    Show cleared ({clearedCount})
                  </label>
                )}
                {endedShown.length === 0 ? (
                  <p className="text-sm text-muted-foreground">Every ended setup is cleared from the list.</p>
                ) : (
                  <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                    {endedShown.map((wlt) => (
                      <EndedCard key={wlt.tempId} wlt={wlt} onHide={setHidden} />
                    ))}
                  </div>
                )}
              </div>
            </details>
          )}
        </div>
      )}

      {wizard && (
        <SharedWalletCreateWizard onClose={() => setWizard(false)} onCreated={load} />
      )}

      {showHelp && <SharedWalletsHelpModal onClose={() => setShowHelp(false)} />}

      {importing && (
        <Modal
          onClose={closeImport}
          labelledBy={importTitleId}
          className="w-full max-w-lg rounded-xl bg-card border border-border/50 shadow-xl"
        >
          <div className="p-6 border-b border-border/50 flex items-start justify-between gap-4">
            <div>
              <h2 id={importTitleId} className="text-lg font-semibold">Import an invitation</h2>
              <p className="text-sm text-muted-foreground mt-1">
                Paste the shared wallet invitation someone handed you and name its sender.
                Later messages for that wallet are imported from its Coordination card.
              </p>
            </div>
            <button
              type="button"
              onClick={closeImport}
              aria-label="Close"
              className="p-1 rounded-lg hover:bg-muted/30"
            >
              <X className="h-5 w-5" />
            </button>
          </div>
          <div className="p-6 space-y-3">
            <label htmlFor={importTextId} className="sr-only">
              Invitation message
            </label>
            <textarea
              id={importTextId}
              value={importText}
              onChange={(e) => setImportText(e.target.value)}
              placeholder="Paste a --msig[...]-- invitation message..."
              className="w-full h-28 px-3 py-2 rounded-lg bg-background border border-border font-mono text-xs focus:outline-none focus:border-primary"
            />
            <input
              ref={importFileRef}
              type="file"
              accept=".txt,.msig,text/plain"
              className="hidden"
              onChange={async (e) => {
                const file = e.target.files?.[0];
                e.target.value = '';
                if (file) setImportText((await file.text()).trim());
              }}
            />
            <div>
              <label htmlFor={fromLabelId} className="block text-sm font-medium mb-1">
                Sender's name
              </label>
              <input
                id={fromLabelId}
                type="text"
                value={fromLabel}
                maxLength={64}
                onChange={(e) => setFromLabel(e.target.value)}
                placeholder="Who handed you this invitation"
                className="w-full px-3 py-2 rounded-lg bg-background border border-border focus:outline-none focus:border-primary"
              />
            </div>
            {importErr && (
              <Alert tone="error" size="sm">
                {importErr}
              </Alert>
            )}
          </div>
          <div className="p-6 border-t border-border/50 flex items-center justify-between">
            <button
              type="button"
              onClick={() => importFileRef.current?.click()}
              className="px-3 py-2 rounded-lg border border-border hover:bg-muted/30 text-sm"
            >
              Open file...
            </button>
            <button
              type="button"
              onClick={runImport}
              disabled={importBusy || !importText.trim() || !fromLabel.trim()}
              className="px-4 py-2 rounded-lg bg-gradient-primary text-white font-semibold text-sm disabled:opacity-50 disabled:cursor-not-allowed inline-flex items-center gap-2"
            >
              {importBusy && <Loader2 className="h-4 w-4 animate-spin" />}
              Import
            </button>
          </div>
        </Modal>
      )}

      <PassphraseModal
        isOpen={restoreCard !== null}
        title="Recreate the wallet's account"
        description="This backup's dedicated account does not exist in this wallet yet. Your wallet passphrase recreates it from the seed."
        submitLabel="Restore"
        busyLabel="Restoring..."
        onSubmit={restoreWithPass}
        onClose={() => setRestoreCard(null)}
      />
    </div>
  );
};

export default SharedWalletsPage;
