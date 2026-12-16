// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { MessageSquare } from 'lucide-react';
import { Alert } from '../common/Alert';

interface Props {
  onAcknowledge: () => void;
}

export const BisonrelayDisclaimer = ({ onAcknowledge }: Props) => {
  return (
    <div className="p-6 rounded-xl bg-gradient-card border border-border/50 space-y-6 max-w-2xl">
      <div className="flex items-center gap-3">
        <MessageSquare className="h-6 w-6 text-warning" />
        <h2 className="text-xl font-semibold">Enable Bison Relay</h2>
      </div>
      <p className="text-sm text-muted-foreground">
        Bison Relay is an end-to-end encrypted, Lightning-paid messaging network
        built on Decred. Setting it up here will run the BR client headlessly
        inside dcrpulse and bridge it to your existing dcrlnd for payments.
      </p>
      <Alert tone="warning" size="lg" title="Before you continue">
        <ul className="mt-2 list-disc list-inside space-y-1 text-xs">
          <li>Bison Relay is pre-1.0 and unaudited. Treat it as experimental.</li>
          <li>
            dcrpulse holds your BR identity key on disk in the brclientd data
            volume. Anyone with access to that volume can impersonate you.
          </li>
          <li>
            Sending and receiving messages costs DCR Lightning micropayments;
            you need a funded dcrlnd channel before BR will operate.
          </li>
          <li>
            The setup wizard will guide you through opening a channel to the
            recommended hub if one does not already exist.
          </li>
        </ul>
      </Alert>
      <div className="flex justify-end">
        <button
          onClick={onAcknowledge}
          className="px-4 py-2 rounded-lg bg-gradient-primary text-white font-semibold transition text-sm"
        >
          I Understand, Continue
        </button>
      </div>
    </div>
  );
};
