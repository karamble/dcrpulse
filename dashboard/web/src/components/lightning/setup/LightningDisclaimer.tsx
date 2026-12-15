import { Zap } from 'lucide-react';
import { Alert } from '../../common/Alert';

interface Props {
  onAcknowledge: () => void;
}

export const LightningDisclaimer = ({ onAcknowledge }: Props) => (
  <div className="p-6 rounded-xl bg-gradient-card border border-border/50 space-y-6 max-w-2xl">
    <div className="flex items-center gap-3">
      <Zap className="h-6 w-6 text-warning" />
      <h2 className="text-xl font-semibold">Enable Lightning Network</h2>
    </div>

    <p className="text-sm text-muted-foreground">
      Lightning is a layer-2 payment network for Decred. Activating it
      creates a dedicated wallet account, starts the dcrlnd daemon, and
      gives you channels for fast, low-fee payments. Before continuing,
      please read the following carefully.
    </p>

    <Alert tone="warning" size="lg" title="Lightning is experimental">
      <ul className="mt-2 text-xs list-disc list-inside space-y-1">
        <li>
          Funds locked into Lightning channels are at risk of partial or
          full loss if a counterparty misbehaves and you do not have a
          recent channel backup.
        </li>
        <li>
          You MUST back up your Static Channel Backup (SCB) file after
          opening any channel. Without it, channel-state recovery is
          impossible.
        </li>
        <li>
          Force-closing a channel ties up funds for a multi-day timelock.
        </li>
        <li>
          The Lightning wallet uses its own internal seed managed by
          dcrlnd. The dashboard does not display this seed; recovery
          happens via the SCB backup mechanism.
        </li>
      </ul>
    </Alert>

    <p className="text-sm text-muted-foreground">
      Continuing will create a new dcrwallet account named{' '}
      <code className="px-1 py-0.5 rounded bg-muted/30 text-xs font-mono">
        lightning
      </code>{' '}
      and prompt for your wallet passphrase. The dedicated account
      isolates Lightning funds from your main on-chain balance.
    </p>

    <div className="flex justify-end gap-2 pt-2">
      <button
        type="button"
        onClick={onAcknowledge}
        className="px-4 py-2 rounded-lg bg-gradient-primary text-white font-semibold transition text-sm"
      >
        I Understand, Continue
      </button>
    </div>
  </div>
);
