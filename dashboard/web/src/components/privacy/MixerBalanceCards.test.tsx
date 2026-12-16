// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, expect, it } from 'vitest';
import type { AccountInfo } from '../../services/api';
import { MixerBalanceCards } from './MixerBalanceCards';

afterEach(cleanup);

const acct = (over: Partial<AccountInfo>): AccountInfo => ({
  accountName: 'x',
  accountNumber: 1,
  totalBalance: 0,
  spendableBalance: 0,
  immatureBalance: 0,
  unconfirmedBalance: 0,
  lockedByTickets: 0,
  votingAuthority: 0,
  immatureCoinbaseRewards: 0,
  immatureStakeGeneration: 0,
  accountEncrypted: true,
  accountUnlocked: false,
  ...over,
});

const unmixed = acct({ accountName: 'unmixed', totalBalance: 12, spendableBalance: 10.5, unconfirmedBalance: 1.5 });
const mixed = acct({ accountName: 'mixed', totalBalance: 30.25, spendableBalance: 20, lockedByTickets: 10, immatureBalance: 0.25 });

it('shows the spendable balance, not the total, on both cards', () => {
  render(<MixerBalanceCards unmixed={unmixed} mixed={mixed} running={false} />);
  const u = screen.getByTestId('balance-unmixed').textContent ?? '';
  const m = screen.getByTestId('balance-mixed').textContent ?? '';
  expect(u).toContain('10.50000000 DCR');
  expect(u).not.toContain('12.00000000');
  expect(m).toContain('20.00000000 DCR');
  expect(m).not.toContain('30.25000000');
});

it('lists only the non-zero parts held outside the spendable balance', () => {
  render(<MixerBalanceCards unmixed={unmixed} mixed={mixed} running />);
  const u = screen.getByTestId('balance-unmixed').textContent ?? '';
  const m = screen.getByTestId('balance-mixed').textContent ?? '';
  expect(u).toContain('Plus 1.5 DCR unconfirmed');
  expect(u).not.toContain('immature');
  expect(u).not.toContain('locked by tickets');
  expect(m).toContain('Plus 0.25 DCR immature, 10 DCR locked by tickets');
  expect(m).not.toContain('unconfirmed');
});

it('shows zero and no breakdown for a missing account', () => {
  render(<MixerBalanceCards running={false} />);
  const u = screen.getByTestId('balance-unmixed').textContent ?? '';
  expect(u).toContain('0.00000000 DCR');
  expect(u).not.toContain('Plus');
});
