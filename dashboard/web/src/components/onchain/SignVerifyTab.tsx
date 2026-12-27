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
import { apiError } from '../../utils/apiError';
import { b64ToBytes, blobToB64 } from '../../utils/base64';
import { downloadBlob } from '../../utils/files';
import { AnimatedQr } from '../airgap/AnimatedQr';
import { QrScanner } from '../airgap/QrScanner';
import { Alert } from '../common/Alert';
import { CardHeader } from '../common/CardHeader';
import { CopyButton } from '../common/CopyButton';
import { PassphraseModal } from '../wallet/PassphraseModal';

const CARD = 'p-6 rounded-xl bg-gradient-card border border-border/50';
const LABEL = 'block text-sm text-muted-foreground mb-1';
const FIELD =
  'w-full px-3 py-2 rounded-lg bg-background border border-border text-foreground focus:outline-none focus:border-primary';
const BUTTON =
  'px-4 py-2 rounded-lg bg-gradient-primary text-white font-semibold text-sm transition hover:opacity-90 disabled:opacity-50 disabled:cursor-not-allowed';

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
  const [address, setAddress] = useState('');
  const [message, setMessage] = useState('');
  const [request, setRequest] = useState<AirgapMessageRequest | null>(null);
  const [code, setCode] = useState('');
  const [signature, setSignature] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const fileRef = useRef<HTMLInputElement>(null);

  // A request and a signature belong to one address and one exact message.
  useEffect(() => {
    setRequest(null);
    setSignature('');
    setCode('');
    setError(null);
  }, [address, message]);

  const run = async (work: () => Promise<void>, fallback: string) => {
    setBusy(true);
    setError(null);
    try {
      await work();
    } catch (err) {
      setError(apiError(err, fallback));
    } finally {
      setBusy(false);
    }
  };

  const build = () =>
    run(async () => setRequest(await buildAirgapMessageRequest(address.trim(), message)), 'Could not build the request');

  const read = (input: () => Promise<AirgapSignatureInput>) =>
    run(
      async () => setSignature(await readAirgapMessageSignature(await input(), address.trim(), message)),
      'Could not read the signature',
    );

  return (
    <div className={CARD}>
      <CardHeader
        icon={PenLine}
        variant="section"
        title="Sign a message with the hardware wallet"
        subtitle="Prove you hold an address: the device signs the message with its key."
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
        <button type="button" onClick={() => void build()} disabled={busy || !address.trim() || !message} className={BUTTON}>
          Build request
        </button>
        {request && (
          <div className="space-y-3 pt-2 border-t border-border/50">
            <button
              type="button"
              onClick={() => downloadBlob(b64ToBytes(request.requestB64), request.fileName)}
              className={BUTTON}
            >
              Download {request.fileName}
            </button>
            <AnimatedQr parts={request.requestParts} caption="…or scan this with your Passport" />
            <p className="text-xs text-muted-foreground">
              Compare address and message on the device before signing, then bring back the signed
              file, or scan or enter the code it shows.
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
            <button
              type="button"
              disabled={busy}
              onClick={() => fileRef.current?.click()}
              className="px-4 py-2 rounded-lg border border-border text-sm transition hover:bg-muted/20 disabled:opacity-50"
            >
              Load the signed file
            </button>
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
                disabled={busy || !code.trim()}
                onClick={() => void read(async () => ({ signatureText: code.trim() }))}
                className="px-4 py-2 rounded-lg border border-border text-sm transition hover:bg-muted/20 disabled:opacity-50 shrink-0"
              >
                Read code
              </button>
            </div>
            <QrScanner
              label="Scan the signature with the camera"
              disabled={busy}
              onResult={(text) => void read(async () => ({ signatureText: text }))}
            />
          </div>
        )}
        {error && <Alert tone="error">{error}</Alert>}
        {signature && (
          <div className="p-3 rounded-lg bg-background/50 border border-border/50">
            <div className="flex items-center justify-between gap-2 mb-1">
              <span className="text-xs text-muted-foreground">Signature, verified for this address and message</span>
              <CopyButton text={signature} label="Copy" />
            </div>
            <div className="font-mono text-xs break-all">{signature}</div>
          </div>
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
