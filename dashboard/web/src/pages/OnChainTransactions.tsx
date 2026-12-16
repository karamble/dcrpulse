import { Navigate, Outlet, useLocation } from 'react-router-dom';
import { useWalletReady } from '../hooks/useWalletReady';
import { TabBar } from '../components/common/TabBar';

const allTabs = [
  { path: 'send', label: 'Send' },
  { path: 'receive', label: 'Receive' },
  { path: 'history', label: 'History' },
  { path: 'export', label: 'Export' },
  { path: 'sign', label: 'Sign & Verify' },
  { path: 'offline', label: 'Offline signing' },
];

// OnChainTransactionsIndex picks the default sub-tab once the wallet status is
// known: watch-only wallets cannot sign in-app, so they land on Offline signing
// (export -> sign on device -> import -> broadcast) rather than Send.
export const OnChainTransactionsIndex = () => {
  const { isWatchOnly, loading } = useWalletReady();
  if (loading) return null;
  return <Navigate to={isWatchOnly ? 'offline' : 'send'} replace />;
};

export const OnChainTransactions = () => {
  const location = useLocation();
  const active = location.pathname.split('/').pop() || 'send';
  const { isWatchOnly } = useWalletReady();

  // A watch-only wallet cannot sign in-app, so it spends through the Offline
  // signing tab (Send hidden). A full wallet signs in-app and has no use for
  // Offline signing (that tab hidden).
  const tabs = allTabs.filter((t) => (isWatchOnly ? t.path !== 'send' : t.path !== 'offline'));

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
