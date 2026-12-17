// Copyright (c) 2015-2025 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { Outlet, useLocation } from 'react-router-dom';
import { TabBar } from '../components/common/TabBar';

const tabs = [
  { path: 'wallet', label: 'Wallet' },
  { path: 'privacy', label: 'Privacy & Security' },
  { path: 'tor', label: 'Tor' },
  { path: 'logs', label: 'Logs' },
  { path: 'themes', label: 'Themes' },
  { path: 'security', label: 'Security' },
  { path: 'alerts', label: 'Alerts' },
  { path: 'mcp', label: 'MCP' },
  { path: 'about', label: 'About' },
];

export const SettingsPage = () => {
  const location = useLocation();
  // The segment after /settings/, so a sub-tab such as mcp/certificates keeps
  // its parent tab active.
  const active = location.pathname.split('/settings/')[1]?.split('/')[0] || 'wallet';

  return (
    <div className="space-y-6">

      <TabBar
        tabs={tabs.map((tab) => ({ key: tab.path, label: tab.label, to: tab.path }))}
        active={active}
        bleed
      />

      <Outlet />
    </div>
  );
};
