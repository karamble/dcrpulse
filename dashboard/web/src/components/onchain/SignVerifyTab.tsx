// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useEffect, useRef, useState } from 'react';
import { BadgeCheck, PenLine, SearchCheck } from 'lucide-react';
import {
  buildAirgapMessageRequest,
  getAccounts,
  readAirgapMessageSignature,
  signMessage,
  type AirgapMessageRequest,
  type AirgapSignatureInput,
  validateAddress,
  verifyMessage,
  type ValidateAddressResponse,
} from '../../services/api';
import { useWalletReady } from '../../hooks/useWalletReady';
import { signingDeviceInfo, urLinesFile } from '../../utils/signingDevice';
import { apiError } from '../../utils/apiError';
import { b64ToBytes, blobToB64 } from '../../utils/base64';
import { downloadBlob } from '../../utils/files';
import { AnimatedQr } from '../airgap/AnimatedQr';
import { QrScanner } from '../airgap/QrScanner';
import { Alert } from '../common/Alert';
import { CardHeader } from '../common/CardHeader';
import { CopyButton } from '../common/CopyButton';
import { Spinner } from '../common/Spinner';
import { PassphraseModal } from '../wallet/PassphraseModal';

const CARD = 'p-6 rounded-xl bg-gradient-card border border-border/50';
const LABEL = 'block text-sm text-muted-foreground mb-1';
const FIELD =
  'w-full px-3 py-2 rounded-lg bg-background border border-border text-foreground focus:outline-none focus:border-primary';
const BUTTON =
  'px-4 py-2 rounded-lg bg-gradient-primary text-white font-semibold text-sm transition hover:opacity-90 disabled:opacity-50 disabled:cursor-not-allowed';
const OUTLINE =
  'px-4 py-2 rounded-lg border border-border text-sm transition hover:bg-muted/20 disabled:opacity-50';

type AccountNames = Record<number, string>;

const CheckAddress = ({ names }: { names: AccountNames }) => {
  const [address, setAddress] = useState('');
  const [result, setResult] = useState<ValidateAddressResponse | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    setResult(null);
    setError(null);
    const a = address.trim();
    if (!a) return undefined;
    let alive = true;
    const t = setTimeout(() => {
      validateAddress(a)
        .then((r) => alive && setResult(r))
        .catch((err) => alive && setError(apiError(err, 'Could not check the address')));
    }, 300);
    return () => {
      alive = false;
      clearTimeout(t);
    };
  }, [address]);

  return (
    <div className={CARD}>
      <CardHeader
        icon={SearchCheck}
        variant="section"
        title="Check an address"
        subtitle="See whether an address is valid and whether it belongs to this wallet."
        className="mb-4"
      />
      <label className={LABEL} htmlFor="check-address">Address</label>
      <input
        id="check-address"
        value={address}
        onChange={(e) => setAddress(e.target.value)}
        placeholder="Enter an address to check"
        spellCheck={false}
        className={`${FIELD} font-mono text-sm`}
      />
      {error && <Alert tone="error" className="mt-3">{error}</Alert>}
      {result && !result.isValid && <Alert tone="error" className="mt-3">Invalid address</Alert>}
      {result && result.isValid && !result.isMine && (
        <Alert tone="info" className="mt-3">Valid address, not in this wallet</Alert>
      )}
      {result && result.isValid && result.isMine && (
        <Alert tone="success" className="mt-3">
          <div>In this wallet</div>
          <dl className="mt-2 grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-xs">
            <dt className="text-muted-foreground">Account</dt>
            <dd>{names[result.accountNumber] ?? `Account ${result.accountNumber}`}</dd>
            <dt className="text-muted-foreground">Branch</dt>
            <dd>{result.isInternal ? 'Change' : 'Receive'}</dd>
            <dt className="text-muted-foreground">Index</dt>
            <dd className="tabular-nums">{result.index}</dd>
          </dl>
        </Alert>
      )}
    </div>
  );
};

const SignMessage = () => {
  const [address, setAddress] = useState('');
  const [message, setMessage] = useState('');
  const [signature, setSignature] = useState('');
  const [asking, setAsking] = useState(false);

  // A signature belongs to one address and one exact message.
  useEffect(() => setSignature(''), [address, message]);

  const sign = async (passphrase: string) => {
    const sig = await signMessage(address.trim(), message, passphrase);
    setSignature(sig);
    setAsking(false);
  };

  return (
    <div className={CARD}>
      <CardHeader
        icon={PenLine}
        variant="section"
        title="Sign a message"
        subtitle="Prove you hold an address by signing a message with its key."
        className="mb-4"
      />
      <div className="space-y-4">
        <div>
          <label className={LABEL} htmlFor="sign-address">Address</label>
          <input
            id="sign-address"
            value={address}
            onChange={(e) => setAddress(e.target.value)}
            placeholder="One of this wallet's addresses"
            spellCheck={false}
            className={`${FIELD} font-mono text-sm`}
          />
        </div>
        <div>
          <label className={LABEL} htmlFor="sign-message">Message</label>
          <textarea
            id="sign-message"
            value={message}
            onChange={(e) => setMessage(e.target.value)}
            rows={4}
            placeholder="The message to sign, exactly as the other side will check it"
            className={`${FIELD} text-sm`}
          />
        </div>
        <button
          type="button"
          onClick={() => setAsking(true)}
          disabled={!address.trim() || !message}
          className={BUTTON}
        >
          Sign
        </button>
        {signature && (
          <div className="p-3 rounded-lg bg-background/50 border border-border/50">
            <div className="flex items-center justify-between gap-2 mb-1">
              <span className="text-xs text-muted-foreground">Signature</span>
              <CopyButton text={signature} label="Copy" />
            </div>
            <div className="font-mono text-xs break-all">{signature}</div>
          </div>
        )}
      </div>
      <PassphraseModal
        isOpen={asking}
        title="Sign message"
        description="Only the account that holds this address is unlocked, and only for signing."
        submitLabel="Sign"
        busyLabel="Signing..."
        onSubmit={sign}
        onClose={() => setAsking(false)}
      />
    </div>
  );
};

// SignWithDevice asks an air-gapped hardware wallet to sign a message: a
// watch-only wallet holds no key, so the request goes to the device as a file
// or QR code and the signature comes back the same way.
const SignWithDevice = () => {
  const device = signingDeviceInfo(useWalletReady().signingDevice);
  const [address, setAddress] = useState('');
  const [message, setMessage] = useState('');
  const [request, setRequest] = useState<AirgapMessageRequest | null>(null);
  const [code, setCode] = useState('');
  const [pasting, setPasting] = useState(false);
  const [signature, setSignature] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState<'build' | 'read' | null>(null);
  const fileRef = useRef<HTMLInputElement>(null);

  // A request and a signature belong to one address and one exact message.
  useEffect(() => {
    setRequest(null);
    setSignature('');
    setCode('');
    setError(null);
  }, [address, message]);

  const run = async (action: 'build' | 'read', work: () => Promise<void>, fallback: string) => {
    setBusy(action);
    setError(null);
    try {
      await work();
    } catch (err) {
      setError(apiError(err, fallback));
    } finally {
      setBusy(null);
    }
  };

  const build = () =>
    run(
      'build',
      async () => setRequest(await buildAirgapMessageRequest(address.trim(), message)),
      'Could not build the request',
    );

  // An earlier signature goes first, so a failed read leaves none under the error.
  const read = (input: () => Promise<AirgapSignatureInput>) => {
    setSignature('');
    return run(
      'read',
      async () => {
        setSignature(await readAirgapMessageSignature(await input(), address.trim(), message));
        setCode('');
      },
      'Could not read the signature',
    );
  };

  const filled = !!address.trim() && !!message;

  return (
    <div className={CARD}>
      <CardHeader
        icon={PenLine}
        variant="section"
        title="Sign a message with the hardware wallet"
        subtitle={
          device.id === 'passport'
            ? 'Prove you hold an address. The Decred app of a Passport Prime signs the message with the key of that address.'
            : `Prove you hold an address. The ${device.name} signs the message with the key of that address.`
        }
        className="mb-4"
      />
      <div className="space-y-4">
        <div>
          <label className={LABEL} htmlFor="device-sign-address">Address</label>
          <input
            id="device-sign-address"
            value={address}
            onChange={(e) => setAddress(e.target.value)}
            placeholder="One of this wallet's addresses"
            spellCheck={false}
            className={`${FIELD} font-mono text-sm`}
          />
        </div>
        <div>
          <label className={LABEL} htmlFor="device-sign-message">Message</label>
          <textarea
            id="device-sign-message"
            value={message}
            onChange={(e) => setMessage(e.target.value)}
            rows={4}
            placeholder="The message to sign, exactly as the other side will check it"
            className={`${FIELD} text-sm`}
          />
        </div>
        <section className="space-y-3 pt-4 border-t border-border/50">
          <h3 className="text-sm font-semibold">1. Take the request to the device</h3>
          <button
            type="button"
            onClick={() => void build()}
            disabled={busy !== null || !filled}
            aria-busy={busy === 'build'}
            className={BUTTON}
          >
            {busy === 'build' ? 'Building...' : 'Build request'}
          </button>
          {request && (
            <>
              <div className={request.fileName ? 'grid gap-4 sm:grid-cols-2' : 'grid gap-4'}>
                {request.fileName && (
                  <div className="p-4 rounded-lg bg-background border border-border space-y-3">
                    <h4 className="text-sm font-semibold">By file</h4>
                    <button
                      type="button"
                      onClick={() => downloadBlob(b64ToBytes(request.requestB64), request.fileName)}
                      className={OUTLINE}
                    >
                      Download {request.fileName}
                    </button>
                    <p className="text-xs text-muted-foreground">
                      Copy it to the Airlock folder of the Decred app. On the device, choose "Airlock Files" and open it.
                    </p>
                  </div>
                )}
                <div className="p-4 rounded-lg bg-background border border-border space-y-3">
                  <h4 className="text-sm font-semibold">By QR code</h4>
                  <AnimatedQr
                    parts={request.requestParts}
                    caption={request.fileName ? 'On the device, choose "Scan QR".' : 'On the device, tap the scan button.'}
                  />
                  {!request.fileName && (
                    <button
                      type="button"
                      onClick={() => downloadBlob(urLinesFile(request.requestParts), 'message.ur', 'text/plain')}
                      className={OUTLINE}
                    >
                      Download code (.ur)
                    </button>
                  )}
                </div>
              </div>
              <Alert tone="info" title="Check on the device before you sign">
                Compare the address and the message on the device with what you entered here.
              </Alert>
            </>
          )}
        </section>
        {filled && (
          <section className="space-y-3 pt-4 border-t border-border/50">
            <h3 className="text-sm font-semibold">2. Bring the signature back</h3>
            <p className="text-sm text-muted-foreground">
              {device.hasFiles
                ? 'The device saves message-signed.dcrmsg to the Airlock folder, or shows the signature as a QR code.'
                : 'The device shows the signature as a QR code.'}
            </p>
            <input
              ref={fileRef}
              type="file"
              accept=".dcrmsg,application/octet-stream"
              className="hidden"
              onChange={(e) => {
                const f = e.target.files?.[0];
                e.target.value = '';
                if (f) void read(async () => ({ signatureB64: await blobToB64(f) }));
              }}
            />
            <div className="flex flex-wrap items-start gap-2">
              {device.hasFiles && (
                <button
                  type="button"
                  disabled={busy !== null}
                  onClick={() => fileRef.current?.click()}
                  className={OUTLINE}
                >
                  Load signature file (.dcrmsg)
                </button>
              )}
              <QrScanner
                label="Scan the signature with the camera"
                disabled={busy !== null}
                onResult={(text) => void read(async () => ({ signatureText: text }))}
              />
            </div>
            <button
              type="button"
              onClick={() => setPasting((p) => !p)}
              aria-expanded={pasting}
              className="text-sm text-primary hover:underline"
            >
              Paste a code instead
            </button>
            {pasting && (
              <div className="space-y-1">
                <div className="flex items-start gap-2">
                  <input
                    value={code}
                    onChange={(e) => setCode(e.target.value)}
                    placeholder="UR:DCR-SIGNATURE/…"
                    aria-label="Signature code"
                    spellCheck={false}
                    className={`${FIELD} font-mono text-sm`}
                  />
                  <button
                    type="button"
                    disabled={busy !== null || !code.trim()}
                    onClick={() => void read(async () => ({ signatureText: code.trim() }))}
                    className={`${OUTLINE} shrink-0`}
                  >
                    {busy === 'read' ? 'Reading...' : 'Read code'}
                  </button>
                </div>
                <p className="text-xs text-muted-foreground">
                  Text of the signature QR code. It starts with UR:DCR-SIGNATURE.
                </p>
              </div>
            )}
            {busy === 'read' && (
              <p role="status" className="flex items-center gap-2 text-sm text-muted-foreground">
                <Spinner className="h-4 w-4" />
                Reading the signature...
              </p>
            )}
          </section>
        )}
        {error && <Alert tone="error">{error}</Alert>}
        {signature && (
          <Alert
            tone="success"
            role="status"
            title="Signature verified for this address and message"
            action={<CopyButton text={signature} label="Copy" />}
          >
            <div className="font-mono text-xs break-all">{signature}</div>
          </Alert>
        )}
      </div>
    </div>
  );
};

const VerifyMessage = () => {
  const [address, setAddress] = useState('');
  const [message, setMessage] = useState('');
  const [signature, setSignature] = useState('');
  const [valid, setValid] = useState<boolean | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    setValid(null);
    setError(null);
  }, [address, message, signature]);

  const verify = async () => {
    setBusy(true);
    setError(null);
    try {
      setValid(await verifyMessage(address.trim(), message, signature.trim()));
    } catch (err) {
      setError(apiError(err, 'Could not verify the signature'));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className={CARD}>
      <CardHeader
        icon={BadgeCheck}
        variant="section"
        title="Verify a signature"
        subtitle="Check that a message was signed by the key behind an address."
        className="mb-4"
      />
      <div className="space-y-4">
        <div>
          <label className={LABEL} htmlFor="verify-address">Address</label>
          <input
            id="verify-address"
            value={address}
            onChange={(e) => setAddress(e.target.value)}
            placeholder="The address that signed"
            spellCheck={false}
            className={`${FIELD} font-mono text-sm`}
          />
        </div>
        <div>
          <label className={LABEL} htmlFor="verify-message">Message</label>
          <textarea
            id="verify-message"
            value={message}
            onChange={(e) => setMessage(e.target.value)}
            rows={4}
            placeholder="The signed message, exactly as signed"
            className={`${FIELD} text-sm`}
          />
        </div>
        <div>
          <label className={LABEL} htmlFor="verify-signature">Signature</label>
          <input
            id="verify-signature"
            value={signature}
            onChange={(e) => setSignature(e.target.value)}
            placeholder="Base64 signature"
            spellCheck={false}
            className={`${FIELD} font-mono text-sm`}
          />
        </div>
        <button
          type="button"
          onClick={() => void verify()}
          disabled={busy || !address.trim() || !signature.trim()}
          className={BUTTON}
        >
          {busy ? 'Verifying...' : 'Verify'}
        </button>
        {error && <Alert tone="error">{error}</Alert>}
        {valid === true && <Alert tone="success">Valid signature</Alert>}
        {valid === false && <Alert tone="error">Invalid signature</Alert>}
      </div>
    </div>
  );
};

// SignVerifyTab checks addresses, signs messages and verifies signatures, as
// Decrediton's Security tab does. Signing needs keys, so a watch-only wallet
// asks its hardware wallet to sign instead.
export const SignVerifyTab = () => {
  const { isWatchOnly } = useWalletReady();
  const [names, setNames] = useState<AccountNames>({});

  useEffect(() => {
    let alive = true;
    getAccounts()
      .then((accounts) => {
        if (!alive) return;
        setNames(Object.fromEntries(accounts.map((a) => [a.accountNumber, a.accountName])));
      })
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, []);

  return (
    <div className="space-y-6">
      <CheckAddress names={names} />
      {isWatchOnly ? <SignWithDevice /> : <SignMessage />}
      <VerifyMessage />
    </div>
  );
};
