// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useEffect, useId, useRef, useState } from 'react';
import { Link } from 'react-router-dom';
import {
  AlertCircle,
  Check,
  ChevronDown,
  ChevronUp,
  Download,
  ExternalLink,
  FileUp,
  Info,
  Loader2,
  Plus,
  QrCode,
  RotateCcw,
  Send,
  ShieldCheck,
  Smartphone,
  Trash2,
  UploadCloud,
} from 'lucide-react';
import {
  AccountInfo,
  DeviceBalanceExport,
  SignRequestExport,
  SignedTxPreview,
  broadcastSignedTransaction,
  buildSignRequest,
  decodeSignedTransaction,
  fetchDeviceBalance,
  setSigningDevice,
  getAccounts,
} from '../../services/api';
import { AddressGroups } from '../AddressGroups';
import { useLatestRequest } from '../../hooks/useLatestRequest';
import { formatAtoms, parseDcrAmount, validateDcrAmount } from '../../utils/amounts';
import { apiError } from '../../utils/apiError';
import { b64ToBytes, blobToB64 } from '../../utils/base64';
import { downloadBlob } from '../../utils/files';
import { signingDeviceInfo, urLinesFile, type SigningDevice } from '../../utils/signingDevice';
import { refreshWalletReady, useWalletReady } from '../../hooks/useWalletReady';
import { SigningDeviceDialog } from '../airgap/SigningDeviceChoice';
import { Alert } from '../common/Alert';
import { CardHeader } from '../common/CardHeader';
import { Spinner } from '../common/Spinner';
import { AnimatedQr } from '../airgap/AnimatedQr';
import { QrScanner } from '../airgap/QrScanner';

// Above 1 DCR a fee is almost certainly a mistake; we soft-warn (non-blocking).
const HIGH_FEE_ATOMS = 100_000_000;

const cardClass = 'p-6 rounded-xl bg-gradient-card border border-border/50';
const outlineClass =
  'px-4 py-2 rounded-lg border border-border text-sm transition inline-flex items-center gap-2 hover:bg-muted/20 disabled:opacity-50 disabled:cursor-not-allowed';
const smallOutlineClass =
  'px-3 py-1.5 rounded-lg border border-border text-sm text-muted-foreground hover:text-foreground hover:border-primary/50 transition-colors inline-flex items-center gap-1.5';
const textButtonClass = 'text-sm text-primary hover:underline disabled:opacity-50 disabled:cursor-not-allowed';

const scriptClassLabel = (sc: string): string => (sc === 'NULL_DATA' ? 'OP_RETURN' : sc);

interface HandOffProps {
  // file is the way by file, of a device that reads files.
  file?: { label: string; onDownload: () => void; note: string };
  parts: string[];
  // codeFile names the text file the code is saved as, for a device without
  // files of its own.
  codeFile?: string;
}

// HandOff offers the ways to the device: a file for the Airlock folder beside
// a QR code for its camera, or the QR code alone with its text as a file.
const HandOff = ({ file, parts, codeFile }: HandOffProps) => (
  <div className={file ? 'grid gap-4 sm:grid-cols-2' : 'grid gap-4'}>
    {file && (
      <div className="p-4 rounded-lg bg-background border border-border space-y-3">
        <h3 className="text-sm font-semibold">By file</h3>
        <button type="button" onClick={file.onDownload} className={outlineClass}>
          <Download className="h-4 w-4" />
          {file.label}
        </button>
        <p className="text-xs text-muted-foreground">{file.note}</p>
      </div>
    )}
    <div className="p-4 rounded-lg bg-background border border-border space-y-3">
      <h3 className="text-sm font-semibold">By QR code</h3>
      <AnimatedQr parts={parts} caption={file ? 'On the device, choose "Scan QR".' : 'On the device, tap the scan button.'} />
      {codeFile && (
        <button
          type="button"
          onClick={() => downloadBlob(urLinesFile(parts), codeFile, 'text/plain')}
          className={smallOutlineClass}
        >
          <Download className="h-4 w-4" />
          Download code (.ur)
        </button>
      )}
    </div>
  </div>
);

type OutputRow = { recipient: string; amount: string };

interface BuildPanelProps {
  construct: SignRequestExport | null;
  // onRequest reports the transaction built last, or null once it is out of date.
  onRequest: (built: SignRequestExport | null) => void;
}

// BuildPanel builds the transaction the device signs. It uses no private
// keys, so it works for watch-only wallets.
const BuildPanel = ({ construct, onRequest }: BuildPanelProps) => {
  const [accounts, setAccounts] = useState<AccountInfo[]>([]);
  const [loading, setLoading] = useState(true);
  const [accountsError, setAccountsError] = useState<string | null>(null);
  const [sourceAccount, setSourceAccount] = useState<number | null>(null);
  const [outputs, setOutputs] = useState<OutputRow[]>([{ recipient: '', amount: '' }]);
  const [sendAll, setSendAll] = useState(false);
  const [building, setBuilding] = useState(false);
  const [buildError, setBuildError] = useState<string | null>(null);
  // edited: a built transaction was dropped by a change to the form.
  const [edited, setEdited] = useState(false);
  const buildReq = useLatestRequest();
  const fieldId = useId();

  const loadAccounts = () => {
    setLoading(true);
    setAccountsError(null);
    getAccounts()
      .then((data) => {
        const visible = data
          .filter((a) => a.accountName !== 'imported' && !a.sharedWallet)
          .sort((a, b) => a.accountNumber - b.accountNumber);
        setAccounts(visible);
        setAccountsError(null);
        setSourceAccount((prev) => prev ?? (visible.length > 0 ? visible[0].accountNumber : null));
      })
      .catch((err) => {
        console.error('Failed to load accounts:', err);
        setAccountsError('Failed to load accounts');
      })
      .finally(() => setLoading(false));
  };
  useEffect(loadAccounts, []);

  // Any input change drops a built transaction, including one still being
  // built, so a stale one never reaches the device.
  const invalidate = () => {
    buildReq.cancel();
    setBuilding(false);
    setBuildError(null);
    if (construct) setEdited(true);
    onRequest(null);
  };

  const updateOutput = (i: number, patch: Partial<OutputRow>) => {
    setOutputs((rows) => rows.map((r, idx) => (idx === i ? { ...r, ...patch } : r)));
    invalidate();
  };

  const addOutput = () => {
    setOutputs((rows) => [...rows, { recipient: '', amount: '' }]);
    invalidate();
  };

  const removeOutput = (i: number) => {
    setOutputs((rows) => (rows.length > 1 ? rows.filter((_, idx) => idx !== i) : rows));
    invalidate();
  };

  // Send-all sweeps the whole balance to a single recipient, so it collapses any
  // extra output rows back to one and the amount field is unused.
  const onToggleSendAll = (checked: boolean) => {
    setSendAll(checked);
    if (checked) setOutputs((rows) => [{ recipient: rows[0]?.recipient ?? '', amount: '' }]);
    invalidate();
  };

  const amountAtomsOf = (raw: string) => parseDcrAmount(raw).atoms;
  const recipientTotalAtoms = sendAll ? 0 : outputs.reduce((s, o) => s + amountAtomsOf(o.amount), 0);
  const formReady =
    sourceAccount !== null &&
    outputs.every((o) => o.recipient.trim() !== '' && (sendAll || (!validateDcrAmount(o.amount) && amountAtomsOf(o.amount) > 0)));

  const onBuild = async () => {
    if (sourceAccount === null) return;
    const current = buildReq.start();
    setBuilding(true);
    setBuildError(null);
    setEdited(false);
    onRequest(null);
    try {
      const resp = await buildSignRequest(
        sendAll
          ? { sourceAccount, address: outputs[0].recipient.trim(), amountAtoms: 0, sendAll: true }
          : {
              sourceAccount,
              address: '',
              amountAtoms: 0,
              sendAll: false,
              outputs: outputs.map((o) => ({ address: o.recipient.trim(), amountAtoms: amountAtomsOf(o.amount) })),
            },
      );
      if (current()) onRequest(resp);
    } catch (err: any) {
      if (current()) setBuildError(apiError(err, 'Failed to build transaction'));
    } finally {
      if (current()) setBuilding(false);
    }
  };

  return (
    <div className={cardClass}>
      <CardHeader
        icon={Send}
        variant="section"
        title="1. Build the transaction"
        subtitle="Enter what to send. The device signs it in step 2."
        className="mb-4"
      />

      {loading ? (
        <div role="status" className="flex items-center gap-2 text-muted-foreground text-sm">
          <Spinner className="h-4 w-4" />
          Loading accounts…
        </div>
      ) : accountsError ? (
        <div className="space-y-3">
          <Alert tone="error">{accountsError}</Alert>
          <button type="button" onClick={loadAccounts} className={smallOutlineClass}>
            <RotateCcw className="h-4 w-4" />
            Retry
          </button>
        </div>
      ) : accounts.length === 0 ? (
        <div className="text-muted-foreground text-sm">No accounts available.</div>
      ) : (
        <div className="space-y-4">
          <div>
            <label htmlFor={`${fieldId}-account`} className="block text-sm text-muted-foreground mb-1">
              From account
            </label>
            <select
              id={`${fieldId}-account`}
              value={sourceAccount ?? ''}
              onChange={(e) => {
                setSourceAccount(Number(e.target.value));
                invalidate();
              }}
              className="w-full px-3 py-2 rounded-lg bg-background border border-border text-foreground focus:outline-none focus:border-primary"
            >
              {accounts.map((a) => (
                <option key={a.accountNumber} value={a.accountNumber}>
                  {a.accountName} ({a.spendableBalance.toFixed(4)} DCR spendable)
                </option>
              ))}
            </select>
          </div>

          <div>
            <div className="flex items-center justify-between mb-1">
              <span className="block text-sm text-muted-foreground">
                {sendAll ? 'Recipient' : outputs.length > 1 ? 'Recipients' : 'Recipient'}
              </span>
              <label className="flex items-center gap-2 text-sm text-muted-foreground">
                <input
                  type="checkbox"
                  checked={sendAll}
                  onChange={(e) => onToggleSendAll(e.target.checked)}
                  className="accent-primary"
                />
                Send all
              </label>
            </div>

            <div className="space-y-3">
              {outputs.map((o, i) => {
                const amountError = sendAll || !o.amount ? null : validateDcrAmount(o.amount);
                const errorId = `${fieldId}-amount-error-${i}`;
                return (
                  <div key={i} className="space-y-2">
                    <div className="flex items-start gap-2">
                      <input
                        type="text"
                        value={o.recipient}
                        onChange={(e) => updateOutput(i, { recipient: e.target.value })}
                        placeholder="DsXXXX… or TsXXXX…"
                        aria-label={`Recipient ${i + 1} address`}
                        className="flex-1 min-w-0 px-3 py-2 rounded-lg bg-background border border-border text-foreground focus:outline-none focus:border-primary font-mono text-sm"
                      />
                      {!sendAll && outputs.length > 1 && (
                        <button
                          type="button"
                          onClick={() => removeOutput(i)}
                          aria-label={`Remove recipient ${i + 1}`}
                          className="p-2 rounded-lg border border-border text-muted-foreground hover:text-destructive hover:border-destructive/50 transition-colors shrink-0"
                        >
                          <Trash2 className="h-4 w-4" />
                        </button>
                      )}
                    </div>
                    <input
                      type="text"
                      inputMode="decimal"
                      value={sendAll ? '' : o.amount}
                      onChange={(e) => updateOutput(i, { amount: e.target.value })}
                      disabled={sendAll}
                      placeholder={sendAll ? 'Entire spendable balance' : 'Amount (DCR) - 0.00000000'}
                      aria-label={`Amount for recipient ${i + 1} in DCR`}
                      aria-invalid={amountError ? true : undefined}
                      aria-describedby={amountError ? errorId : undefined}
                      className={`w-full px-3 py-2 rounded-lg bg-background border text-foreground focus:outline-none disabled:opacity-50 ${
                        amountError && o.amount ? 'border-destructive' : 'border-border focus:border-primary'
                      }`}
                    />
                    {amountError && o.amount && (
                      <p id={errorId} className="text-xs text-destructive">
                        {amountError}
                      </p>
                    )}
                  </div>
                );
              })}
            </div>

            {!sendAll && (
              <button
                type="button"
                onClick={addOutput}
                className="mt-3 px-3 py-1.5 rounded-lg border border-border text-sm text-muted-foreground hover:text-foreground hover:border-primary/50 transition-colors inline-flex items-center gap-1.5"
              >
                <Plus className="h-4 w-4" />
                Add another recipient
              </button>
            )}
          </div>

          <button
            type="button"
            onClick={onBuild}
            disabled={!formReady || building}
            className="px-4 py-2 rounded-lg bg-gradient-primary text-white font-semibold text-sm transition inline-flex items-center gap-2 disabled:opacity-50 disabled:cursor-not-allowed"
          >
            {building ? <Loader2 className="h-4 w-4 animate-spin" /> : <FileUp className="h-4 w-4" />}
            {building ? 'Building…' : 'Build transaction'}
          </button>

          {edited && !construct && (
            <p className="text-xs text-muted-foreground">
              The details changed. Build again before you take it to the device.
            </p>
          )}

          {buildError && <Alert tone="error">{buildError}</Alert>}

          {construct && (
            <div className="space-y-3 pt-2 border-t border-border/50">
              <div className="space-y-2 text-sm">
                <div className="flex justify-between">
                  <span className="text-muted-foreground">
                    {outputs.length > 1 ? 'Amount to recipients' : 'Amount to recipient'}
                  </span>
                  <span>{formatAtoms(sendAll ? construct.outputsTotalAtoms : recipientTotalAtoms)} DCR</span>
                </div>
                <div className="flex justify-between">
                  <span className="text-muted-foreground">Network fee</span>
                  <span>{formatAtoms(construct.feeAtoms)} DCR</span>
                </div>
                <div className="flex justify-between">
                  <span className="text-muted-foreground">Change returned</span>
                  <span>{formatAtoms(construct.changeAtoms)} DCR</span>
                </div>
                <div className="flex justify-between pt-2 border-t border-border/50">
                  <span className="text-muted-foreground">Total debited</span>
                  <span className="font-semibold">{formatAtoms(construct.totalDebitedAtoms)} DCR</span>
                </div>
                {construct.accountFp && (
                  <div className="flex justify-between">
                    <span className="text-muted-foreground">Account fingerprint</span>
                    <span className="font-mono text-xs self-center">{construct.accountFp}</span>
                  </div>
                )}
              </div>
            </div>
          )}
        </div>
      )}
    </div>
  );
};

// SignOnDevicePanel hands the built transaction to the device and says what
// to check there before signing.
const SignOnDevicePanel = ({ construct, hasFiles }: { construct: SignRequestExport | null; hasFiles: boolean }) => (
  <div className={cardClass}>
    <CardHeader
      icon={Smartphone}
      variant="section"
      title="2. Sign on the device"
      subtitle={
        hasFiles
          ? 'Take the transaction to the device as a file or as a QR code.'
          : 'Take the transaction to the device as a QR code.'
      }
      className="mb-4"
    />
    {construct ? (
      <div className="space-y-4">
        {hasFiles ? (
          <HandOff
            file={{
              label: 'Download transaction.dcrtx',
              onDownload: () =>
                downloadBlob(b64ToBytes(construct.signRequestB64), 'transaction.dcrtx', 'application/octet-stream'),
              note: 'Copy it to the Airlock folder of the Decred app. On the device, choose "Airlock Files" and open it.',
            }}
            parts={construct.signRequestParts}
          />
        ) : (
          <HandOff parts={construct.signRequestParts} codeFile="transaction.ur" />
        )}
        <Alert tone="info" icon={ShieldCheck} title="Check on the device before you sign">
          {hasFiles
            ? 'Compare the recipient, the amount and the network fee with step 1. The device lists the change as verified change to its own keys. Sign only if everything matches, otherwise choose "Reject".'
            : 'Compare the recipient, the amount and the network fee with step 1. Confirm only if everything matches, otherwise go back on the device.'}
        </Alert>
        <p className="text-sm text-muted-foreground">
          {hasFiles
            ? 'The device saves transaction-signed.dcrtx to the Airlock folder, or shows the signed transaction as a QR code.'
            : 'The device shows the signed transaction as a QR code.'}{' '}
          Keep this page open until then. If you leave it or change step 1, the signed transaction is no longer
          checked against this one.
        </p>
      </div>
    ) : (
      <p className="text-sm text-muted-foreground">Build the transaction in step 1 first.</p>
    )}
  </div>
);

// Source is what was read last: a file, codes scanned with the camera, or pasted text.
type Source = { kind: 'file'; file: File } | { kind: 'scan'; text: string } | { kind: 'paste'; text: string };

interface ReadError {
  message: string;
  // checked: the read was sent with the transaction of step 1.
  checked: boolean;
  // plainFile: the file name lacks the "-signed" the device puts in its answer.
  plainFile: boolean;
}

interface ImportSignedPanelProps {
  // signRequestB64 is the transaction of step 1, or null when there is none.
  signRequestB64: string | null;
  // hasFiles: the device also returns its answer as a file.
  hasFiles: boolean;
  onBroadcast: () => void;
}

// ImportSignedPanel reads a signed transaction into a preview, then broadcasts
// it on a click. Broadcasting uses no private keys, so watch-only wallets work.
const ImportSignedPanel = ({ signRequestB64, hasFiles, onBroadcast: onBroadcastDone }: ImportSignedPanelProps) => {
  const [source, setSource] = useState<Source | null>(null);
  const [checkRequest, setCheckRequest] = useState(true);
  // The transaction of step 1 the preview was checked against, sent again on broadcast.
  const [checkedRequest, setCheckedRequest] = useState<string | null>(null);
  // Why the preview was not checked: step 1 was empty, or the check was off.
  const [unchecked, setUnchecked] = useState<'none' | 'off' | null>(null);
  const [pasteOpen, setPasteOpen] = useState(false);
  const [pasteText, setPasteText] = useState('');
  const [decoding, setDecoding] = useState(false);
  const [decodeError, setDecodeError] = useState<ReadError | null>(null);
  const [preview, setPreview] = useState<SignedTxPreview | null>(null);
  const [broadcasting, setBroadcasting] = useState(false);
  const [broadcastError, setBroadcastError] = useState<string | null>(null);
  const [result, setResult] = useState<{ txHash: string } | null>(null);
  const [dragging, setDragging] = useState(false);
  const inputRef = useRef<HTMLInputElement | null>(null);
  const fieldId = useId();
  const busy = decoding || broadcasting;

  const resetAll = () => {
    setSource(null);
    setPasteOpen(false);
    setPasteText('');
    setDecoding(false);
    setDecodeError(null);
    setPreview(null);
    setBroadcasting(false);
    setBroadcastError(null);
    setResult(null);
  };

  // read sends a source for the preview. It never broadcasts.
  const read = async (src: Source, check = checkRequest) => {
    setSource(src);
    setDecoding(true);
    setDecodeError(null);
    setBroadcastError(null);
    setPreview(null);
    setResult(null);
    const request = check ? signRequestB64 : null;
    try {
      const input = src.kind === 'file' ? { signedTxB64: await blobToB64(src.file) } : { signedTx: src.text };
      setPreview(await decodeSignedTransaction(request ? { ...input, signRequestB64: request } : input));
      setCheckedRequest(request);
      setUnchecked(request ? null : signRequestB64 ? 'off' : 'none');
    } catch (err: any) {
      setDecodeError({
        message: apiError(err, 'Could not read the transaction'),
        checked: !!request,
        plainFile: src.kind === 'file' && !src.file.name.includes('-signed'),
      });
    } finally {
      setDecoding(false);
    }
  };

  const takeFile = (f: File) => {
    setPasteText('');
    void read({ kind: 'file', file: f });
  };

  const onPick = (e: React.ChangeEvent<HTMLInputElement>) => {
    const f = e.target.files?.[0];
    e.target.value = '';
    if (f) takeFile(f);
  };

  const onDrop = (e: React.DragEvent) => {
    e.preventDefault();
    setDragging(false);
    if (busy) return;
    const f = e.dataTransfer.files?.[0];
    if (f) takeFile(f);
  };

  const onToggleCheck = (checked: boolean) => {
    setCheckRequest(checked);
    setPreview(null);
    setDecodeError(null);
    if (source) void read(source, checked);
  };

  // stale: step 1 changed after the read, so what the preview says about the
  // check no longer holds. It is hidden and read again.
  const stale =
    !!preview && !result && !broadcasting && !broadcastError && checkedRequest !== (checkRequest ? signRequestB64 : null);
  useEffect(() => {
    if (stale && !busy && source) void read(source);
  }, [stale, busy]);

  const onBroadcast = async () => {
    if (!preview) return;
    setBroadcasting(true);
    setBroadcastError(null);
    try {
      const resp = await broadcastSignedTransaction(
        checkedRequest ? { signedTx: preview.txHex, signRequestB64: checkedRequest } : { signedTx: preview.txHex },
      );
      setResult({ txHash: resp.txHash });
      setCheckRequest(true);
      onBroadcastDone();
    } catch (err: any) {
      setBroadcastError(apiError(err, 'Broadcast failed'));
    } finally {
      setBroadcasting(false);
    }
  };

  if (result) {
    return (
      <div role="status" className="p-8 rounded-xl bg-gradient-card border border-border/50 text-center space-y-4">
        <div className="inline-flex items-center justify-center w-16 h-16 rounded-full bg-success/10 border border-success/30">
          <Check className="h-8 w-8 text-success" />
        </div>
        <h2 className="text-2xl font-semibold">
          Transaction broadcast
        </h2>
        <p className="text-muted-foreground">
          The signed transaction has been sent to the Decred network. Steps 1 and 2 were cleared for the next one.
        </p>
        <div className="p-3 rounded-lg bg-background border border-border break-all">
          <p className="text-xs text-muted-foreground mb-1">Transaction ID</p>
          <Link
            to={`/explorer/tx/${result.txHash}`}
            className="font-mono text-sm text-primary hover:underline inline-flex items-center gap-1"
          >
            {result.txHash}
            <ExternalLink className="h-3 w-3" />
          </Link>
        </div>
        <button
          type="button"
          onClick={resetAll}
          className="px-6 py-2 rounded-lg bg-gradient-primary text-white font-semibold transition"
        >
          New transaction
        </button>
      </div>
    );
  }

  const externalTotal = preview
    ? preview.outputs.filter((o) => !o.isChange).reduce((s, o) => s + o.amountAtoms, 0)
    : 0;
  const highFee = !!preview?.feeKnown && preview.feeAtoms > HIGH_FEE_ATOMS;

  return (
    <div className={cardClass}>
      <CardHeader
        icon={UploadCloud}
        variant="section"
        title="3. Import and broadcast"
        subtitle="Load the signed transaction from the device, check the details, then broadcast."
        className="mb-4"
      />

      {signRequestB64 ? (
        <label className="mb-4 flex items-center gap-2 text-sm">
          <input
            type="checkbox"
            checked={checkRequest}
            disabled={busy}
            onChange={(e) => onToggleCheck(e.target.checked)}
            className="accent-primary"
          />
          Check the signed transaction against the transaction built in step 1
        </label>
      ) : (
        <p className="mb-4 flex items-start gap-2 text-sm text-muted-foreground">
          <Info className="h-4 w-4 mt-0.5 shrink-0" aria-hidden="true" />
          <span>Step 1 holds no transaction. A signed transaction you load is shown, but not checked against one.</span>
        </p>
      )}

      <input
        ref={inputRef}
        type="file"
        accept=".dcrtx"
        aria-label="Signed transaction file"
        onChange={onPick}
        className="hidden"
      />

      <div className="space-y-3">
        {source && source.kind !== 'paste' ? (
          <div className="p-4 rounded-xl bg-background border border-border flex items-start gap-3">
            {source.kind === 'file' ? (
              <FileUp className="h-5 w-5 text-primary mt-0.5 shrink-0" />
            ) : (
              <QrCode className="h-5 w-5 text-primary mt-0.5 shrink-0" />
            )}
            <div className="min-w-0 flex-1">
              {source.kind === 'file' ? (
                <>
                  <div className="font-medium truncate">{source.file.name}</div>
                  <div className="text-xs text-muted-foreground">{source.file.size} bytes</div>
                </>
              ) : (
                <div className="font-medium">Scanned with the camera</div>
              )}
            </div>
            <button
              type="button"
              onClick={resetAll}
              disabled={busy}
              className="text-xs text-muted-foreground hover:text-foreground disabled:opacity-50 disabled:cursor-not-allowed"
            >
              Clear
            </button>
          </div>
        ) : !hasFiles ? null : (
          <button
            type="button"
            disabled={busy}
            onClick={() => inputRef.current?.click()}
            onDragOver={(e) => {
              e.preventDefault();
              setDragging(true);
            }}
            onDragLeave={() => setDragging(false)}
            onDrop={onDrop}
            className={`w-full cursor-pointer rounded-xl border-2 border-dashed p-8 text-center transition-colors focus:outline-none focus-visible:border-primary disabled:opacity-50 disabled:cursor-not-allowed ${
              dragging ? 'border-primary bg-primary/5' : 'border-border/60 hover:border-primary/50 hover:bg-muted/10'
            }`}
          >
            <UploadCloud className="mx-auto h-9 w-9 text-muted-foreground" />
            <span className="mt-2 block font-medium">Drop the signed file here, or click to choose</span>
            <span className="mt-1 block text-xs text-muted-foreground">
              The device saves it as transaction-signed.dcrtx in the Airlock folder of the Decred app.
            </span>
          </button>
        )}

        <QrScanner
          label="Scan the signed transaction with the camera"
          disabled={busy}
          onResult={(text) => {
            setPasteText('');
            void read({ kind: 'scan', text });
          }}
        />

        {pasteOpen ? (
          <div>
            <label htmlFor={`${fieldId}-paste`} className="block text-sm text-muted-foreground mb-1">
              Text of the device's QR code (UR:DCR-SIGNED-TX), or the signed transaction as hex
            </label>
            <textarea
              id={`${fieldId}-paste`}
              value={pasteText}
              disabled={busy}
              onChange={(e) => {
                setPasteText(e.target.value);
                setSource(null);
                setPreview(null);
                setDecodeError(null);
                setBroadcastError(null);
              }}
              rows={3}
              placeholder="UR:DCR-SIGNED-TX/… or hex"
              className="w-full px-3 py-2 rounded-lg bg-background border border-border text-foreground focus:outline-none focus:border-primary font-mono text-xs resize-y disabled:opacity-50"
            />
            <button
              type="button"
              onClick={() => void read({ kind: 'paste', text: pasteText })}
              disabled={busy || !pasteText.trim()}
              className={
                preview
                  ? `mt-2 ${outlineClass}`
                  : 'mt-2 px-4 py-2 rounded-lg bg-gradient-primary text-white font-semibold text-sm transition inline-flex items-center gap-2 disabled:opacity-50 disabled:cursor-not-allowed'
              }
            >
              {decoding && source?.kind === 'paste' ? (
                <Loader2 className="h-4 w-4 animate-spin" />
              ) : (
                <ShieldCheck className="h-4 w-4" />
              )}
              {decoding && source?.kind === 'paste' ? 'Reading…' : 'Read transaction'}
            </button>
          </div>
        ) : (
          <div>
            <button type="button" onClick={() => setPasteOpen(true)} disabled={busy} className={textButtonClass}>
              Paste the transaction instead
            </button>
          </div>
        )}
      </div>

      {decoding && source?.kind !== 'paste' && (
        <div role="status" className="mt-3 flex items-center gap-2 text-sm text-muted-foreground">
          <Spinner className="h-4 w-4" />
          Reading the transaction…
        </div>
      )}

      {decodeError && (
        <Alert tone="error" className="mt-3">
          <p className="break-words">{decodeError.message}</p>
          {decodeError.checked && (
            <p className="mt-2">
              This read was checked against the transaction built in step 1. If you built it again after taking it
              to the device, the device signed the earlier one. Take the current one to the device and sign again.
            </p>
          )}
          {decodeError.plainFile && (
            <p className="mt-2">
              This may be the file downloaded in step 2. The device saves its answer as transaction-signed.dcrtx.
            </p>
          )}
        </Alert>
      )}

      {preview && !stale && (
        <div className="mt-4 space-y-3">
          {preview.requestChecked ? (
            <Alert tone="success" icon={ShieldCheck} title="Matches the transaction built in step 1">
              Its signatures are valid.
            </Alert>
          ) : (
            <Alert tone="warning" title="Not checked against step 1">
              {unchecked === 'none' && 'Step 1 holds no transaction. '}
              {unchecked === 'off' && 'You switched the check off. '}
              Compare every recipient and amount below with what you approved on the device before you broadcast.
            </Alert>
          )}

          <div className="p-4 rounded-xl bg-background border border-border space-y-3">
            <div>
              <p className="text-xs text-muted-foreground mb-1">Transaction ID</p>
              <p className="font-mono text-xs break-all">{preview.txid}</p>
            </div>
            <div>
              <p className="text-xs text-muted-foreground mb-1">Outputs</p>
              <div className="space-y-1">
                {preview.outputs.map((o) => {
                  const addrs =
                    o.addresses && o.addresses.length > 0
                      ? o.addresses
                      : o.address
                        ? [o.address]
                        : [];
                  const scUpper = (o.scriptClass || '').toUpperCase();
                  const showScriptClass =
                    addrs.length !== 1 ||
                    (scUpper !== '' && scUpper !== 'PUBKEYHASH' && scUpper !== 'SCRIPTHASH');
                  return (
                    <div
                      key={o.index}
                      className={`flex items-start justify-between gap-3 text-sm ${
                        o.isChange ? 'mt-2 pt-2 border-t border-border/30' : ''
                      }`}
                    >
                      <span className="min-w-0 space-y-0.5">
                        {addrs.map((addr, idx) => (
                          <AddressGroups
                            key={`${addr}-${idx}`}
                            value={addr}
                            className="text-sm block"
                            variant={o.isChange ? 'change' : 'default'}
                          />
                        ))}
                        {showScriptClass && (
                          <span className="font-mono text-xs break-all text-muted-foreground block">
                            {scriptClassLabel(o.scriptClass)}
                          </span>
                        )}
                        {o.isChange && (
                          <span className="block text-xs text-warning/80">
                            Change - comes back to your wallet
                          </span>
                        )}
                      </span>
                      <span className="shrink-0">{formatAtoms(o.amountAtoms)} DCR</span>
                    </div>
                  );
                })}
              </div>
            </div>
            <div className="space-y-2 text-sm pt-2 border-t border-border/50">
              <div className="flex justify-between">
                <span className="text-muted-foreground">Leaving wallet (external)</span>
                <span className="font-semibold">{formatAtoms(externalTotal)} DCR</span>
              </div>
              <div className="flex justify-between">
                <span className="text-muted-foreground">Network fee</span>
                <span>{preview.feeKnown ? `${formatAtoms(preview.feeAtoms)} DCR` : 'unknown'}</span>
              </div>
              <div className="flex justify-between">
                <span className="text-muted-foreground">Size</span>
                <span>{preview.sizeBytes} bytes</span>
              </div>
            </div>
          </div>

          {highFee && (
            <Alert tone="warning" icon={AlertCircle}>
              This fee is unusually high ({formatAtoms(preview.feeAtoms)} DCR). Double-check before broadcasting.
            </Alert>
          )}
          {!preview.feeKnown && (
            <Alert tone="info">
              The fee could not be determined. The transaction does not carry its input amounts.
            </Alert>
          )}

          {broadcastError && (
            <Alert tone="error">
              <p className="break-words">{broadcastError}</p>
            </Alert>
          )}

          <div className="flex justify-end">
            <button
              type="button"
              onClick={onBroadcast}
              disabled={busy}
              className="px-6 py-3 rounded-lg bg-gradient-primary text-white font-semibold transition inline-flex items-center gap-2 disabled:opacity-50 disabled:cursor-not-allowed"
            >
              {broadcasting ? <Loader2 className="h-5 w-5 animate-spin" /> : <Send className="h-5 w-5" />}
              {broadcasting ? 'Broadcasting…' : 'Broadcast'}
            </button>
          </div>
        </div>
      )}
    </div>
  );
};

// DeviceBalancePanel exports the balance of one account, with its USD value,
// for the display of the device. The device never signs against these figures.
const DeviceBalancePanel = () => {
  const [open, setOpen] = useState(false);
  const [data, setData] = useState<DeviceBalanceExport | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [selectedFp, setSelectedFp] = useState<string | null>(null);
  const bodyId = useId();

  const load = () => {
    setLoading(true);
    setError(null);
    fetchDeviceBalance()
      .then(setData)
      .catch((err: any) => {
        setError(apiError(err, 'Failed to build the balance update'));
        setData(null);
      })
      .finally(() => setLoading(false));
  };

  // The balances are collected on the first open, not with the page.
  const toggle = () => {
    if (!open && !data && !loading) load();
    setOpen(!open);
  };

  const selected = data?.accounts.find((a) => a.fp === selectedFp) ?? data?.accounts[0] ?? null;

  const onDownload = () => {
    if (!data || !selected) return;
    downloadBlob(b64ToBytes(selected.balanceB64), data.fileName, 'text/plain');
  };

  const refresh = (
    <button type="button" onClick={load} className={smallOutlineClass}>
      <RotateCcw className="h-4 w-4" />
      Refresh
    </button>
  );

  return (
    <div className={cardClass}>
      <CardHeader
        icon={QrCode}
        variant="section"
        title="Show the balance on the device"
        subtitle="Optional. Fills the balance box on the home screen of the Decred app. For display only: signing never relies on these figures."
        actions={
          <button
            type="button"
            onClick={toggle}
            aria-expanded={open}
            aria-controls={bodyId}
            className="text-sm text-muted-foreground hover:text-foreground inline-flex items-center gap-1"
          >
            {open ? 'Hide' : 'Show'}
            {open ? (
              <ChevronUp className="h-4 w-4" aria-hidden="true" />
            ) : (
              <ChevronDown className="h-4 w-4" aria-hidden="true" />
            )}
          </button>
        }
      />

      {open && (
        <div id={bodyId} className="mt-4">
          {loading ? (
            <div role="status" className="flex items-center gap-2 text-muted-foreground text-sm">
              <Spinner className="h-4 w-4" />
              Collecting balances…
            </div>
          ) : error ? (
            <div className="space-y-3">
              <Alert tone="error">
                <p className="break-words">{error}</p>
              </Alert>
              <button type="button" onClick={load} className={smallOutlineClass}>
                <RotateCcw className="h-4 w-4" />
                Retry
              </button>
            </div>
          ) : data && selected ? (
            <div className="space-y-4">
              <div className="space-y-2 text-sm">
                {data.accounts.map((a) => (
                  <label key={a.fp} className="flex items-center justify-between gap-3 cursor-pointer">
                    <span className="min-w-0 flex items-center gap-2">
                      <input
                        type="radio"
                        name="device-balance-account"
                        checked={a.fp === selected.fp}
                        onChange={() => setSelectedFp(a.fp)}
                        className="accent-primary"
                      />
                      <span className="truncate">{a.name}</span>
                      <span className="font-mono text-xs text-muted-foreground shrink-0">fingerprint {a.fp}</span>
                    </span>
                    <span className="shrink-0">{formatAtoms(a.atoms)} DCR</span>
                  </label>
                ))}
                <div className="flex justify-between gap-3 pt-2 border-t border-border/50">
                  <span className="text-muted-foreground">Exchange rate</span>
                  <span className="text-right">
                    {data.rateUsd > 0
                      ? `$${data.rateUsd.toFixed(4)} / DCR`
                      : 'Not available. The export carries no USD value.'}
                  </span>
                </div>
                <div className="flex justify-between gap-3">
                  <span className="text-muted-foreground">As of</span>
                  <span>{new Date(data.asOf * 1000).toLocaleString()}</span>
                </div>
                <div className="flex justify-between gap-3">
                  <span className="text-muted-foreground">Next receive address</span>
                  <span className="text-right">
                    #{selected.nextIndex}. A Decred app that reads it shows this address under Receive.
                  </span>
                </div>
              </div>
              {refresh}
              <HandOff
                file={{
                  label: `Download ${data.fileName}`,
                  onDownload,
                  note: 'Copy it to the Airlock folder of the Decred app. On the device, choose "Airlock Files" and open it.',
                }}
                parts={[selected.balanceUR]}
              />
            </div>
          ) : data ? (
            <div className="space-y-3">
              <p className="text-sm text-muted-foreground">
                No account of this wallet carries a device fingerprint. Pair an account from the device first.
              </p>
              {refresh}
            </div>
          ) : null}
        </div>
      )}
    </div>
  );
};

export const OfflineSigningTab = () => {
  const [construct, setConstruct] = useState<SignRequestExport | null>(null);
  // round restarts step 1 and the balance card after a broadcast.
  const [round, setRound] = useState(0);
  const { signingDevice } = useWalletReady();
  const device = signingDeviceInfo(signingDevice);
  const [choosing, setChoosing] = useState(false);
  const [saving, setSaving] = useState(false);
  const [saveError, setSaveError] = useState<string | null>(null);
  // A transaction built for one device is not taken to another.
  const built = construct && construct.device === device.id ? construct : null;

  const changeDevice = async (next: SigningDevice) => {
    if (next === device.id) {
      setChoosing(false);
      return;
    }
    setSaving(true);
    setSaveError(null);
    try {
      await setSigningDevice(next);
      refreshWalletReady();
      setConstruct(null);
      setRound((r) => r + 1);
      setChoosing(false);
    } catch (err: any) {
      setSaveError(apiError(err, 'Could not change the signing device'));
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="space-y-6">
      <div className="p-4 rounded-xl bg-muted/10 border border-border/50 flex items-start gap-3">
        <ShieldCheck className="h-5 w-5 text-primary mt-0.5 shrink-0" />
        <div>
          <h2 className="text-base font-semibold">
            Sign with a {device.id === 'passport' ? `${device.maker} ${device.name}` : device.name}
          </h2>
          <p className="mt-1 text-sm text-muted-foreground">
            {device.id === 'passport'
              ? 'Spend from the Decred app of an air-gapped Passport Prime.'
              : 'Spend from an air-gapped Keystone 3 Pro running the Decred firmware.'}{' '}
            Build the transaction here, sign it on the device, then load the signed transaction here and broadcast
            it. Where the device says "Koban", use this dashboard. The keys never leave the device.
          </p>
          <p className="mt-1 text-sm text-muted-foreground">
            To sign a message with the device, use{' '}
            <Link to="../sign" className="text-primary hover:underline">
              Sign & Verify
            </Link>
            .
          </p>
          <p className="mt-2 text-sm">
            <span className="text-muted-foreground">Signing device of this wallet:</span>{' '}
            <span className="font-medium">{device.name}</span>{' '}
            <button
              type="button"
              onClick={() => {
                setSaveError(null);
                setChoosing(true);
              }}
              className={textButtonClass}
            >
              Change
            </button>
          </p>
        </div>
        <img src={device.logo} alt={device.maker} className="hidden sm:block h-5 w-auto ml-auto shrink-0 mt-0.5" />
      </div>
      {choosing && (
        <SigningDeviceDialog
          detected={null}
          initial={device.id}
          title="Signing device of this wallet"
          confirmLabel="Save"
          busy={saving}
          error={saveError}
          onClose={() => setChoosing(false)}
          onConfirm={(next) => void changeDevice(next)}
        />
      )}
      <BuildPanel key={`build-${round}`} construct={built} onRequest={setConstruct} />
      <SignOnDevicePanel construct={built} hasFiles={device.hasFiles} />
      <ImportSignedPanel
        signRequestB64={built?.signRequestB64 ?? null}
        hasFiles={device.hasFiles}
        onBroadcast={() => {
          setConstruct(null);
          setRound((r) => r + 1);
        }}
      />
      {device.hasBalance && <DeviceBalancePanel key={`balance-${round}`} />}
    </div>
  );
};
