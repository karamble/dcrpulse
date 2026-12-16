// Copyright (c) 2015-2025 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { Outlet, useLocation } from 'react-router-dom';
import { useWalletReady } from '../hooks/useWalletReady';
import { TabBar } from '../components/common/TabBar';

const tabs = [
  { path: 'purchase', label: 'Purchase' },
  { path: 'autobuyer', label: 'Auto Buyer' },
  { path: 'status', label: 'Ticket Status' },
  { path: 'history', label: 'History' },
  { path: 'statistics', label: 'Statistics' },
];

export const StakingPage = () => {
  const location = useLocation();
  const active = location.pathname.split('/').pop() || 'purchase';
  // Watch-only wallets can view tickets but cannot buy them (no signing), so
  // drop the Purchase and Auto Buyer tabs.
  const { isWatchOnly } = useWalletReady();
  const visibleTabs = isWatchOnly
    ? tabs.filter((t) => t.path !== 'purchase' && t.path !== 'autobuyer')
    : tabs;

  return (
    <div className="space-y-6">

      <TabBar
        tabs={visibleTabs.map((tab) => ({ key: tab.path, label: tab.label, to: tab.path }))}
        active={active}
        bleed
      />

      <Outlet />
    </div>
  );
};
