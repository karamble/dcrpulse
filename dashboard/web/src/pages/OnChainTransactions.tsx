import { Navigate, Outlet, useLocation } from 'react-router-dom';
import { useWalletReady } from '../hooks/useWalletReady';
import { TabBar } from '../components/common/TabBar';

const fullTabs = [
  { path: 'send', label: 'Send' },
  { path: 'receive', label: 'Receive' },
  { path: 'history', label: 'History' },
  { path: 'export', label: 'Export' },
  { path: 'sign', label: 'Sign & Verify' },
];

const offlineTab = { path: 'offline', label: 'Offline signing' };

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

  // A watch-only wallet cannot sign in-app, so Offline signing takes the place
  // of Send. A full wallet signs in-app and has no Offline signing tab.
  const tabs = isWatchOnly ? fullTabs.map((t) => (t.path === 'send' ? offlineTab : t)) : fullTabs;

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
