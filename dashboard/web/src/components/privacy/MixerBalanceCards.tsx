// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { ChevronRight, Coins, Shuffle, type LucideIcon } from 'lucide-react';
import type { AccountInfo } from '../../services/api';
import { BigAmount } from '../common/BigAmount';
import { fmtDcrTrim } from './format';

interface Props {
  unmixed?: AccountInfo;
  mixed?: AccountInfo;
  running: boolean;
}

// breakdown lists the non-zero parts held outside the spendable balance.
export const breakdown = (a?: AccountInfo): string[] => {
  if (!a) return [];
  const parts: [number, string][] = [
    [a.unconfirmedBalance, 'unconfirmed'],
    [a.immatureBalance, 'immature'],
    [a.lockedByTickets, 'locked by tickets'],
  ];
  return parts.filter(([v]) => v > 0).map(([v, label]) => `${fmtDcrTrim(v)} DCR ${label}`);
};

interface CardProps {
  testId: string;
  title: string;
  hint: string;
  icon: LucideIcon;
  account?: AccountInfo;
  accent: boolean;
}

const BalanceCard = ({ testId, title, hint, icon: Icon, account, accent }: CardProps) => {
  const parts = breakdown(account);
  return (
    <div
      data-testid={testId}
      className={`p-5 rounded-xl bg-gradient-card border ${accent ? 'border-primary/30' : 'border-border/50'}`}
    >
      <div className="flex items-center justify-between gap-2 mb-2">
        <div className="flex items-center gap-2 text-sm text-muted-foreground">
          <Icon className={`h-4 w-4 ${accent ? 'text-primary' : 'text-warning'}`} aria-hidden="true" />
          <span className="font-medium text-foreground">{title}</span>
          <span>{hint}</span>
        </div>
        <span className="text-[11px] uppercase tracking-wide text-muted-foreground">Spendable</span>
      </div>
      <p className={`text-4xl font-bold tabular-nums ${accent ? 'text-primary' : 'text-foreground'}`}>
        <BigAmount amount={account?.spendableBalance ?? 0} extraClassName="text-xl opacity-60" />
        <span className="text-2xl"> DCR</span>
      </p>
      <p className="mt-1 text-xs text-muted-foreground min-h-[1rem]">
        {parts.length > 0 ? `Plus ${parts.join(', ')}` : '\u00a0'}
      </p>
    </div>
  );
};

export const MixerBalanceCards = ({ unmixed, mixed, running }: Props) => (
  <div className="grid grid-cols-1 md:grid-cols-[1fr_auto_1fr] gap-2 md:gap-3 items-center">
    <BalanceCard testId="balance-unmixed" title="Unmixed" hint="source" icon={Coins} account={unmixed} accent={false} />
    <div
      className={`flex items-center justify-center rotate-90 md:rotate-0 -space-x-3 py-1 md:px-2 ${
        running ? 'text-success' : 'text-muted-foreground'
      }`}
      aria-hidden="true"
    >
      {['', '[animation-delay:200ms]', '[animation-delay:400ms]'].map((delay) => (
        <ChevronRight
          key={delay}
          className={`h-6 w-6 ${running ? `motion-safe:animate-pulse ${delay}` : 'opacity-40'}`}
        />
      ))}
    </div>
    <BalanceCard testId="balance-mixed" title="Mixed" hint="private" icon={Shuffle} account={mixed} accent />
  </div>
);
