// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { DexAccount, DexConfig } from '../../services/dcrdexApi';

const state = vi.hoisted(() => ({ conn: null as { status: number } | null }));

vi.mock('../../services/dcrdexApi', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../services/dcrdexApi')>()),
  getDexAccount: vi.fn(),
  getDexConfig: vi.fn(),
  discoverDexAccount: vi.fn(async () => ({ paid: false })),
  getDexWallets: vi.fn(async () => []),
  getDexAssetCatalog: vi.fn(async () => []),
  getDexBondsFeeBuffer: vi.fn(async () => 0),
  getDexExchanges: vi.fn(async () => ({})),
}));
vi.mock('./DexLiveProvider', () => ({
  useDexConn: () => state.conn,
  useDexRefreshOnNotes: () => {},
}));
vi.mock('./useDexBondPost', () => ({
  useDexBondPost: () => ({ phase: 'idle', error: null, submit: vi.fn() }),
}));

import * as dexApi from '../../services/dcrdexApi';
import { DexAccountPanel } from './DexAccountPanel';
import { DexRegister } from './DexRegister';

const host = 'dex.example.org:7232';
const dcrBond = { symbol: 'DCR', assetID: 42, confs: 2, amtAtoms: 200_000_000, amt: 2 };

const account = (over: Partial<DexAccount>): DexAccount => ({
  host, acctID: 'ab'.repeat(32), registered: true, connectionStatus: 1, viewOnly: false, disabled: false,
  targetTier: 1, effectiveTier: 1, bondedTier: 1, penalties: 0, score: 0, penaltyThreshold: 20, maxScore: 60,
  bondAssetID: 42, bondAssetSymbol: 'DCR', bondExpiryDays: 30, bondPerTierAtoms: 200_000_000, bondPerTierConv: 2,
  maxBondedDcr: 0, penaltyComps: 0, bondsPendingRefund: 0, bondAssets: [dcrBond], autoRenew: true, pendingBonds: [],
  ...over,
});

const config = (connectionStatus: number): DexConfig => ({
  host, connectionStatus, registered: false, bondExpiryDays: 30, bondConfs: 2, bondPerTierAtoms: 200_000_000,
  bondPerTierDcr: 2, bondAssets: [dcrBond], marketCount: 0, markets: [], candleDurs: [],
});

beforeEach(() => {
  state.conn = null;
});
afterEach(cleanup);

describe('DEX status badges', () => {
  it('name an active account on a connected server', async () => {
    vi.mocked(dexApi.getDexAccount).mockResolvedValue(account({}));
    render(<DexAccountPanel host={host} />);
    const active = await screen.findByText('Active');
    expect(active.className).toContain('bg-success/10 text-success');
    expect(active.className).toContain('px-2.5 py-1 text-xs');
    expect(screen.getByText('Connected').className).toContain('text-success');
  });

  it('name an account without a bond, on a server still connecting', async () => {
    state.conn = { status: 0 };
    vi.mocked(dexApi.getDexAccount).mockResolvedValue(account({ effectiveTier: 0, bondedTier: 0 }));
    render(<DexAccountPanel host={host} />);
    expect((await screen.findByText('Inactive')).className).toContain('text-muted-foreground');
    expect(screen.getByText('Connecting').className).toContain('bg-warning/10 text-warning');
  });

  it('name the connection on the registration page', async () => {
    vi.mocked(dexApi.getDexConfig).mockResolvedValue(config(1));
    render(<DexRegister host={host} onRegistered={() => {}} />);
    const badge = await screen.findByText('Connected');
    expect(badge.className).toContain('bg-success/10 text-success');
    expect(badge.className).toContain('px-2.5 py-1 text-xs');
  });
});
