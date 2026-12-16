// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useDexConn } from './DexLiveProvider';
import { Alert } from '../common/Alert';

// DexServerBanner is a compact notice shown while the DEX server is
// unreachable (connection state seeded from the exchanges snapshot and
// updated by live `conn` notes). Renders nothing while connected or before
// any state is known.
export const DexServerBanner = ({ host }: { host: string }) => {
  const conn = useDexConn(host);
  if (!conn || conn.status === 1) return null;
  return (
    <Alert tone="warning" size="sm" className="mx-4">
      <div className="truncate">
        DEX server {host} can not be connected. Retrying in the background.
      </div>
    </Alert>
  );
};
