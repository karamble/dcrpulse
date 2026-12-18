// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useEffect, useMemo, useState } from 'react';
import { Link } from 'react-router-dom';
import {
  AlertCircle,
  ArrowRight,
  Check,
  Circle,
  Copy,
  HelpCircle,
  Info,
  Loader2,
  XCircle,
} from 'lucide-react';
import {
  BisonrelayStage,
  BisonrelayStatus,
  getBisonrelayStatus,
  restoreBisonrelayBackup,
  setupBisonrelay,
} from '../../services/bisonrelayApi';
import {
  LightningChannel,
  LightningStatus,
  getLightningChannels,
  getLightningStatus,
} from '../../services/lightningApi';
import { BisonrelayDisclaimer } from './BisonrelayDisclaimer';
import { apiError } from '../../utils/apiError';
import { useClipboard } from '../../hooks/useClipboard';
import { Alert } from '../common/Alert';

const DISCLAIMER_ACCEPTED_KEY = 'dcrpulse.br.disclaimer-accepted';

interface Props {
  onReady: () => void;
}

type StepStatus = 'pending' | 'in-progress' | 'done' | 'blocked';

interface Step {
  id: 'ln-unlock' | 'ln-channel' | 'ln-graph' | 'br-identity' | 'br-server';
  label: string;
  description: string;
  status: StepStatus;
  detail?: string;
  // rawDetail is the underlying brclientd error string when we replaced
  // `detail` with a friendlier translation. Surfaced behind a toggle so
  // we are not hiding the real reason from power users.
  rawDetail?: string;
}

export const BisonrelaySetupWizard = ({ onReady }: Props) => {
  const [disclaimerAccepted, setDisclaimerAccepted] = useState<boolean>(() => {
    try {
      return localStorage.getItem(DISCLAIMER_ACCEPTED_KEY) === 'true';
    } catch {
      return false;
    }
  });
  const [status, setStatus] = useState<BisonrelayStatus | null>(null);
  const [lnStatus, setLnStatus] = useState<LightningStatus | null>(null);
  const [lnChannels, setLnChannels] = useState<LightningChannel[] | null>(null);
  const [statusErr, setStatusErr] = useState<string | null>(null);
  const [nick, setNick] = useState('');
  const [fullName, setFullName] = useState('');
  const [submitErr, setSubmitErr] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [restoreFile, setRestoreFile] = useState<File | null>(null);
  const [restoring, setRestoring] = useState(false);
  const [restoreStaged, setRestoreStaged] = useState(false);
  const [restoreErr, setRestoreErr] = useState<string | null>(null);

  useEffect(() => {
    if (!disclaimerAccepted) return;
    let cancelled = false;
    const poll = async () => {
      while (!cancelled) {
        const [brRes, lnRes, chRes] = await Promise.allSettled([
          getBisonrelayStatus(),
          getLightningStatus(),
          getLightningChannels(),
        ]);
        if (cancelled) return;
        if (brRes.status === 'fulfilled') {
          setStatus(brRes.value);
          setStatusErr(null);
          if (brRes.value.stage === 'ready') {
            setTimeout(() => onReady(), 400);
            return;
          }
        } else {
          setStatus(null);
          setStatusErr(
            (brRes.reason as any)?.message || 'Could not reach brclientd',
          );
        }
        if (lnRes.status === 'fulfilled') {
          setLnStatus(lnRes.value);
        }
        if (chRes.status === 'fulfilled') {
          setLnChannels(chRes.value.channels);
        }
        await new Promise((r) => setTimeout(r, 2000));
      }
    };
    poll();
    return () => {
      cancelled = true;
    };
  }, [disclaimerAccepted, onReady]);

  const acceptDisclaimer = () => {
    try {
      localStorage.setItem(DISCLAIMER_ACCEPTED_KEY, 'true');
    } catch {
      /* ignore quota / private-mode errors */
    }
    setDisclaimerAccepted(true);
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!nick.trim() || submitting) return;
    setSubmitting(true);
    setSubmitErr(null);
    try {
      await setupBisonrelay(nick.trim(), fullName.trim());
    } catch (err: any) {
      setSubmitErr(apiError(err, 'Setup failed'));
    } finally {
      setSubmitting(false);
    }
  };

  const handleRestore = async () => {
    if (!restoreFile || restoring) return;
    setRestoring(true);
    setRestoreErr(null);
    try {
      await restoreBisonrelayBackup(restoreFile);
      // brclientd stages the tarball and restarts to extract it; the
      // status polling above picks the daemon back up automatically.
      setRestoreStaged(true);
    } catch (err: any) {
      setRestoreErr(apiError(err, 'Restore failed'));
    } finally {
      setRestoring(false);
    }
  };

  const steps = useMemo<Step[]>(
    () => deriveSteps(status, lnStatus, lnChannels),
    [status, lnStatus, lnChannels],
  );
  const hubPending = useMemo(
    () => findHubPendingChannel(status, lnChannels),
    [status, lnChannels],
  );

  if (!disclaimerAccepted) {
    return <BisonrelayDisclaimer onAcknowledge={acceptDisclaimer} />;
  }

  const currentStep = steps.find((s) => s.status === 'in-progress');
  const allDone = steps.every((s) => s.status === 'done');
  // Gate nickname entry on a fully synced Lightning graph: until then BR
  // cannot route to the relay server, so creating the identity would only
  // lead to the misleading "insufficient local balance" route error.
  const graphSynced = lnStatus?.syncedToGraph === true;
  // brclientd waits for the wallet's Lightning node and stays silent until
  // one exists, so an unreachable brclientd is expected until then.
  const lnNeedsSetup = lnStatus?.stage === 'needs-setup';

  return (
    <div className="space-y-4 w-full max-w-2xl mx-auto overflow-x-clip">
      <div className="p-6 rounded-xl bg-gradient-card border border-border/50 space-y-5">
        <div>
          <h2 className="text-lg font-semibold">Bison Relay setup</h2>
          <p className="text-sm text-muted-foreground mt-1">
            Bison Relay sends encrypted messages paid for over Lightning.
            A few Lightning steps need to be in place first; the wizard
            walks through each one and lands you on the Bison Relay
            overview when they're all set.
          </p>
        </div>

        {statusErr && !restoreStaged && lnNeedsSetup && (
          <Alert tone="info" title="Set up Lightning first">
            <p className="mt-1">
              Bison Relay pays for its messages over Lightning, so it starts
              once your wallet has a Lightning node. The wizard continues by
              itself after that.
            </p>
          </Alert>
        )}
        {statusErr && !restoreStaged && !lnNeedsSetup && (
          <Alert tone="warning" icon={AlertCircle} title="brclientd is not reachable yet">
            <p className="mt-1">
              It may be starting up after a stack restart, or the container
              is not running. The wizard keeps polling and will update as
              soon as it is back.
            </p>
            <pre className="mt-2 text-[10px] opacity-75 whitespace-pre-wrap break-words">
              {statusErr}
            </pre>
          </Alert>
        )}

        <ol className="space-y-3">
          {steps.map((s) => (
            <ChecklistRow key={s.id} step={s} />
          ))}
        </ol>

        {currentStep?.id === 'br-identity' && graphSynced && !restoreStaged && (
          <>
            <div className="rounded-lg bg-muted/20 border border-border/30 p-3 flex items-start gap-2">
              <Info className="h-4 w-4 text-primary shrink-0 mt-0.5" />
              <div className="text-xs text-muted-foreground space-y-1.5">
                <p>
                  We suggest using a separate wallet for Bison Relay rather than
                  your main wallet, so your messaging identity and its Lightning
                  channels stay isolated from your everyday funds.
                </p>
                <Link
                  to="/wallet/select"
                  className="inline-flex items-center gap-1.5 text-primary hover:underline font-medium"
                >
                  Switch wallet <ArrowRight className="h-3.5 w-3.5" />
                </Link>
              </div>
            </div>
            <IdentityForm
              nick={nick}
              fullName={fullName}
              submitting={submitting}
              submitErr={submitErr}
              onNickChange={setNick}
              onNameChange={setFullName}
              onSubmit={handleSubmit}
            />
            <RestoreBackupForm
              file={restoreFile}
              restoring={restoring}
              error={restoreErr}
              onFileChange={setRestoreFile}
              onRestore={handleRestore}
            />
          </>
        )}

        {restoreStaged && (
          <div className="rounded-lg bg-muted/20 border border-border/30 p-3 flex items-start gap-2">
            <Loader2 className="h-4 w-4 animate-spin text-primary shrink-0 mt-0.5" />
            <p className="text-xs text-muted-foreground">
              Backup uploaded. brclientd is restarting with the restored
              state; the wizard continues automatically once it is back.
            </p>
          </div>
        )}

        {currentStep?.id === 'ln-unlock' && (
          <Link
            to="/wallet/lightning"
            className="inline-flex items-center gap-2 px-4 py-2 rounded-lg bg-gradient-primary text-white font-semibold text-sm"
          >
            {lnNeedsSetup ? 'Set up Lightning' : 'Unlock Lightning'} <ArrowRight className="h-4 w-4" />
          </Link>
        )}

        {currentStep?.id === 'ln-channel' && status?.recommendedPeer && !hubPending && (
          <ChannelGateActions peer={status.recommendedPeer} />
        )}

        {currentStep?.id === 'ln-graph' && (
          <div className="space-y-2">
            <p className="text-xs text-muted-foreground">
              Usually nothing to do here. dcrlnd is waiting on the channel_update
              gossip message from the BR hub. This typically clears within a few
              minutes of the channel becoming active.
            </p>
            <p className="text-xs text-muted-foreground">
              If this stays stuck, make sure your Lightning wallet is unlocked.
            </p>
            <Link
              to="/wallet/lightning"
              className="inline-flex items-center gap-2 px-4 py-2 rounded-lg bg-gradient-primary text-white font-semibold text-sm"
            >
              Check Lightning wallet <ArrowRight className="h-4 w-4" />
            </Link>
          </div>
        )}

        {allDone && status?.stage === 'ready' && (
          <p className="text-sm text-success">All checks pass. Loading overview…</p>
        )}
      </div>
    </div>
  );
};

const ChecklistRow = ({ step }: { step: Step }) => {
  const Icon = step.status === 'done' ? Check
    : step.status === 'in-progress' ? Loader2
    : step.status === 'blocked' ? XCircle
    : Circle;
  const iconClass = step.status === 'done' ? 'text-success'
    : step.status === 'in-progress' ? 'text-primary animate-spin'
    : step.status === 'blocked' ? 'text-destructive'
    : 'text-muted-foreground';
  const titleClass = step.status === 'pending' ? 'text-muted-foreground'
    : step.status === 'done' ? 'text-foreground'
    : 'text-foreground';

  return (
    <li className="flex items-start gap-3">
      <Icon className={`h-5 w-5 mt-0.5 shrink-0 ${iconClass}`} />
      <div className="flex-1 min-w-0">
        <div className="flex items-center gap-2">
          <span className={`text-sm font-medium ${titleClass}`}>{step.label}</span>
          <InfoTooltip text={step.description} />
        </div>
        {step.detail && (
          <p className="mt-1 text-[11px] text-muted-foreground whitespace-pre-wrap break-words">
            {step.detail}
          </p>
        )}
        {step.rawDetail && (
          <details className="mt-1">
            <summary className="text-[11px] text-muted-foreground/70 cursor-pointer hover:text-muted-foreground select-none">
              Show technical details
            </summary>
            <pre className="mt-1 text-[11px] text-muted-foreground/80 whitespace-pre-wrap break-words">
              {step.rawDetail}
            </pre>
          </details>
        )}
      </div>
    </li>
  );
};

const InfoTooltip = ({ text }: { text: string }) => (
  <span className="relative group inline-flex">
    <HelpCircle className="h-3.5 w-3.5 text-muted-foreground/60 hover:text-muted-foreground cursor-help" />
    <span className="pointer-events-none absolute left-5 top-0 w-64 max-w-[calc(100vw-3rem)] p-2 rounded-md bg-background border border-border/50 shadow-lg text-xs text-foreground/90 opacity-0 group-hover:opacity-100 transition-opacity z-10">
      {text}
    </span>
  </span>
);

const ChannelGateActions = ({ peer }: { peer: string }) => {
  const { copy, isCopied } = useClipboard();
  const onCopy = () => void copy(peer);
  return (
    <div className="space-y-2">
      <p className="text-xs text-muted-foreground">
        Open a channel to this peer URI on the Lightning page. 0.5 DCR or
        more is recommended (1000 milliatoms is BR's minimum, anything
        larger gives routing headroom).
      </p>
      <div className="rounded-md bg-muted/20 border border-border/30 p-2 flex items-start gap-2">
        <code className="font-mono text-xs break-all flex-1">{peer}</code>
        <button
          onClick={onCopy}
          className="p-1 rounded hover:bg-muted/30 transition-colors"
          title="Copy peer URI"
        >
          <Copy className="h-4 w-4 text-muted-foreground" />
        </button>
      </div>
      {isCopied() && <p className="text-xs text-success">Copied!</p>}
      <Link
        to={`/wallet/lightning/channels?peer=${encodeURIComponent(peer)}`}
        className="inline-flex items-center gap-2 px-4 py-2 rounded-lg bg-gradient-primary text-white font-semibold text-sm"
      >
        Open channel on Lightning <ArrowRight className="h-4 w-4" />
      </Link>
    </div>
  );
};

interface IdentityFormProps {
  nick: string;
  fullName: string;
  submitting: boolean;
  submitErr: string | null;
  onNickChange: (v: string) => void;
  onNameChange: (v: string) => void;
  onSubmit: (e: React.FormEvent) => void;
}

const IdentityForm = ({
  nick,
  fullName,
  submitting,
  submitErr,
  onNickChange,
  onNameChange,
  onSubmit,
}: IdentityFormProps) => (
  <form onSubmit={onSubmit} className="space-y-3 pt-2 border-t border-border/50">
    <p className="text-sm text-muted-foreground">
      Choose a nickname; it identifies you to other BR users. Neither value
      can be changed once the identity is created.
    </p>
    <div>
      <label className="block text-xs text-muted-foreground mb-1" htmlFor="br-nick">
        Nickname (required)
      </label>
      <input
        id="br-nick"
        type="text"
        autoFocus
        value={nick}
        onChange={(e) => onNickChange(e.target.value)}
        disabled={submitting}
        maxLength={32}
        className="w-full px-3 py-2 rounded-lg bg-background border border-border text-foreground focus:outline-none focus:border-primary disabled:opacity-50"
      />
    </div>
    <div>
      <label className="block text-xs text-muted-foreground mb-1" htmlFor="br-name">
        Display name (optional)
      </label>
      <input
        id="br-name"
        type="text"
        value={fullName}
        onChange={(e) => onNameChange(e.target.value)}
        disabled={submitting}
        maxLength={64}
        className="w-full px-3 py-2 rounded-lg bg-background border border-border text-foreground focus:outline-none focus:border-primary disabled:opacity-50"
      />
    </div>
    {submitErr && (
      <div className="flex items-start gap-2 text-sm text-destructive">
        <AlertCircle className="h-4 w-4 mt-0.5 shrink-0" />
        <span>{submitErr}</span>
      </div>
    )}
    <div className="flex justify-end pt-1">
      <button
        type="submit"
        disabled={!nick.trim() || submitting}
        className="px-4 py-2 rounded-lg bg-gradient-primary text-white font-semibold transition text-sm disabled:opacity-50 disabled:cursor-not-allowed"
      >
        {submitting ? 'Creating…' : 'Create identity'}
      </button>
    </div>
  </form>
);

interface RestoreBackupFormProps {
  file: File | null;
  restoring: boolean;
  error: string | null;
  onFileChange: (f: File | null) => void;
  onRestore: () => void;
}

const RestoreBackupForm = ({
  file,
  restoring,
  error,
  onFileChange,
  onRestore,
}: RestoreBackupFormProps) => (
  <div className="space-y-3 pt-3 border-t border-border/50">
    <div>
      <p className="text-sm font-medium">Restore from backup</p>
      <p className="text-xs text-muted-foreground mt-1">
        Already have a Bison Relay backup? Upload the .tar.gz to restore
        your identity, contacts and message history instead of creating a
        new identity. After the restore the node automatically re-keys the
        encrypted session with every contact once it reconnects, so
        messaging resumes even from an older snapshot.
      </p>
    </div>
    <div className="rounded-lg bg-muted/20 border border-border/30 p-3 flex items-start gap-2">
      <Info className="h-4 w-4 text-primary shrink-0 mt-0.5" />
      <div className="text-xs text-muted-foreground space-y-1.5">
        <p>
          Only the Bison Relay state is restored: identity, contacts,
          message history, posts and shared files. A Lightning wallet
          contained in the backup is NOT restored; Bison Relay payments
          will use this node's Lightning wallet instead.
        </p>
        <p>
          Backups made by other Bison Relay clients (bruig, brclient) do
          not include chat history - those clients keep their logs outside
          the backup. Identity and contacts still restore fully.
        </p>
        <p>
          Stop using the client the backup was taken from before
          restoring. The same identity must never run in two clients at
          once; doing so corrupts the encrypted sessions with your
          contacts.
        </p>
      </div>
    </div>
    <input
      type="file"
      accept=".gz,application/gzip"
      disabled={restoring}
      onChange={(e) => onFileChange(e.target.files?.[0] ?? null)}
      className="block w-full text-xs text-muted-foreground file:mr-3 file:px-3 file:py-1.5 file:rounded-lg file:border-0 file:bg-muted/30 file:text-foreground file:text-xs file:cursor-pointer"
    />
    {error && (
      <div className="flex items-start gap-2 text-sm text-destructive">
        <AlertCircle className="h-4 w-4 mt-0.5 shrink-0" />
        <span>{error}</span>
      </div>
    )}
    <div className="flex justify-end">
      <button
        type="button"
        disabled={!file || restoring}
        onClick={onRestore}
        className="px-4 py-2 rounded-lg bg-muted/30 border border-border text-foreground font-semibold text-sm transition-colors hover:bg-muted/50 disabled:opacity-50 disabled:cursor-not-allowed"
      >
        {restoring ? 'Uploading…' : 'Restore backup'}
      </button>
    </div>
  </div>
);

// findHubPendingChannel returns the user-initiated pending-open channel to
// the recommended BR hub, if one exists. recommendedPeer is
// "<pubkey>@<host>:<port>"; the pubkey alone is what dcrlnd reports in
// LightningChannel.remotePubkey, so split on '@'.
function findHubPendingChannel(
  status: BisonrelayStatus | null,
  channels: LightningChannel[] | null,
): LightningChannel | undefined {
  const hubPubkey = status?.recommendedPeer?.split('@')[0] ?? '';
  if (!hubPubkey || !channels) return undefined;
  return channels.find(
    (c) =>
      c.status === 'pending-open' &&
      c.initiator === true &&
      c.remotePubkey === hubPubkey,
  );
}

function deriveSteps(
  status: BisonrelayStatus | null,
  lnStatus: LightningStatus | null,
  channels: LightningChannel[] | null,
): Step[] {
  const stage = status?.stage;
  const walletErr = status?.walletCheckErr ?? '';
  const peer = status?.recommendedPeer;
  const nick = status?.nick;

  const hubPending = findHubPendingChannel(status, channels);
  const hubChannelPendingOutbound = !!hubPending;
  // currentConfs/requiredConfs are populated by the backend's
  // fundingTxConfProgress; requiredConfs is 0 until the wallet observes the
  // funding tx, so omit the count in that window.
  const confSuffix =
    hubPending && hubPending.requiredConfs
      ? ` (${hubPending.currentConfs ?? 0}/${hubPending.requiredConfs})`
      : '';

  // We treat "no status yet" as everything pending. The first row is
  // pinned to in-progress so the user sees the spinner.
  const noStatus = !status;

  const isAfter = (cur: BisonrelayStage | undefined, target: BisonrelayStage) => {
    if (!cur) return false;
    const order: BisonrelayStage[] = [
      'waiting-for-dcrlnd',
      'waiting-for-channel',
      'needs-identity',
      'starting',
      'wallet-checking',
      'connecting',
      'disconnected',
      'ready',
    ];
    return order.indexOf(cur) > order.indexOf(target);
  };

  // The Lightning network graph must be fully synced before BR can route a
  // payment to the relay server. dcrlnd reports this via syncedToGraph; treat
  // anything other than an explicit true as "not synced yet" so a missing or
  // false flag never reads as ready.
  const graphSynced = lnStatus?.syncedToGraph === true;
  const graphReached = !noStatus && isAfter(stage, 'waiting-for-channel');

  // BR's CheckLNWalletUsable returns "insufficient local balance" when no
  // route to the relay server's LN node exists yet. Right after the first
  // channel opens that is almost always because (a) the channel to the hub
  // is still confirming on-chain or (b) the LN graph has not learned about
  // it yet. While the graph is still syncing we show that reason and keep
  // the raw brclientd error behind the toggle; only once the graph is synced
  // do we surface a remaining walletErr verbatim, so a genuine problem is
  // never hidden but the misleading route error never leads.
  const walletCheckFailing =
    walletErr !== '' &&
    (stage === 'wallet-checking' ||
      stage === 'connecting' ||
      stage === 'disconnected' ||
      stage === 'starting');

  let graphDetail: string | undefined;
  let graphRawDetail: string | undefined;
  if (graphReached && stage !== 'ready') {
    if (hubChannelPendingOutbound) {
      graphDetail =
        'Your channel to the Bison Relay hub is still confirming on-chain. It needs a few confirmations before Lightning can use it.';
      graphRawDetail = walletErr || undefined;
    } else if (!graphSynced) {
      graphDetail =
        'Lightning is still syncing the network graph. Payments to the Bison Relay hub cannot be routed until this finishes; it usually takes a few minutes after your first channel opens. No action needed.' +
        (stage === 'needs-identity'
          ? ' You can choose your Bison Relay nickname once it completes.'
          : '');
      graphRawDetail = walletErr || undefined;
    } else if (walletCheckFailing) {
      graphDetail = walletErr;
    }
  }

  return [
    {
      id: 'ln-unlock',
      label: 'Lightning wallet unlocked',
      description:
        'Bison Relay uses your Lightning wallet to pay tiny fees for sending messages. The wallet has to be unlocked first.',
      status: noStatus
        ? 'in-progress'
        : stage === 'waiting-for-dcrlnd'
        ? 'in-progress'
        : 'done',
      detail: stage === 'waiting-for-dcrlnd' ? walletErr : undefined,
    },
    {
      id: 'ln-channel',
      label: 'Lightning channel to the Bison Relay hub',
      description:
        'Messages are paid for through a Lightning channel. You need at least one open channel with the recommended hub before BR can start.',
      status: noStatus || stage === 'waiting-for-dcrlnd'
        ? 'pending'
        : stage === 'waiting-for-channel'
        ? 'in-progress'
        : 'done',
      detail:
        stage === 'waiting-for-channel'
          ? hubPending
            ? `Channel to the Bison Relay hub detected, waiting for on-chain confirmations${confSuffix}.`
            : peer
            ? `Recommended peer: ${peer}`
            : walletErr
          : undefined,
    },
    {
      id: 'ln-graph',
      label: 'Lightning network ready',
      description:
        'After a new channel opens, Lightning needs a few minutes to learn about it before payments can be routed. This step waits for that to happen.',
      status: !graphReached
        ? 'pending'
        : stage === 'ready'
        ? 'done'
        : !graphSynced || walletCheckFailing
        ? 'in-progress'
        : 'done',
      detail: graphDetail,
      rawDetail: graphRawDetail,
    },
    {
      id: 'br-identity',
      label: 'Bison Relay nickname',
      description:
        'Pick a nickname so other Bison Relay users can find you. Your identity is stored locally; you cannot rename it later.',
      status: noStatus
        ? 'pending'
        : nick
        ? 'done'
        : stage === 'needs-identity' && graphSynced
        ? 'in-progress'
        : 'pending',
    },
    {
      id: 'br-server',
      label: 'Connected to Bison Relay',
      description:
        'Once the Lightning steps and your nickname are set, dcrpulse connects to the Bison Relay network automatically.',
      status: stage === 'ready' ? 'done' : 'pending',
    },
  ];
}
