// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import type { ReactNode } from 'react';
import { Link } from 'react-router-dom';
import { Server } from 'lucide-react';
import { useChainMode } from '../../hooks/useChainMode';

// NeedsFullNode says a feature is off because the box runs in SPV mode.
export const NeedsFullNode = ({ feature }: { feature: string }) => (
  <div className="p-6 rounded-xl bg-gradient-card border border-border/50">
    <div className="flex items-center gap-2 mb-1">
      <Server className="h-5 w-5 text-primary" />
      <h3 className="font-semibold">{feature} needs the full node</h3>
    </div>
    <p className="text-sm text-muted-foreground">
      This box runs in SPV mode.{' '}
      <Link to="/wallet/settings/wallet" className="text-primary hover:underline">
        Switch in Settings
      </Link>
    </p>
  </div>
);

// FullNodeGate shows its children on a full node and the SPV notice otherwise.
// It renders nothing until the mode is known, so a gated page never fires its
// requests at a node that is off.
export const FullNodeGate = ({ feature, children }: { feature: string; children?: ReactNode }) => {
  const { mode, loading } = useChainMode();
  if (loading) return null;
  if (mode === 'spv') return <NeedsFullNode feature={feature} />;
  return <>{children}</>;
};
