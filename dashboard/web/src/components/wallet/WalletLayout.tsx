import { useEffect, useState } from 'react';
import { NavLink, Outlet } from 'react-router-dom';
import { LayoutDashboard, ArrowLeftRight, Settings, Users, UsersRound, ShieldCheck, Ticket, Vote, Zap, Wallet, FileClock } from 'lucide-react';
import { listWallets } from '../../services/api';
import { WalletSetup } from '../WalletSetup';
import { WalletSelection } from '../../pages/WalletSelection';
import { Spinner } from '../common/Spinner';
import { SharedWalletsBadge } from './shared/SharedWalletsBadge';

const navItemClass = ({ isActive }: { isActive: boolean }) =>
  `flex items-center gap-3 px-3 py-2 rounded-lg transition-colors shrink-0 whitespace-nowrap ${
    isActive
      ? 'bg-primary/20 text-primary font-semibold'
      : 'text-foreground hover:bg-muted/20'
  }`;

export const WalletLayout = () => {
  // Gate the sidebar on the wallet list: no wallets -> first-run setup; wallets
  // exist but none selected -> wallet picker; a wallet is active -> dashboard.
  const [gate, setGate] = useState<'loading' | 'setup' | 'select' | 'ready'>('loading');
  const [activeName, setActiveName] = useState('');
  const [isWatchOnly, setIsWatchOnly] = useState(false);

  useEffect(() => {
    let cancelled = false;
    listWallets()
      .then((res) => {
        if (cancelled) return;
        setActiveName(res.active);
        setIsWatchOnly(!!res.wallets.find((w) => w.active)?.isWatchOnly);
        if (res.wallets.length === 0) {
          setGate('setup');
        } else if (!res.active) {
          setGate('select');
        } else {
          setGate('ready');
        }
      })
      .catch((err) => {
        console.debug('listWallets failed in WalletLayout:', err);
        if (!cancelled) setGate('ready');
      });
    return () => {
      cancelled = true;
    };
  }, []);

  if (gate === 'loading') {
    return (
      <div className="flex items-center justify-center min-h-[60vh]">
        <Spinner className="inline-block h-12 w-12" />
      </div>
    );
  }

  if (gate === 'setup') {
    return <WalletSetup />;
  }

  if (gate === 'select') {
    return <WalletSelection />;
  }

  return (
    <div className="flex flex-col md:flex-row gap-4 md:gap-6">
      <aside className="md:w-56 shrink-0">
        {activeName && (
          <div className="mb-3 px-3 py-2 rounded-lg bg-muted/20 border border-border/50">
            <div className="text-xs text-muted-foreground">Active wallet</div>
            <div className="font-semibold truncate">{activeName}</div>
          </div>
        )}
        {/* Access keys a-k belong to the item, not its position, so the
            watch-only items dropping out leaves a gap rather than
            renumbering everything below them. */}
        <nav className="flex md:flex-col gap-1 overflow-x-auto overflow-y-hidden md:overflow-visible -mx-3 px-3 md:mx-0 md:px-0 pb-1 md:pb-0">
          <NavLink to="/wallet" end accessKey="a" title="Overview (access key a)" className={navItemClass}>
            <LayoutDashboard className="h-4 w-4" />
            <span>Overview</span>
          </NavLink>
          <NavLink to="/wallet/transactions" accessKey="b" title="On-Chain Transactions (access key b)" className={navItemClass}>
            <ArrowLeftRight className="h-4 w-4" />
            <span>On-Chain Transactions</span>
          </NavLink>
          {!isWatchOnly && (
            <NavLink to="/wallet/privacy" accessKey="c" title="Privacy (access key c)" className={navItemClass}>
              <ShieldCheck className="h-4 w-4" />
              <span>Privacy</span>
            </NavLink>
          )}
          <NavLink to="/wallet/staking" accessKey="d" title="Staking (access key d)" className={navItemClass}>
            <Ticket className="h-4 w-4" />
            <span>Staking</span>
          </NavLink>
          <NavLink to="/wallet/governance" accessKey="e" title="Governance (access key e)" className={navItemClass}>
            <Vote className="h-4 w-4" />
            <span>Governance</span>
          </NavLink>
          {!isWatchOnly && (
            <NavLink to="/wallet/lightning" accessKey="f" title="Lightning (access key f)" className={navItemClass}>
              <Zap className="h-4 w-4" />
              <span>Lightning</span>
            </NavLink>
          )}
          <NavLink to="/wallet/accounts" accessKey="g" title="Accounts (access key g)" className={navItemClass}>
            <Users className="h-4 w-4" />
            <span>Accounts</span>
          </NavLink>
          {!isWatchOnly && (
            <NavLink to="/wallet/shared" accessKey="h" title="Shared Wallets (access key h)" className={navItemClass}>
              <UsersRound className="h-4 w-4" />
              <span>Shared Wallets</span>
              <SharedWalletsBadge />
            </NavLink>
          )}
          <NavLink to="/wallet/timestamp" accessKey="i" title="Timestamp (access key i)" className={navItemClass}>
            <FileClock className="h-4 w-4" />
            <span>Timestamp</span>
          </NavLink>
          <NavLink to="/wallet/settings" accessKey="j" title="Settings (access key j)" className={navItemClass}>
            <Settings className="h-4 w-4" />
            <span>Settings</span>
          </NavLink>
          <NavLink to="/wallet/select" accessKey="k" title="Switch Wallet (access key k)" className={navItemClass}>
            <Wallet className="h-4 w-4" />
            <span>Switch Wallet</span>
          </NavLink>
        </nav>
      </aside>
      <div className="flex-1 min-w-0">
        <Outlet />
      </div>
    </div>
  );
};
