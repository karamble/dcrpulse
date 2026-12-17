// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { Outlet, useLocation } from 'react-router-dom';
import { KeyRound, ShieldCheck } from 'lucide-react';
import { TabBar } from '../common/TabBar';

const base = '/wallet/settings/mcp';

// McpSettingsLayout splits the MCP settings into agent access and the
// listener's TLS certificate, each with its own URL.
export const McpSettingsLayout = () => {
  const { pathname } = useLocation();
  const active = pathname.startsWith(`${base}/certificates`) ? 'certificates' : 'access';
  return (
    <div className="space-y-4">
      <TabBar
        size="section"
        active={active}
        tabs={[
          { key: 'access', label: 'Access', icon: KeyRound, to: base },
          { key: 'certificates', label: 'Certificates', icon: ShieldCheck, to: `${base}/certificates` },
        ]}
      />
      <Outlet />
    </div>
  );
};
