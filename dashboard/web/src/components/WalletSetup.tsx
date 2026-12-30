// Copyright (c) 2015-2025 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useEffect, useState } from 'react';
import { Copy, Check, AlertCircle, Lock, Key, Shield, CheckCircle, Eye, EyeOff, Sprout, RotateCcw } from 'lucide-react';
import { generateSeed, createNamedWallet, importAccounts, listWallets, type AccountImportResult } from '../services/api';
import { KeyEnds } from './AddressGroups';
import { AccountExportPicker, SelectedAccountEntry } from './AccountExportPicker';
import { SigningDeviceChoice, SigningDeviceDialog } from './airgap/SigningDeviceChoice';
import { SIGNING_DEVICES, type SigningDevice } from '../utils/signingDevice';
import { SeedEntry } from './wallet/SeedEntry';
import { apiError } from '../utils/apiError';
import { useClipboard } from '../hooks/useClipboard';
import { Alert } from './common/Alert';
import { SecretInput } from './common/SecretInput';
import { Spinner } from './common/Spinner';
import { CardHeader } from './common/CardHeader';

interface WalletSetupProps {
  // onComplete replaces the default redirect to /wallet (used when embedded in
  // the wallet-list flow). onCancel, when present, shows a way back to the list.
  onComplete?: () => void;
  onCancel?: () => void;
}

const DEFAULT_WALLET_NAME = 'default-wallet';
const walletNamePattern = /^[A-Za-z0-9_-]{1,64}$/;

// Hardware wallets a watch-only wallet can spend through (via offline signing).
const HARDWARE_WALLETS = SIGNING_DEVICES.map((d) => ({ name: d.maker, logo: d.logo }));

type WizardMode = 'create' | 'restore' | 'watchonly';
type WizardStep =
  | 'choose'
  | 'welcome'
  | 'generate'
  | 'restore-welcome'
  | 'restore-seed'
  | 'watchonly'
  | 'passphrases'
  | 'confirm'
  | 'creating'
  | 'success';

export const WalletSetup = ({ onComplete, onCancel }: WalletSetupProps = {}) => {
  const [step, setStep] = useState<WizardStep>('choose');
  const [mode, setMode] = useState<WizardMode>('create');
  // Wallet naming. The first wallet (no default-wallet yet) is always created as
  // the default wallet at the legacy appdata path, so no name is requested.
  // Once a default wallet exists, additional wallets must be given a unique name.
  const [walletsLoaded, setWalletsLoaded] = useState(false);
  const [defaultExists, setDefaultExists] = useState(false);
  const [existingNames, setExistingNames] = useState<string[]>([]);
  const [name, setName] = useState('');
  const [nameError, setNameError] = useState<string | null>(null);
  const [seedMnemonic, setSeedMnemonic] = useState('');
  const [seedHex, setSeedHex] = useState('');
  const [seedHexValid, setSeedHexValid] = useState(false);
  const [publicPassphrase, setPublicPassphrase] = useState('');
  const [privatePassphrase, setPrivatePassphrase] = useState('');
  const [confirmPublicPass, setConfirmPublicPass] = useState('');
  const [confirmPrivatePass, setConfirmPrivatePass] = useState('');
  const [xpub, setXpub] = useState('');
  // Selection from a device account-export file: the first entry creates the
  // wallet (with its true BIP44 index), the rest import after creation.
  const [fileAccounts, setFileAccounts] = useState<SelectedAccountEntry[]>([]);
  // The device the wallet signs with: detected from the pairing export and
  // confirmed by the user, or chosen for a typed key.
  const [signingDevice, setSigningDevice] = useState<SigningDevice | null>(null);
  const [detectedDevice, setDetectedDevice] = useState<SigningDevice | null>(null);
  const [deviceDialogOpen, setDeviceDialogOpen] = useState(false);
  // The import of the further device accounts after the wallet was created:
  // results is null while it runs.
  const [accountImport, setAccountImport] = useState<{
    total: number;
    results: AccountImportResult[] | null;
    failure: string | null;
  } | null>(null);
  const [seedBackupConfirmed, setSeedBackupConfirmed] = useState(false);
  const [confirmWords, setConfirmWords] = useState<Record<number, string>>({});
  const [randomWordIndices, setRandomWordIndices] = useState<number[]>([]);
  const { copy, isCopied } = useClipboard();
  const [showPublicPass, setShowPublicPass] = useState(false);
  const [showPrivatePass, setShowPrivatePass] = useState(false);
  const [error, setError] = useState<string | null>(null);

  // Determine whether this is the first wallet (forced default) or an additional
  // named wallet, and collect existing names for uniqueness validation.
  useEffect(() => {
    let cancelled = false;
    listWallets()
      .then((res) => {
        if (cancelled) return;
        setExistingNames(res.wallets.map((w) => w.name));
        setDefaultExists(res.wallets.some((w) => w.name === DEFAULT_WALLET_NAME));
        setWalletsLoaded(true);
      })
      .catch((err) => {
        console.debug('listWallets failed in WalletSetup:', err);
        if (!cancelled) setWalletsLoaded(true);
      });
    return () => {
      cancelled = true;
    };
  }, []);

  // validateName mirrors the backend ValidateWalletName rules plus a uniqueness
  // check. Returns an error message, or null when valid. Only meaningful when a
  // default wallet already exists (otherwise the name is forced).
  const validateName = (): string | null => {
    const trimmed = name.trim();
    if (!walletNamePattern.test(trimmed)) {
      return 'Use 1-64 letters, numbers, dash or underscore.';
    }
    if (trimmed === 'imported') {
      return '"imported" is a reserved name.';
    }
    if (existingNames.includes(trimmed)) {
      return `A wallet named "${trimmed}" already exists.`;
    }
    return null;
  };

  // proceedFromChoose validates the name (when required) before leaving the
  // chooser, so duplicate/invalid names fail up front rather than after the
  // passphrase step.
  const proceedFromChoose = (next: WizardStep, chosen: WizardMode): boolean => {
    if (defaultExists) {
      const err = validateName();
      if (err) {
        setNameError(err);
        return false;
      }
    }
    setNameError(null);
    setError(null);
    setMode(chosen);
    setStep(next);
    return true;
  };

  // Generate seed when entering generate step
  const handleGenerateSeed = async () => {
    try {
      setError(null);
      const response = await generateSeed(0);
      setSeedMnemonic(response.seedMnemonic);
      setSeedHex(response.seedHex);
      setStep('generate');
      
      // Select 3 random words to verify later
      const words = response.seedMnemonic.split(' ');
      const indices: number[] = [];
      while (indices.length < 3) {
        const idx = Math.floor(Math.random() * words.length);
        if (!indices.includes(idx)) {
          indices.push(idx);
        }
      }
      setRandomWordIndices(indices.sort((a, b) => a - b));
    } catch {
      setError('Failed to generate seed. Please try again.');
    }
  };

  // useClipboard flags success only once the write happened, so a seed is never
  // shown as copied over a non-secure context where the clipboard is missing.
  const copySeedToClipboard = () => void copy(seedMnemonic);

  const getPassphraseStrength = (pass: string): { strength: string; color: string; width: string } => {
    if (pass.length === 0) return { strength: '', color: 'bg-muted', width: 'w-0' };
    if (pass.length < 8) return { strength: 'Weak', color: 'bg-red-500', width: 'w-1/4' };
    if (pass.length < 12) return { strength: 'Fair', color: 'bg-orange-500', width: 'w-2/4' };
    if (pass.length < 16) return { strength: 'Good', color: 'bg-yellow-500', width: 'w-3/4' };
    return { strength: 'Strong', color: 'bg-green-500', width: 'w-full' };
  };

  const validatePassphrases = (): boolean => {
    if (publicPassphrase) {
      if (publicPassphrase.length < 8) {
        setError('Public passphrase must be at least 8 characters');
        return false;
      }
      if (publicPassphrase !== confirmPublicPass) {
        setError('Public passphrases do not match');
        return false;
      }
    }
    if (!privatePassphrase) {
      setError('Private passphrase is required');
      return false;
    }
    if (privatePassphrase.length < 8) {
      setError('Private passphrase must be at least 8 characters');
      return false;
    }
    if (privatePassphrase !== confirmPrivatePass) {
      setError('Private passphrases do not match');
      return false;
    }
    return true;
  };

  const validateSeedConfirmation = (): boolean => {
    const words = seedMnemonic.split(' ');
    for (const idx of randomWordIndices) {
      if (confirmWords[idx]?.toLowerCase().trim() !== words[idx].toLowerCase()) {
        setError(`Word #${idx + 1} does not match. Please check your backup.`);
        return false;
      }
    }
    return true;
  };

  const clearPassphrases = () => {
    setPublicPassphrase('');
    setPrivatePassphrase('');
    setConfirmPublicPass('');
    setConfirmPrivatePass('');
  };

  // leaveSetup hands over to the wallet overview.
  const leaveSetup = () => {
    if (onComplete) {
      onComplete();
    } else {
      window.location.assign('/wallet');
    }
  };

  const handleCreateWallet = async () => {
    const isWatchOnly = mode === 'watchonly';
    const failureStep: WizardStep = isWatchOnly ? 'watchonly' : mode === 'restore' ? 'passphrases' : 'confirm';
    // A failure clears the private passphrase, which a retry must enter again.
    // The optional public one stays, so a retry cannot silently drop it, and
    // create mode retries from the seed check, which re-sends both.
    const failed = () => {
      if (failureStep !== 'confirm') {
        setPrivatePassphrase('');
        setConfirmPrivatePass('');
      }
      setStep(failureStep);
    };
    try {
      setError(null);

      const targetName = defaultExists ? name.trim() : DEFAULT_WALLET_NAME;
      const response = await createNamedWallet({
        name: targetName,
        publicPassphrase,
        confirmPublicPassphrase: confirmPublicPass,
        privatePassphrase: isWatchOnly ? '' : privatePassphrase,
        confirmPrivatePassphrase: isWatchOnly ? '' : confirmPrivatePass,
        seedHex: isWatchOnly ? '' : seedHex,
        discoverAccounts: mode === 'restore',
        watchOnly: isWatchOnly,
        extendedPubKey: isWatchOnly ? xpub.trim() : '',
        accountIndex: isWatchOnly && fileAccounts.length > 0 ? fileAccounts[0].account : undefined,
        signingDevice: isWatchOnly && signingDevice ? signingDevice : undefined,
      });

      if (response.success) {
        setStep('success');
        setSeedMnemonic('');
        setSeedHex('');
        clearPassphrases();
        setConfirmWords({});
        // Any further accounts selected from the device export are added in
        // one request; the wallet's first sync finds their history.
        const remaining = isWatchOnly ? fileAccounts.slice(1) : [];
        let allAdded = true;
        if (remaining.length > 0) {
          setAccountImport({ total: remaining.length, results: null, failure: null });
          try {
            const results = await importAccounts(
              remaining.map((en) => ({
                xpub: en.dpub,
                accountName: en.editedName || `account-${en.account}`,
                accountIndex: en.account,
              })),
            );
            allAdded = results.length === remaining.length && results.every((r) => r.imported && !r.error);
            setAccountImport({ total: remaining.length, results, failure: null });
          } catch (impErr: any) {
            console.error('post-create account import failed:', impErr);
            allAdded = false;
            setAccountImport({
              total: remaining.length,
              results: [],
              failure: apiError(impErr, 'The accounts could not be added'),
            });
          }
        }
        // Send the user to the Overview after a brief success screen so
        // they land on the sync-progress card even if they navigated
        // away from /wallet before triggering creation. A failed account
        // waits for a click instead, so its reason can be read.
        if (allAdded) setTimeout(leaveSetup, 2000);
      } else {
        setError(response.message || 'Failed to create wallet');
        failed();
      }
    } catch (err: any) {
      setError(apiError(err, 'Failed to create wallet. Please try again.'));
      failed();
    }
  };

  const words = seedMnemonic ? seedMnemonic.split(' ') : [];
  const publicStrength = getPassphraseStrength(publicPassphrase);
  const privateStrength = getPassphraseStrength(privatePassphrase);

  // Live passphrase-match indicators. Empty confirm field = no indicator.
  const publicMatch = publicPassphrase.length > 0 && confirmPublicPass.length > 0
    ? publicPassphrase === confirmPublicPass
    : null;
  const privateMatch = privatePassphrase.length > 0 && confirmPrivatePass.length > 0
    ? privatePassphrase === confirmPrivatePass
    : null;
  const publicTooShort = publicPassphrase !== '' && publicPassphrase.length < 8;
  const privateTooShort = privatePassphrase !== '' && privatePassphrase.length < 8;
  const importFailed =
    !!accountImport &&
    accountImport.results !== null &&
    (accountImport.failure !== null ||
      accountImport.results.length !== accountImport.total ||
      accountImport.results.some((r) => !r.imported || !!r.error));

  const canSubmitPassphrases =
    privatePassphrase !== '' &&
    confirmPrivatePass !== '' &&
    !privateTooShort &&
    privatePassphrase === confirmPrivatePass &&
    !publicTooShort &&
    (publicPassphrase === '' || (confirmPublicPass !== '' && publicPassphrase === confirmPublicPass));
  const xpubTrimmed = xpub.trim();
  const xpubValid = xpubTrimmed.startsWith('dpub') || xpubTrimmed.startsWith('tpub');
  // HARD RULE: creating from a device file requires the device's account 0 as
  // the wallet creator (fileAccounts is sorted by index, so [0] is the lowest).
  const fileZeroOk = fileAccounts.length === 0 || fileAccounts[0].account === 0;
  const canSubmitWatchOnly =
    xpubValid &&
    fileZeroOk &&
    signingDevice !== null &&
    !publicTooShort &&
    (publicPassphrase === '' || (confirmPublicPass !== '' && publicPassphrase === confirmPublicPass));

  if (!walletsLoaded) {
    return (
      <div className="flex items-center justify-center min-h-[60vh]">
        <Spinner className="inline-block h-12 w-12" />
      </div>
    );
  }

  return (
    <div className="min-h-screen flex items-center justify-center p-4 bg-gradient-to-br from-background via-background to-muted/20">
      <div className="w-full max-w-3xl">
        <div className="bg-gradient-card border border-border/50 rounded-xl shadow-xl p-8">
          {/* Chooser Step */}
          {step === 'choose' && (
            <div className="text-center space-y-6">
              <div className="flex justify-center">
                <div className="p-4 rounded-full bg-primary/10 border border-primary/20">
                  <Shield className="h-12 w-12 text-primary" />
                </div>
              </div>
              <h1 className="text-3xl font-bold">Welcome to DCRPulse</h1>
              <p className="text-lg text-muted-foreground max-w-xl mx-auto">
                Get started by creating a new Decred wallet, or restore an existing one from its seed phrase.
              </p>

              {defaultExists ? (
                <div className="max-w-md mx-auto text-left space-y-1">
                  <label className="text-sm font-medium">Wallet name</label>
                  <input
                    type="text"
                    value={name}
                    onChange={(e) => {
                      setName(e.target.value);
                      if (nameError) setNameError(null);
                    }}
                    className={`w-full px-4 py-2 bg-background border rounded-lg focus:outline-none focus:ring-2 focus:ring-primary ${
                      nameError ? 'border-red-500/50' : 'border-border'
                    }`}
                    placeholder="e.g. savings"
                    autoComplete="off"
                  />
                  {nameError ? (
                    <p className="text-xs text-red-500 flex items-center gap-1">
                      <AlertCircle className="h-3 w-3" /> {nameError}
                    </p>
                  ) : (
                    <p className="text-xs text-muted-foreground">
                      Letters, numbers, dash or underscore. Must be unique.
                    </p>
                  )}
                </div>
              ) : (
                <p className="text-sm text-muted-foreground max-w-md mx-auto">
                  This will be set up as your default wallet.
                </p>
              )}

              <div className="grid grid-cols-1 md:grid-cols-3 gap-4 pt-2">
                <button
                  onClick={() => proceedFromChoose('welcome', 'create')}
                  className="p-6 rounded-xl border border-border bg-background/50 hover:border-primary/50 hover:bg-background transition-colors text-left space-y-2"
                >
                  <div className="flex items-center gap-3">
                    <Sprout className="h-6 w-6 text-primary" />
                    <h3 className="text-lg font-semibold">Create new wallet</h3>
                  </div>
                  <p className="text-sm text-muted-foreground">
                    Generate a fresh seed phrase, set passphrases, and start with an empty wallet.
                  </p>
                </button>
                <button
                  onClick={() => proceedFromChoose('restore-welcome', 'restore')}
                  className="p-6 rounded-xl border border-border bg-background/50 hover:border-primary/50 hover:bg-background transition-colors text-left space-y-2"
                >
                  <div className="flex items-center gap-3">
                    <RotateCcw className="h-6 w-6 text-primary" />
                    <h3 className="text-lg font-semibold">Restore from seed</h3>
                  </div>
                  <p className="text-sm text-muted-foreground">
                    Recover an existing wallet by entering its 33-word seed phrase or raw hex.
                  </p>
                </button>
                <button
                  onClick={() => proceedFromChoose('watchonly', 'watchonly')}
                  className="p-6 rounded-xl border border-border bg-background/50 hover:border-primary/50 hover:bg-background transition-colors text-left space-y-2"
                >
                  <div className="flex items-center gap-3">
                    <Eye className="h-6 w-6 text-primary" />
                    <h3 className="text-lg font-semibold">Watch-only wallet</h3>
                  </div>
                  <p className="text-sm text-muted-foreground">
                    Tracks the balances of an extended public key (xpub). Spends only through a paired hardware wallet.
                  </p>
                  <div className="pt-2 border-t border-border/50 space-y-1.5">
                    <p className="text-xs text-muted-foreground">Hardware wallets:</p>
                    <div className="flex flex-wrap items-center gap-3">
                      {HARDWARE_WALLETS.map((hw) => (
                        <img key={hw.name} src={hw.logo} alt={hw.name} title={hw.name} className="h-4 w-auto" />
                      ))}
                    </div>
                  </div>
                </button>
              </div>
              {onCancel && (
                <button
                  onClick={onCancel}
                  className="text-sm text-muted-foreground hover:text-foreground transition-colors"
                >
                  Back to wallet list
                </button>
              )}
            </div>
          )}

          {/* Restore Welcome Step */}
          {step === 'restore-welcome' && (
            <div className="text-center space-y-6">
              <div className="flex justify-center">
                <div className="p-4 rounded-full bg-primary/10 border border-primary/20">
                  <RotateCcw className="h-12 w-12 text-primary" />
                </div>
              </div>
              <h1 className="text-3xl font-bold">Restore your wallet</h1>
              <p className="text-lg text-muted-foreground max-w-xl mx-auto">
                Enter the seed phrase from your existing Decred wallet. The dashboard will rescan the blockchain to rebuild your address history.
              </p>

              <Alert tone="warning" size="lg" icon={AlertCircle} title="What to expect" className="text-left">
                <ul className="mt-2 space-y-1">
                  <li>• Decred seeds are 33 words. Or paste the raw hex (32 bytes) if you have that instead.</li>
                  <li>• After restore, dcrwallet rescans the chain from genesis - this can take a while.</li>
                  <li>• Keep the dashboard running during the rescan.</li>
                </ul>
              </Alert>

              <div className="flex gap-4">
                <button
                  onClick={() => {
                    setError(null);
                    setStep('choose');
                  }}
                  className="flex-1 py-3 border border-border rounded-lg hover:bg-background/50 transition-colors"
                >
                  Back
                </button>
                <button
                  onClick={() => {
                    setError(null);
                    setStep('restore-seed');
                  }}
                  className="flex-1 py-3 bg-primary text-white rounded-lg hover:bg-primary/90 transition-colors font-semibold"
                >
                  Continue
                </button>
              </div>
            </div>
          )}

          {/* Restore Seed Entry Step */}
          {step === 'restore-seed' && (
            <div className="space-y-6">
              <CardHeader
                icon={Key}
                variant="section"
                title="Enter your seed"
                subtitle="Words or hex - paste supported."
              />

              <SeedEntry
                onValidSeedHex={(hex) => {
                  setSeedHex(hex);
                  setSeedHexValid(true);
                }}
                onInvalid={() => setSeedHexValid(false)}
              />

              <div className="flex gap-4">
                <button
                  onClick={() => {
                    setError(null);
                    setSeedHexValid(false);
                    setStep('restore-welcome');
                  }}
                  className="flex-1 py-3 border border-border rounded-lg hover:bg-background/50 transition-colors"
                >
                  Back
                </button>
                <button
                  onClick={() => {
                    setError(null);
                    setStep('passphrases');
                  }}
                  disabled={!seedHexValid}
                  className="flex-1 py-3 bg-primary text-white rounded-lg hover:bg-primary/90 transition-colors disabled:opacity-50 disabled:cursor-not-allowed font-semibold"
                >
                  Continue
                </button>
              </div>
            </div>
          )}

          {/* Welcome Step */}
          {step === 'welcome' && (
            <div className="text-center space-y-6">
              <div className="flex justify-center">
                <div className="p-4 rounded-full bg-primary/10 border border-primary/20">
                  <Shield className="h-12 w-12 text-primary" />
                </div>
              </div>
              
              <h1 className="text-3xl font-bold">Welcome to DCRPulse</h1>
              <p className="text-lg text-muted-foreground max-w-xl mx-auto">
                Let's create your Decred wallet. You'll receive a 33-word seed phrase that can recover your wallet.
              </p>

              <Alert tone="warning" size="lg" icon={AlertCircle} title="Important Security Information" className="text-left">
                <ul className="mt-2 space-y-1">
                  <li>• Your seed phrase is the ONLY way to recover your wallet</li>
                  <li>• Write it down on paper and store it securely offline</li>
                  <li>• Never share your seed phrase with anyone</li>
                  <li>• You'll need to confirm your backup before proceeding</li>
                </ul>
              </Alert>

              <div className="flex flex-col sm:flex-row gap-3 justify-center">
                <button
                  onClick={() => {
                    setError(null);
                    setStep('choose');
                  }}
                  className="px-6 py-3 border border-border rounded-lg hover:bg-background/50 transition-colors"
                >
                  Back
                </button>
                <button
                  onClick={handleGenerateSeed}
                  className="px-8 py-3 bg-primary text-white rounded-lg hover:bg-primary/90 transition-colors font-semibold text-lg"
                >
                  Create New Wallet
                </button>
              </div>
            </div>
          )}

          {/* Generate Seed Step */}
          {step === 'generate' && (
            <div className="space-y-6">
              <CardHeader
                icon={Key}
                variant="section"
                title="Your Seed Phrase"
                subtitle="33-word recovery phrase"
              />

              <div className="bg-muted/20 border border-border rounded-lg p-6">
                <div className="grid grid-cols-3 gap-3">
                  {words.map((word, idx) => (
                    <div key={idx} className="flex items-center gap-2 bg-background/50 rounded p-2">
                      <span className="text-xs text-muted-foreground w-6">{idx + 1}.</span>
                      <span className="font-mono font-semibold">{word}</span>
                    </div>
                  ))}
                </div>
              </div>

              <button
                onClick={copySeedToClipboard}
                className="w-full flex items-center justify-center gap-2 py-2 px-4 border border-border rounded-lg hover:bg-background/50 transition-colors"
              >
                {isCopied() ? (
                  <>
                    <Check className="h-4 w-4 text-green-500" />
                    <span>Copied!</span>
                  </>
                ) : (
                  <>
                    <Copy className="h-4 w-4" />
                    <span>Copy to Clipboard</span>
                  </>
                )}
              </button>

              <div className="flex items-start gap-3 p-4 bg-warning/10 border border-warning/20 rounded-lg">
                <input
                  type="checkbox"
                  checked={seedBackupConfirmed}
                  onChange={(e) => setSeedBackupConfirmed(e.target.checked)}
                  className="mt-1"
                />
                <label className="text-sm text-muted-foreground cursor-pointer" onClick={() => setSeedBackupConfirmed(!seedBackupConfirmed)}>
                  I have written down all 33 words of my seed phrase and stored them in a secure location. I understand that without this seed phrase, I cannot recover my wallet.
                </label>
              </div>

              <div className="flex gap-4">
                <button
                  onClick={() => setStep('welcome')}
                  className="flex-1 py-3 border border-border rounded-lg hover:bg-background/50 transition-colors"
                >
                  Back
                </button>
                <button
                  onClick={() => {
                    if (seedBackupConfirmed) {
                      setError(null);
                      setStep('passphrases');
                    } else {
                      setError('Please confirm you have backed up your seed phrase');
                    }
                  }}
                  disabled={!seedBackupConfirmed}
                  className="flex-1 py-3 bg-primary text-white rounded-lg hover:bg-primary/90 transition-colors disabled:opacity-50 disabled:cursor-not-allowed font-semibold"
                >
                  Continue
                </button>
              </div>
            </div>
          )}

          {/* Set Passphrases Step */}
          {step === 'passphrases' && (
            <div className="space-y-6">
              <CardHeader
                icon={Lock}
                variant="section"
                title="Set Passphrases"
                subtitle="Encrypt your wallet with strong passphrases"
              />

              <div className="bg-muted/20 border border-border/30 rounded-lg p-4 mb-4">
                <div className="flex items-start gap-2">
                  <AlertCircle className="h-5 w-5 text-primary flex-shrink-0 mt-0.5" />
                  <div className="space-y-1 text-sm">
                    <p className="font-semibold">Two Types of Passphrases</p>
                    <p className="text-muted-foreground">
                      <strong>Public passphrase</strong> (optional): Encrypts wallet for viewing. You can leave this empty.
                    </p>
                    <p className="text-muted-foreground">
                      <strong>Private passphrase</strong> (required): Encrypts private keys. Required for all spending operations.
                    </p>
                  </div>
                </div>
              </div>

              <div className="space-y-4">
                {/* Public Passphrase */}
                <div className="space-y-2">
                  <label className="text-sm font-medium">Public Passphrase <span className="text-muted-foreground">(Optional)</span></label>
                  <p className="text-xs text-muted-foreground">Encrypts wallet database for viewing. Leave empty for no encryption.</p>
                  <div className="relative">
                    <SecretInput
                      revealed={showPublicPass}
                      value={publicPassphrase}
                      onChange={(e) => setPublicPassphrase(e.target.value)}
                      className="w-full px-4 py-2 pr-10 bg-background border border-border rounded-lg focus:outline-none focus:ring-2 focus:ring-primary"
                      placeholder="Enter public passphrase (optional)"
                    />
                    <button
                      onClick={() => setShowPublicPass(!showPublicPass)}
                      className="absolute right-3 top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground"
                    >
                      {showPublicPass ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
                    </button>
                  </div>
                  {publicPassphrase && (
                    <div className="space-y-1">
                      <div className="h-2 bg-muted rounded-full overflow-hidden">
                        <div className={`h-full ${publicStrength.color} ${publicStrength.width} transition-all`} />
                      </div>
                      <p className="text-xs text-muted-foreground">Strength: {publicStrength.strength}</p>
                    </div>
                  )}
                  {publicTooShort && (
                    <p className="text-xs text-red-500 flex items-center gap-1">
                      <AlertCircle className="h-3 w-3" /> Must be at least 8 characters.
                    </p>
                  )}
                  <SecretInput
                    revealed={showPublicPass}
                    minLength={8}
                    value={confirmPublicPass}
                    onChange={(e) => setConfirmPublicPass(e.target.value)}
                    className={`w-full px-4 py-2 bg-background border rounded-lg focus:outline-none focus:ring-2 focus:ring-primary ${
                      publicMatch === false ? 'border-red-500/50' : publicMatch === true ? 'border-green-500/50' : 'border-border'
                    }`}
                    placeholder="Confirm public passphrase"
                  />
                  {publicMatch === true && (
                    <p className="text-xs text-green-500 flex items-center gap-1">
                      <Check className="h-3 w-3" /> Public passphrases match
                    </p>
                  )}
                  {publicMatch === false && (
                    <p className="text-xs text-red-500 flex items-center gap-1">
                      <AlertCircle className="h-3 w-3" /> Public passphrases do not match
                    </p>
                  )}
                </div>

                {/* Private Passphrase */}
                <div className="space-y-2">
                  <label className="text-sm font-medium">Private Passphrase <span className="text-red-500">*</span></label>
                  <p className="text-xs text-muted-foreground">Required: Encrypts private keys for sending/signing transactions. Minimum 8 characters.</p>
                  <div className="relative">
                    <SecretInput
                      revealed={showPrivatePass}
                      minLength={8}
                      value={privatePassphrase}
                      onChange={(e) => setPrivatePassphrase(e.target.value)}
                      className="w-full px-4 py-2 pr-10 bg-background border border-border rounded-lg focus:outline-none focus:ring-2 focus:ring-primary"
                      placeholder="Enter private passphrase (min 8 chars)"
                    />
                    <button
                      onClick={() => setShowPrivatePass(!showPrivatePass)}
                      className="absolute right-3 top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground"
                    >
                      {showPrivatePass ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
                    </button>
                  </div>
                  {privatePassphrase && (
                    <div className="space-y-1">
                      <div className="h-2 bg-muted rounded-full overflow-hidden">
                        <div className={`h-full ${privateStrength.color} ${privateStrength.width} transition-all`} />
                      </div>
                      <p className="text-xs text-muted-foreground">Strength: {privateStrength.strength}</p>
                    </div>
                  )}
                  {privateTooShort && (
                    <p className="text-xs text-red-500 flex items-center gap-1">
                      <AlertCircle className="h-3 w-3" /> Must be at least 8 characters.
                    </p>
                  )}
                  <SecretInput
                    revealed={showPrivatePass}
                    minLength={8}
                    value={confirmPrivatePass}
                    onChange={(e) => setConfirmPrivatePass(e.target.value)}
                    className={`w-full px-4 py-2 bg-background border rounded-lg focus:outline-none focus:ring-2 focus:ring-primary ${
                      privateMatch === false ? 'border-red-500/50' : privateMatch === true ? 'border-green-500/50' : 'border-border'
                    }`}
                    placeholder="Confirm private passphrase"
                  />
                  {privateMatch === true && (
                    <p className="text-xs text-green-500 flex items-center gap-1">
                      <Check className="h-3 w-3" /> Private passphrases match
                    </p>
                  )}
                  {privateMatch === false && (
                    <p className="text-xs text-red-500 flex items-center gap-1">
                      <AlertCircle className="h-3 w-3" /> Private passphrases do not match
                    </p>
                  )}
                </div>
              </div>

              <div className="flex gap-4">
                <button
                  onClick={() => setStep(mode === 'restore' ? 'restore-seed' : 'generate')}
                  className="flex-1 py-3 border border-border rounded-lg hover:bg-background/50 transition-colors"
                >
                  Back
                </button>
                <button
                  onClick={() => {
                    if (validatePassphrases()) {
                      setError(null);
                      if (mode === 'restore') {
                        setStep('creating');
                        handleCreateWallet();
                      } else {
                        setStep('confirm');
                      }
                    }
                  }}
                  disabled={!canSubmitPassphrases}
                  className="flex-1 py-3 bg-primary text-white rounded-lg hover:bg-primary/90 transition-colors font-semibold disabled:opacity-50 disabled:cursor-not-allowed"
                >
                  {mode === 'restore' ? 'Restore Wallet' : 'Continue'}
                </button>
              </div>
            </div>
          )}

          {/* Confirm Seed Step */}
          {step === 'confirm' && (
            <div className="space-y-6">
              <CardHeader
                icon={CheckCircle}
                variant="section"
                title="Confirm Your Seed"
                subtitle="Enter the following words from your seed phrase"
              />

              <div className="space-y-4">
                {randomWordIndices.map((idx) => (
                  <div key={idx} className="space-y-2">
                    <label className="text-sm font-medium">Word #{idx + 1}</label>
                    <input
                      type="text"
                      value={confirmWords[idx] || ''}
                      onChange={(e) => {
                        setConfirmWords({ ...confirmWords, [idx]: e.target.value });
                        // Clear error when user starts typing
                        if (error) setError(null);
                      }}
                      className="w-full px-4 py-2 bg-background border border-border rounded-lg focus:outline-none focus:ring-2 focus:ring-primary"
                      placeholder={`Enter word #${idx + 1}`}
                      autoComplete="off"
                    />
                  </div>
                ))}
              </div>

              <div className="flex gap-4">
                <button
                  onClick={() => setStep('passphrases')}
                  className="flex-1 py-3 border border-border rounded-lg hover:bg-background/50 transition-colors"
                >
                  Back
                </button>
                <button
                  onClick={() => {
                    if (validateSeedConfirmation()) {
                      setError(null);
                      setStep('creating');
                      handleCreateWallet();
                    }
                  }}
                  className="flex-1 py-3 bg-primary text-white rounded-lg hover:bg-primary/90 transition-colors font-semibold"
                >
                  Create Wallet
                </button>
              </div>
            </div>
          )}

          {/* Watch-only Step */}
          {step === 'watchonly' && (
            <div className="space-y-6">
              <CardHeader
                icon={Eye}
                variant="section"
                title="Watch-only Wallet"
                subtitle="Tracks an account without holding its keys"
              />

              <div className="bg-muted/20 border border-border/30 rounded-lg p-4">
                <div className="flex items-start gap-2">
                  <AlertCircle className="h-5 w-5 text-primary flex-shrink-0 mt-0.5" />
                  <div className="space-y-1 text-sm text-muted-foreground">
                    <p className="font-semibold text-foreground">What is a watch-only wallet?</p>
                    <p>It tracks balances and transactions for an extended public key (xpub) and holds no private keys, so it cannot sign on its own. To spend, pair a hardware wallet below and use the Offline signing tab.</p>
                  </div>
                </div>
              </div>

              <div className="p-4 rounded-lg bg-muted/20 border border-border/30 space-y-2">
                <p className="text-sm font-semibold">From the hardware wallet</p>
                <AccountExportPicker
                  newWallet
                  onDevice={(device, loaded) => {
                    setDetectedDevice(device);
                    setSigningDevice(device);
                    setDeviceDialogOpen(loaded);
                  }}
                  onSelectionChange={(sel) => {
                    // The lowest device index creates the wallet, so a
                    // selected account 0 always becomes the default account.
                    const ordered = [...sel].sort((a, b) => a.account - b.account);
                    setFileAccounts(ordered);
                    if (ordered.length > 0) {
                      setXpub(ordered[0].dpub);
                      if (error) setError(null);
                    } else if (fileAccounts.length > 0) {
                      setXpub('');
                    }
                  }}
                />
                {fileAccounts.length > 0 && fileAccounts[0].account === 0 && (
                  <p className="text-xs text-muted-foreground">
                    "{fileAccounts[0].editedName}" (m/44'/42'/0') creates the wallet as its default
                    account
                    {fileAccounts.length > 1
                      ? `; ${fileAccounts.length - 1} more account${fileAccounts.length > 2 ? 's' : ''} will be imported after creation`
                      : ''}
                    .
                  </p>
                )}
                {fileAccounts.length > 0 && fileAccounts[0].account !== 0 && (
                  <p className="text-xs text-red-500 flex items-center gap-1">
                    <AlertCircle className="h-3 w-3 shrink-0" />
                    Account 0 of the device must be selected to create a new wallet. If it is not
                    listed, pair account 0 on the device first.
                  </p>
                )}
              </div>

              <div className="space-y-2">
                <label className="text-sm font-medium">Extended Public Key (xpub) <span className="text-red-500">*</span></label>
                <textarea
                  value={xpub}
                  onChange={(e) => {
                    setXpub(e.target.value);
                    if (error) setError(null);
                  }}
                  rows={3}
                  disabled={fileAccounts.length > 0}
                  placeholder="dpub..."
                  className="w-full px-4 py-3 bg-background border border-border rounded-lg focus:outline-none focus:ring-2 focus:ring-primary font-mono text-sm disabled:opacity-60"
                />
                {fileAccounts.length > 0 && (
                  <p className="text-xs text-muted-foreground">
                    Filled from the device. Use Clear above to type a key yourself.
                  </p>
                )}
                {xpubTrimmed !== '' && !xpubValid && (
                  <p className="text-xs text-red-500 flex items-center gap-1">
                    <AlertCircle className="h-3 w-3" /> Must start with dpub (mainnet) or tpub (testnet).
                  </p>
                )}
                <p className="text-xs text-muted-foreground">Paste the account extended public key from your wallet.</p>
                {xpubValid && xpubTrimmed.length > 30 && (
                  <div className="p-3 rounded-lg bg-muted/20 border border-border/30">
                    <p className="text-xs text-muted-foreground mb-1">Verify against your device</p>
                    <KeyEnds value={xpubTrimmed} className="text-sm" />
                  </div>
                )}
              </div>

              {xpubValid && (
                <div className="space-y-2">
                  <p className="text-sm font-medium">
                    Signing device <span className="text-red-500">*</span>
                  </p>
                  <p className="text-xs text-muted-foreground">
                    The device that holds the key. The wallet writes every request in the form this device reads.
                  </p>
                  <SigningDeviceChoice value={signingDevice} onChange={setSigningDevice} detected={detectedDevice} />
                </div>
              )}
              {deviceDialogOpen && (
                <SigningDeviceDialog
                  detected={detectedDevice}
                  initial={signingDevice}
                  onClose={() => setDeviceDialogOpen(false)}
                  onConfirm={(device) => {
                    setSigningDevice(device);
                    setDeviceDialogOpen(false);
                  }}
                />
              )}

              <div className="space-y-2">
                <label className="text-sm font-medium">Public Passphrase <span className="text-muted-foreground">(Optional)</span></label>
                <p className="text-xs text-muted-foreground">Encrypts the wallet database for viewing. Leave empty for no encryption.</p>
                <div className="relative">
                  <SecretInput
                    revealed={showPublicPass}
                    value={publicPassphrase}
                    onChange={(e) => setPublicPassphrase(e.target.value)}
                    className="w-full px-4 py-2 pr-10 bg-background border border-border rounded-lg focus:outline-none focus:ring-2 focus:ring-primary"
                    placeholder="Enter public passphrase (optional)"
                  />
                  <button
                    onClick={() => setShowPublicPass(!showPublicPass)}
                    className="absolute right-3 top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground"
                  >
                    {showPublicPass ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
                  </button>
                </div>
                {publicTooShort && (
                  <p className="text-xs text-red-500 flex items-center gap-1">
                    <AlertCircle className="h-3 w-3" /> Must be at least 8 characters.
                  </p>
                )}
                {publicPassphrase && (
                  <SecretInput
                    revealed={showPublicPass}
                    value={confirmPublicPass}
                    onChange={(e) => setConfirmPublicPass(e.target.value)}
                    className={`w-full px-4 py-2 bg-background border rounded-lg focus:outline-none focus:ring-2 focus:ring-primary ${
                      publicMatch === false ? 'border-red-500/50' : publicMatch === true ? 'border-green-500/50' : 'border-border'
                    }`}
                    placeholder="Confirm public passphrase"
                  />
                )}
              </div>

              <div className="flex gap-4">
                <button
                  onClick={() => {
                    setError(null);
                    setStep('choose');
                  }}
                  className="flex-1 py-3 border border-border rounded-lg hover:bg-background/50 transition-colors"
                >
                  Back
                </button>
                <button
                  onClick={() => {
                    setError(null);
                    setStep('creating');
                    handleCreateWallet();
                  }}
                  disabled={!canSubmitWatchOnly}
                  className="flex-1 py-3 bg-primary text-white rounded-lg hover:bg-primary/90 transition-colors font-semibold disabled:opacity-50 disabled:cursor-not-allowed"
                >
                  Create Watch-only Wallet
                </button>
              </div>
            </div>
          )}

          {/* Creating Step */}
          {step === 'creating' && (
            <div className="text-center space-y-6">
              <div className="flex justify-center">
                <Spinner className="h-16 w-16" />
              </div>
              <h2 className="text-2xl font-bold">Creating Your Wallet...</h2>
              <p className="text-muted-foreground">Please wait while we securely create your wallet</p>
            </div>
          )}

          {/* Success Step */}
          {step === 'success' && (
            <div className="text-center space-y-6">
              <div className="flex justify-center">
                <div className="p-4 rounded-full bg-green-500/10 border border-green-500/20">
                  <CheckCircle className="h-12 w-12 text-green-500" />
                </div>
              </div>
              <h2 className="text-2xl font-bold text-green-500">Wallet Created Successfully!</h2>
              {!accountImport && <p className="text-muted-foreground">Redirecting to your dashboard...</p>}
              {accountImport && accountImport.results === null && (
                <div role="status" className="p-5 rounded-xl border border-primary/30 bg-primary/5 space-y-3">
                  <div className="flex items-center justify-center gap-3">
                    <Spinner className="inline-block h-6 w-6" />
                    <p className="text-lg font-semibold">Please wait, creating accounts</p>
                  </div>
                  <p className="text-sm text-muted-foreground">
                    Adding {accountImport.total} more {accountImport.total === 1 ? 'account' : 'accounts'} of the
                    device to the wallet. Keep this page open.
                  </p>
                </div>
              )}
              {accountImport && accountImport.results !== null && (
                <div className="p-5 rounded-xl border border-border/50 bg-muted/10 space-y-3 text-left">
                  <p className="text-base font-semibold text-center">
                    {importFailed ? 'Some accounts were not added' : 'Accounts created'}
                  </p>
                  {accountImport.failure && (
                    <p className="text-sm text-red-500 break-words">{accountImport.failure}</p>
                  )}
                  <ul className="space-y-1.5">
                    {accountImport.results.map((r) => (
                      <li key={r.accountName} className="flex items-start gap-2 text-sm">
                        {r.imported && !r.error ? (
                          <CheckCircle className="h-4 w-4 text-green-500 mt-0.5 shrink-0" />
                        ) : (
                          <AlertCircle className="h-4 w-4 text-red-500 mt-0.5 shrink-0" />
                        )}
                        <span className="min-w-0 break-words">
                          <span className="font-medium">{r.accountName}</span>{' '}
                          <span className="text-muted-foreground">
                            {r.imported && !r.error ? 'added' : r.error || 'not added'}
                          </span>
                        </span>
                      </li>
                    ))}
                  </ul>
                  {importFailed ? (
                    <div className="text-center space-y-2">
                      <p className="text-xs text-muted-foreground">
                        An account that is missing can be added later under the wallet's accounts.
                      </p>
                      <button
                        type="button"
                        onClick={leaveSetup}
                        className="px-4 py-2 rounded-lg bg-primary text-primary-foreground text-sm font-medium hover:bg-primary/90"
                      >
                        Continue
                      </button>
                    </div>
                  ) : (
                    <p className="text-sm text-muted-foreground text-center">Redirecting to your dashboard...</p>
                  )}
                </div>
              )}
            </div>
          )}

          {/* Error Display */}
          {error && step !== 'creating' && (
            <div className="mt-4 p-4 bg-red-500/10 border border-red-500/20 rounded-lg flex items-start gap-2">
              <AlertCircle className="h-5 w-5 text-red-500 flex-shrink-0 mt-0.5" />
              <p className="text-sm text-red-500">{error}</p>
            </div>
          )}
        </div>
      </div>
    </div>
  );
};

