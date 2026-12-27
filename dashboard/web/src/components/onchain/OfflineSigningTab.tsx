// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useEffect, useRef, useState } from 'react';
import { Link } from 'react-router-dom';
import {
  AlertCircle,
  Check,
  Download,
  ExternalLink,
  FileUp,
  Loader2,
  Plus,
  QrCode,
  RotateCcw,
  Send,
  ShieldCheck,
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
  getAccounts,
} from '../../services/api';
import { AddressGroups } from '../AddressGroups';
import { useLatestRequest } from '../../hooks/useLatestRequest';
import { formatAtoms, parseDcrAmount, validateDcrAmount } from '../../utils/amounts';
import { apiError } from '../../utils/apiError';
import { b64ToBytes, blobToB64 } from '../../utils/base64';
import { downloadBlob } from '../../utils/files';
import { Alert } from '../common/Alert';
import { CardHeader } from '../common/CardHeader';
import { AnimatedQr } from '../airgap/AnimatedQr';
import { QrScanner } from '../airgap/QrScanner';

// Above 1 DCR a fee is almost certainly a mistake; we soft-warn (non-blocking).
const HIGH_FEE_ATOMS = 100_000_000;



const scriptClassLabel = (sc: string): string => (sc === 'NULL_DATA' ? 'OP_RETURN' : sc);

// ExportUnsignedPanel builds an unsigned transaction from the active wallet and
// downloads it for an air-gapped device (e.g. a Foundation Passport) to sign. It
// uses no private keys, so it works for watch-only wallets.
type OutputRow = { recipient: string; amount: string };

// onRequest reports the request built last, or null once it is out of date,
// so the import panel can check the signed transaction against it.
const ExportUnsignedPanel = ({ onRequest }: { onRequest: (signRequestB64: string | null) => void }) => {
  const [accounts, setAccounts] = useState<AccountInfo[]>([]);
  const [accountsError, setAccountsError] = useState<string | null>(null);
  const [sourceAccount, setSourceAccount] = useState<number | null>(null);
  const [outputs, setOutputs] = useState<OutputRow[]>([{ recipient: '', amount: '' }]);
  const [sendAll, setSendAll] = useState(false);
  const [building, setBuilding] = useState(false);
  const [buildError, setBuildError] = useState<string | null>(null);
  const [construct, setConstruct] = useState<SignRequestExport | null>(null);
  const buildReq = useLatestRequest();

  useEffect(() => {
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
      });
  }, []);

  // Any input change invalidates a previously built transaction, including one
  // still being built, so a stale unsigned tx is never downloaded.
  const invalidate = () => {
    buildReq.cancel();
    setBuilding(false);
    setConstruct(null);
    setBuildError(null);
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
    setConstruct(null);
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
      if (current()) {
        setConstruct(resp);
        onRequest(resp.signRequestB64);
      }
    } catch (err: any) {
      if (current()) setBuildError(apiError(err, 'Failed to build transaction'));
    } finally {
      if (current()) setBuilding(false);
    }
  };

  const onDownload = () => {
    if (!construct) return;
    downloadBlob(b64ToBytes(construct.signRequestB64), 'unsigned.dcrtx', 'application/octet-stream');
  };

  return (
    <div className="p-6 rounded-xl bg-gradient-card border border-border/50">
      <CardHeader
        icon={Download}
        variant="section"
        title="1. Export an unsigned transaction"
        subtitle="Build a transaction here, then move the downloaded file to your hardware wallet to sign it."
        className="mb-4"
      />

      {accountsError ? (
        <div className="flex items-center gap-2 text-destructive text-sm">
          <AlertCircle className="h-4 w-4" />
          {accountsError}
        </div>
      ) : accounts.length === 0 ? (
        <div className="text-muted-foreground text-sm">No accounts available.</div>
      ) : (
        <div className="space-y-4">
          <div>
            <label className="block text-sm text-muted-foreground mb-1">From account</label>
            <select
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
              <label className="block text-sm text-muted-foreground">
                {sendAll ? 'Recipient' : outputs.length > 1 ? 'Recipients' : 'Recipient'}
              </label>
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
                return (
                  <div key={i} className="space-y-2">
                    <div className="flex items-start gap-2">
                      <input
                        type="text"
                        value={o.recipient}
                        onChange={(e) => updateOutput(i, { recipient: e.target.value })}
                        placeholder="DsXXXX… or TsXXXX…"
                        className="flex-1 min-w-0 px-3 py-2 rounded-lg bg-background border border-border text-foreground focus:outline-none focus:border-primary font-mono text-sm"
                      />
                      {!sendAll && outputs.length > 1 && (
                        <button
                          type="button"
                          onClick={() => removeOutput(i)}
                          aria-label="Remove output"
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
                      className={`w-full px-3 py-2 rounded-lg bg-background border text-foreground focus:outline-none disabled:opacity-50 ${
                        amountError && o.amount ? 'border-destructive' : 'border-border focus:border-primary'
                      }`}
                    />
                    {amountError && o.amount && <p className="text-xs text-destructive">{amountError}</p>}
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
            {building ? 'Building…' : 'Build unsigned transaction'}
          </button>

          {buildError && (
            <div className="flex items-start gap-2 text-sm text-destructive">
              <AlertCircle className="h-4 w-4 mt-0.5 shrink-0" />
              <span>{buildError}</span>
            </div>
          )}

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
              <div className="flex flex-wrap gap-2">
                <button
                  type="button"
                  onClick={onDownload}
                  className="px-4 py-2 rounded-lg bg-gradient-primary text-white font-semibold text-sm transition inline-flex items-center gap-2"
                >
                  <Download className="h-4 w-4" />
                  Download unsigned.dcrtx
                </button>
              </div>
              <div className="pt-2">
                <AnimatedQr parts={construct.signRequestParts} caption="…or scan this with your Passport" />
              </div>
              <p className="text-xs text-muted-foreground">
                Put the file into the Airlock folder of the Decred app, or use "Scan QR" on the device.
                Verify the amount and recipient on the device before approving, then import what it
                returns below.
              </p>
            </div>
          )}
        </div>
      )}
    </div>
  );
};

// ImportSignedPanel decodes a signed transaction (a .dcrtx file or pasted hex)
// into a verification preview, then broadcasts it. Broadcasting uses no private
// keys, so it works for watch-only wallets.
const ImportSignedPanel = ({ signRequestB64 }: { signRequestB64: string | null }) => {
  const [file, setFile] = useState<File | null>(null);
  const [checkRequest, setCheckRequest] = useState(true);
  // The request the shown preview was checked against, sent again on broadcast.
  const [checkedRequest, setCheckedRequest] = useState<string | null>(null);
  const [pasteText, setPasteText] = useState('');
  const [decoding, setDecoding] = useState(false);
  const [decodeError, setDecodeError] = useState<string | null>(null);
  const [preview, setPreview] = useState<SignedTxPreview | null>(null);
  const [broadcasting, setBroadcasting] = useState(false);
  const [broadcastError, setBroadcastError] = useState<string | null>(null);
  const [result, setResult] = useState<{ txHash: string } | null>(null);
  const [dragging, setDragging] = useState(false);
  const inputRef = useRef<HTMLInputElement | null>(null);

  const resetAll = () => {
    setFile(null);
    setPasteText('');
    setDecoding(false);
    setDecodeError(null);
    setPreview(null);
    setBroadcasting(false);
    setBroadcastError(null);
    setResult(null);
  };

  const takeFile = (f: File) => {
    setFile(f);
    setPasteText('');
    setPreview(null);
    setDecodeError(null);
    setResult(null);
  };

  const onPick = (e: React.ChangeEvent<HTMLInputElement>) => {
    const f = e.target.files?.[0];
    e.target.value = '';
    if (f) takeFile(f);
  };

  const onDrop = (e: React.DragEvent) => {
    e.preventDefault();
    setDragging(false);
    const f = e.dataTransfer.files?.[0];
    if (f) takeFile(f);
  };

  // scanned is the text of codes read with the camera, decoded at once.
  const onDecode = async (scanned?: string) => {
    setDecoding(true);
    setDecodeError(null);
    setPreview(null);
    setResult(null);
    try {
      const input = scanned
        ? { signedTx: scanned }
        : file
          ? { signedTxB64: await blobToB64(file) }
          : pasteText.trim()
            ? { signedTx: pasteText }
            : null;
      if (!input) {
        setDecodeError('Choose a file or paste a signed transaction.');
        return;
      }
      const request = checkRequest ? signRequestB64 : null;
      setPreview(await decodeSignedTransaction(request ? { ...input, signRequestB64: request } : input));
      setCheckedRequest(request);
    } catch (err: any) {
      setDecodeError(apiError(err, 'Could not decode transaction'));
    } finally {
      setDecoding(false);
    }
  };

  const onBroadcast = async () => {
    if (!preview) return;
    setBroadcasting(true);
    setBroadcastError(null);
    try {
      const resp = await broadcastSignedTransaction(
        checkedRequest ? { signedTx: preview.txHex, signRequestB64: checkedRequest } : { signedTx: preview.txHex },
      );
      setResult({ txHash: resp.txHash });
    } catch (err: any) {
      setBroadcastError(apiError(err, 'Broadcast failed'));
    } finally {
      setBroadcasting(false);
    }
  };

  if (result) {
    return (
      <div className="p-8 rounded-xl bg-gradient-card border border-border/50 text-center space-y-4">
        <div className="inline-flex items-center justify-center w-16 h-16 rounded-full bg-success/10 border border-success/30">
          <Check className="h-8 w-8 text-success" />
        </div>
        <h2 className="text-2xl font-semibold">
          Transaction broadcast
        </h2>
        <p className="text-muted-foreground">
          The signed transaction has been sent to the Decred network.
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
          onClick={resetAll}
          className="px-6 py-2 rounded-lg bg-gradient-primary text-white font-semibold transition"
        >
          Broadcast another
        </button>
      </div>
    );
  }

  const externalTotal = preview
    ? preview.outputs.filter((o) => !o.isChange).reduce((s, o) => s + o.amountAtoms, 0)
    : 0;
  const highFee = !!preview?.feeKnown && preview.feeAtoms > HIGH_FEE_ATOMS;

  return (
    <div className="p-6 rounded-xl bg-gradient-card border border-border/50">
      <CardHeader
        icon={UploadCloud}
        variant="section"
        title="2. Import a signed transaction and broadcast"
        subtitle="Load the signed file from your hardware wallet, verify the details, then broadcast."
        className="mb-4"
      />

      <input ref={inputRef} type="file" onChange={onPick} className="hidden" />

      {file ? (
        <div className="p-4 rounded-xl bg-background border border-border flex items-start gap-3">
          <FileUp className="h-5 w-5 text-primary mt-0.5 shrink-0" />
          <div className="min-w-0 flex-1">
            <div className="font-medium truncate">{file.name}</div>
            <div className="text-xs text-muted-foreground">{file.size} bytes</div>
          </div>
          <button
            onClick={() => inputRef.current?.click()}
            className="text-xs text-muted-foreground hover:text-foreground inline-flex items-center gap-1"
          >
            <RotateCcw className="h-3.5 w-3.5" />
            Replace
          </button>
        </div>
      ) : (
        <div
          onClick={() => inputRef.current?.click()}
          onDragOver={(e) => {
            e.preventDefault();
            setDragging(true);
          }}
          onDragLeave={() => setDragging(false)}
          onDrop={onDrop}
          className={`cursor-pointer rounded-xl border-2 border-dashed p-8 text-center transition-colors ${
            dragging ? 'border-primary bg-primary/5' : 'border-border/60 hover:border-primary/50 hover:bg-muted/10'
          }`}
        >
          <UploadCloud className="mx-auto h-9 w-9 text-muted-foreground" />
          <p className="mt-2 font-medium">Drop the signed file here, or click to choose</p>
          <p className="mt-1 text-xs text-muted-foreground">Accepts the device's -signed.dcrtx file.</p>
        </div>
      )}

      <div className="mt-3">
        <label className="block text-sm text-muted-foreground mb-1">
          …or paste the signed transaction as hex or as UR:DCR-SIGNED-TX codes
        </label>
        <textarea
          value={pasteText}
          onChange={(e) => {
            setPasteText(e.target.value);
            setFile(null);
            setPreview(null);
            setDecodeError(null);
            setResult(null);
          }}
          rows={3}
          placeholder="0100000001…"
          className="w-full px-3 py-2 rounded-lg bg-background border border-border text-foreground focus:outline-none focus:border-primary font-mono text-xs resize-y"
        />
      </div>

      <div className="mt-3">
        <QrScanner
          label="Scan the signed transaction with the camera"
          disabled={decoding}
          onResult={(text) => {
            setFile(null);
            setPasteText(text);
            void onDecode(text);
          }}
        />
      </div>

      {signRequestB64 && (
        <label className="mt-3 flex items-center gap-2 text-sm text-muted-foreground">
          <input
            type="checkbox"
            checked={checkRequest}
            onChange={(e) => {
              setCheckRequest(e.target.checked);
              setPreview(null);
              setDecodeError(null);
            }}
            className="accent-primary"
          />
          Check it against the request built above
        </label>
      )}

      <div className="mt-3">
        <button
          type="button"
          onClick={() => void onDecode()}
          disabled={decoding || (!file && !pasteText.trim())}
          className="px-4 py-2 rounded-lg border border-border text-sm transition inline-flex items-center gap-2 hover:bg-muted/20 disabled:opacity-50 disabled:cursor-not-allowed"
        >
          {decoding ? <Loader2 className="h-4 w-4 animate-spin" /> : <ShieldCheck className="h-4 w-4" />}
          {decoding ? 'Decoding…' : 'Decode & verify'}
        </button>
      </div>

      {decodeError && (
        <div className="mt-3 flex items-start gap-2 text-sm text-destructive">
          <AlertCircle className="h-4 w-4 mt-0.5 shrink-0" />
          <span className="break-words">{decodeError}</span>
        </div>
      )}

      {preview && (
        <div className="mt-4 space-y-3">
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

          {preview.requestChecked ? (
            <div className="flex items-start gap-2 p-3 rounded-lg bg-success/10 border border-success/30 text-sm">
              <ShieldCheck className="h-4 w-4 mt-0.5 shrink-0 text-success" />
              <span>This is the transaction requested above, and its signatures are valid.</span>
            </div>
          ) : (
            <div className="flex items-start gap-2 p-3 rounded-lg bg-muted/20 border border-border/50 text-sm text-muted-foreground">
              <AlertCircle className="h-4 w-4 mt-0.5 shrink-0" />
              <span>Not checked against a sign request. Compare the outputs below with what you approved on the device.</span>
            </div>
          )}

          {highFee && (
            <Alert tone="warning" icon={AlertCircle}>
              This fee is unusually high ({formatAtoms(preview.feeAtoms)} DCR). Double-check before broadcasting.
            </Alert>
          )}
          {!preview.feeKnown && (
            <div className="flex items-start gap-2 p-3 rounded-lg bg-muted/20 border border-border/50 text-sm text-muted-foreground">
              <AlertCircle className="h-4 w-4 mt-0.5 shrink-0" />
              <span>Fee could not be determined (input amounts missing from the transaction).</span>
            </div>
          )}

          {broadcastError && (
            <div className="flex items-start gap-2 text-sm text-destructive">
              <AlertCircle className="h-4 w-4 mt-0.5 shrink-0" />
              <span className="break-words">{broadcastError}</span>
            </div>
          )}

          <div className="flex justify-end">
            <button
              type="button"
              onClick={onBroadcast}
              disabled={broadcasting}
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

// DeviceBalancePanel exports the balance of an account, with its value at the
// current DCR/USD rate, for the air-gapped device's display: a balance.dcr file
// for the Airlock folder or a QR code to scan. One export carries one account,
// named by its fingerprint, the same value the device checks on sign requests.
// Display only: the device never spends or verifies against these figures.
const DeviceBalancePanel = () => {
  const [data, setData] = useState<DeviceBalanceExport | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [selectedFp, setSelectedFp] = useState<string | null>(null);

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
  useEffect(load, []);

  const selected = data?.accounts.find((a) => a.fp === selectedFp) ?? data?.accounts[0] ?? null;

  const onDownload = () => {
    if (!data || !selected) return;
    downloadBlob(b64ToBytes(selected.balanceB64), data.fileName, 'text/plain');
  };

  return (
    <div className="p-6 rounded-xl bg-gradient-card border border-border/50">
      <CardHeader
        icon={QrCode}
        variant="section"
        title="3. Update the device balance display"
        subtitle={
          <>
            Send an account balance and its value to the device. Informational only -
            signing and verification never rely on these figures.
          </>
        }
        className="mb-4"
      />

      {loading ? (
        <div className="flex items-center gap-2 text-muted-foreground text-sm">
          <Loader2 className="h-4 w-4 animate-spin" />
          Collecting balances…
        </div>
      ) : error ? (
        <div className="space-y-3">
          <div className="flex items-start gap-2 text-sm text-destructive">
            <AlertCircle className="h-4 w-4 mt-0.5 shrink-0" />
            <span className="break-words">{error}</span>
          </div>
          <button
            type="button"
            onClick={load}
            className="px-3 py-1.5 rounded-lg border border-border text-sm text-muted-foreground hover:text-foreground hover:border-primary/50 transition-colors inline-flex items-center gap-1.5"
          >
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
                  <span className="font-mono">{a.fp}</span>
                  <span className="text-muted-foreground truncate">· {a.name}</span>
                </span>
                <span className="shrink-0">{formatAtoms(a.atoms)} DCR</span>
              </label>
            ))}
            <div className="flex justify-between pt-2 border-t border-border/50">
              <span className="text-muted-foreground">Exchange rate</span>
              <span>{data.rateUsd > 0 ? `$${data.rateUsd.toFixed(4)} / DCR` : 'unavailable - fiat omitted'}</span>
            </div>
            <div className="flex justify-between">
              <span className="text-muted-foreground">As of</span>
              <span>{new Date(data.asOf * 1000).toLocaleString()}</span>
            </div>
          </div>
          <div className="flex flex-wrap gap-2">
            <button
              type="button"
              onClick={onDownload}
              className="px-4 py-2 rounded-lg bg-gradient-primary text-white font-semibold text-sm transition inline-flex items-center gap-2"
            >
              <Download className="h-4 w-4" />
              Download {data.fileName}
            </button>
            <button
              type="button"
              onClick={load}
              className="px-3 py-1.5 rounded-lg border border-border text-sm text-muted-foreground hover:text-foreground hover:border-primary/50 transition-colors inline-flex items-center gap-1.5"
            >
              <RotateCcw className="h-4 w-4" />
              Refresh
            </button>
          </div>
          <div className="pt-2">
            <AnimatedQr parts={[selected.balanceUR]} caption="…or scan this with your Passport" />
          </div>
          <p className="text-xs text-muted-foreground">
            Put {data.fileName} into the Airlock folder of the Decred app - the device reads it when
            the app starts. The device shows it for the account with this fingerprint.
          </p>
        </div>
      ) : null}
    </div>
  );
};

export const OfflineSigningTab = () => {
  const [signRequestB64, setSignRequestB64] = useState<string | null>(null);
  return (
    <div className="space-y-6">
      <div className="p-4 rounded-xl bg-muted/10 border border-border/50 flex items-start gap-3">
        <ShieldCheck className="h-5 w-5 text-primary mt-0.5 shrink-0" />
        <div>
          <h2 className="text-base font-semibold">Foundation Passport Hardware Wallet</h2>
          <p className="mt-1 text-sm text-muted-foreground">
            Spend from the Decred app of an air-gapped Foundation Passport Prime: export an unsigned
            transaction, sign it on the device, then import what it returns here to broadcast. Your
            keys never leave the device.
          </p>
        </div>
        <img
          src="/images/foundation.svg"
          alt="Foundation"
          className="hidden sm:block h-5 w-auto ml-auto shrink-0 mt-0.5"
        />
      </div>
      <ExportUnsignedPanel onRequest={setSignRequestB64} />
      <ImportSignedPanel signRequestB64={signRequestB64} />
      <DeviceBalancePanel />
    </div>
  );
};
