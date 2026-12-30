// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useId, useRef, useState } from 'react';
import { CheckCircle2, FolderOpen, Loader2 } from 'lucide-react';
import { AccountExportEntry, AccountExportInput, parseAccountExport } from '../services/api';
import { KeyEnds } from './AddressGroups';
import { apiError } from '../utils/apiError';
import { blobToB64 } from '../utils/base64';
import { SIGNING_DEVICES, knownSigningDevice, separateUrParts, type SigningDevice } from '../utils/signingDevice';
import { QrScanner } from './airgap/QrScanner';
import { Alert } from './common/Alert';

const OUTLINE_BUTTON =
  'px-4 py-2 rounded-lg border border-border/50 hover:border-primary/50 hover:bg-muted/10 transition text-sm disabled:opacity-50 disabled:cursor-not-allowed';
const TEXT_BUTTON = 'text-sm text-primary hover:underline disabled:opacity-50';

// Where the export being read came from.
type Source = 'file' | 'scan' | 'code';

// AccountExportPicker reads what a signing device exports for pairing (the
// Passport Prime's .dcracct file or UR:DCR-ACCOUNT code, the Keystone's
// UR:DCR-ACCOUNTS code) and lets the user pick which accounts to import. Entries the server annotated as alreadyImported (same xpub AND same
// index) are shown checked-off and skipped silently; entries with a conflict
// (same key under a different index, or index taken by a different key) are
// blocked with the reason - that combination means the export and the wallet
// disagree and the user must look. Names are editable suggestions. Shared by
// the Add-xpub modal and the create-watch-only wizard.

export interface SelectedAccountEntry extends AccountExportEntry {
  editedName: string;
}

interface AccountExportPickerProps {
  onSelectionChange: (selected: SelectedAccountEntry[]) => void;
  // onDevice reports the device an export that was just read tells of (null
  // when it tells none), and null again when the export is cleared.
  onDevice?: (device: SigningDevice | null, loaded: boolean) => void;
  disabled?: boolean;
  // The create-watch-only wizard imports into a wallet that does not exist
  // yet, so entries must not be checked against the currently open wallet.
  newWallet?: boolean;
}

export const AccountExportPicker = ({ onSelectionChange, onDevice, disabled, newWallet }: AccountExportPickerProps) => {
  const fileRef = useRef<HTMLInputElement>(null);
  const [entries, setEntries] = useState<AccountExportEntry[] | null>(null);
  const [device, setDevice] = useState<SigningDevice | null>(null);
  const [checked, setChecked] = useState<Record<number, boolean>>({});
  const [names, setNames] = useState<Record<number, string>>({});
  const [loadingFrom, setLoadingFrom] = useState<Source | null>(null);
  const loading = loadingFrom !== null;
  const [error, setError] = useState('');
  const [code, setCode] = useState('');
  const [pasteOpen, setPasteOpen] = useState(false);
  const codeHelpId = useId();

  const emit = (
    es: AccountExportEntry[] | null,
    chk: Record<number, boolean>,
    nms: Record<number, string>,
  ) => {
    if (!es) {
      onSelectionChange([]);
      return;
    }
    onSelectionChange(
      es
        .filter((e) => chk[e.account] && !e.conflict && !e.alreadyImported)
        .map((e) => ({
          ...e,
          editedName: (nms[e.account] ?? (e.name || `account-${e.account}`)).trim(),
        })),
    );
  };

  const load = async (source: Source, input: () => Promise<AccountExportInput>) => {
    setLoadingFrom(source);
    setError('');
    try {
      const exported = await parseAccountExport(await input(), !!newWallet);
      const parsed = exported.entries;
      if (parsed.length === 0) {
        throw new Error('The export contains no accounts');
      }
      const from = knownSigningDevice(exported.device);
      const chk: Record<number, boolean> = {};
      const nms: Record<number, string> = {};
      // A Keystone lists five accounts at once; only the first one that can
      // be imported starts selected.
      let preselected = false;
      for (const e of parsed) {
        const importable = !e.conflict && !e.alreadyImported;
        chk[e.account] = importable && !(from === 'keystone' && preselected);
        preselected = preselected || importable;
        nms[e.account] = e.name || `account-${e.account}`;
      }
      setEntries(parsed);
      setDevice(from);
      onDevice?.(from, true);
      setChecked(chk);
      setNames(nms);
      setCode('');
      emit(parsed, chk, nms);
    } catch (err: any) {
      setError(apiError(err, 'Could not read the export'));
      setEntries(null);
      setDevice(null);
      onDevice?.(null, false);
      emit(null, {}, {});
    } finally {
      setLoadingFrom(null);
      if (fileRef.current) fileRef.current.value = '';
    }
  };

  const clear = () => {
    setEntries(null);
    setDevice(null);
    onDevice?.(null, false);
    setChecked({});
    setNames({});
    setCode('');
    setError('');
    emit(null, {}, {});
  };

  const toggle = (account: number) => {
    const chk = { ...checked, [account]: !checked[account] };
    setChecked(chk);
    emit(entries, chk, names);
  };

  const rename = (account: number, value: string) => {
    const nms = { ...names, [account]: value };
    setNames(nms);
    emit(entries, checked, nms);
  };

  const selectable = entries ? entries.filter((e) => !e.conflict && !e.alreadyImported).length : 0;
  const allImported = !!entries && entries.every((e) => e.alreadyImported);

  return (
    <div className="space-y-3">
      <div className="text-sm text-muted-foreground space-y-1">
        <p>Show the pairing code on the device. Where the device says "Koban", use this dashboard.</p>
        <ul className="list-disc pl-5 space-y-0.5">
          {SIGNING_DEVICES.map((d) => (
            <li key={d.id}>
              <span className="text-foreground">{d.name}:</span> {d.pairingHint}
            </li>
          ))}
        </ul>
      </div>
      <input
        ref={fileRef}
        type="file"
        accept=".dcracct,application/json"
        className="hidden"
        onChange={(e) => {
          const f = e.target.files?.[0];
          if (f) load('file', async () => ({ fileB64: await blobToB64(f) }));
        }}
      />
      <div className="flex flex-wrap items-start gap-2">
        <button
          type="button"
          disabled={disabled || loading}
          onClick={() => fileRef.current?.click()}
          className={`inline-flex items-center gap-2 ${OUTLINE_BUTTON}`}
        >
          {loadingFrom === 'file' ? <Loader2 className="h-4 w-4 animate-spin" /> : <FolderOpen className="h-4 w-4" />}
          Load account file (.dcracct)
        </button>
        <QrScanner
          label="Scan the pairing code with the camera"
          disabled={disabled || loading}
          onResult={(text) => void load('scan', async () => ({ text }))}
        />
      </div>
      {loadingFrom === 'scan' && (
        <p role="status" className="text-sm text-muted-foreground">
          Reading the code…
        </p>
      )}
      {pasteOpen ? (
        <div className="space-y-1">
          <div className="flex items-start gap-2">
            <input
              type="text"
              autoFocus
              value={code}
              disabled={disabled || loading}
              onChange={(e) => setCode(e.target.value)}
              placeholder="UR:DCR-ACCOUNT…"
              aria-label="Pairing code"
              aria-describedby={codeHelpId}
              className="flex-1 min-w-0 px-3 py-2 rounded-lg bg-muted/10 border border-border/50 text-sm font-mono focus:border-primary/50 focus:outline-none"
            />
            <button
              type="button"
              disabled={disabled || loading || !code.trim()}
              onClick={() => load('code', async () => ({ text: separateUrParts(code) }))}
              className={OUTLINE_BUTTON}
            >
              {loadingFrom === 'code' ? 'Reading…' : 'Read code'}
            </button>
          </div>
          <p id={codeHelpId} className="text-xs text-muted-foreground">
            Text of the pairing QR code. It starts with UR:DCR-ACCOUNT. For an animated code, paste
            all its parts.
          </p>
        </div>
      ) : (
        <button type="button" disabled={disabled} onClick={() => setPasteOpen(true)} className={TEXT_BUTTON}>
          Paste a code instead
        </button>
      )}

      {error && (
        <Alert tone="error">
          <span className="break-words">{error}</span>
        </Alert>
      )}

      {entries && (
        <div className="space-y-2">
          <div className="flex items-center justify-between gap-3">
            <p className="text-sm font-medium">
              {entries.length} {entries.length === 1 ? 'account' : 'accounts'} read from the device
            </p>
            <button type="button" disabled={disabled || loading} onClick={clear} className={TEXT_BUTTON}>
              Clear
            </button>
          </div>
          <Alert tone="info">
            {device === 'keystone'
              ? 'Each fingerprint identifies an account key. The device checks it on every request and refuses one made for another wallet.'
              : 'Compare each fingerprint with the device before you import. On the pairing screen it is the 8 characters at the end of the line under the title.'}
          </Alert>
          {entries.map((e) => {
            const shownName = names[e.account] || e.name || `account-${e.account}`;
            return (
              <div
                key={e.fp + e.account}
                className={`p-3 rounded-lg border ${
                  e.conflict
                    ? 'border-destructive/40 bg-destructive/5'
                    : e.alreadyImported
                      ? 'border-border/30 bg-muted/5 opacity-70'
                      : 'border-border/50 bg-muted/5'
                }`}
              >
                <div className="flex items-center gap-3">
                  {e.alreadyImported ? (
                    <CheckCircle2 className="h-4 w-4 text-success shrink-0" />
                  ) : (
                    <input
                      type="checkbox"
                      aria-label={`Import ${shownName}`}
                      checked={!!checked[e.account] && !e.conflict}
                      disabled={disabled || !!e.conflict}
                      onChange={() => toggle(e.account)}
                      className="h-4 w-4 accent-primary shrink-0"
                    />
                  )}
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center gap-x-3 gap-y-1 flex-wrap">
                      {checked[e.account] && !e.conflict && !e.alreadyImported ? (
                        <input
                          type="text"
                          maxLength={50}
                          aria-label={`Name for account ${e.account}`}
                          value={names[e.account] ?? ''}
                          disabled={disabled}
                          onChange={(ev) => rename(e.account, ev.target.value)}
                          className="px-2 py-1 rounded bg-muted/10 border border-border/50 text-sm focus:border-primary/50 focus:outline-none"
                        />
                      ) : (
                        <span className="text-sm font-medium">{e.name || `account-${e.account}`}</span>
                      )}
                      <span className="text-xs text-muted-foreground font-mono">m/44'/42'/{e.account}'</span>
                      <span className="inline-flex items-baseline gap-1.5">
                        <span className="text-xs text-muted-foreground">Fingerprint</span>
                        <span className="font-mono text-sm font-semibold text-foreground">{e.fp}</span>
                      </span>
                      {e.passphraseActive && (
                        <span className="text-xs px-1.5 py-0.5 rounded bg-warning/10 border border-warning/30 text-warning">
                          Passphrase wallet
                        </span>
                      )}
                    </div>
                    <KeyEnds value={e.dpub} className="text-xs text-muted-foreground" />
                    {e.alreadyImported && (
                      <p className="text-xs text-muted-foreground mt-1">Already imported - will be skipped.</p>
                    )}
                    {e.conflict && <p className="text-xs text-destructive mt-1 break-words">{e.conflict}</p>}
                  </div>
                </div>
              </div>
            );
          })}
          {selectable === 0 && (
            <p className="text-sm text-muted-foreground">
              {allImported
                ? 'Every account in this export is already in this wallet. Nothing to import.'
                : 'No account in this export can be imported. See the reason on each row.'}
            </p>
          )}
          {device !== 'keystone' && (
            <p className="text-xs text-muted-foreground">
              These keys belong to the Decred app of the Passport Prime. They are recovered with the
              device and its app. Typing the backup words into another Decred wallet does not restore
              them.
            </p>
          )}
        </div>
      )}
    </div>
  );
};
