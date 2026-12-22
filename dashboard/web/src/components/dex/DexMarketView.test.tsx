import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { DexAsset, DexConfig, MMBotStatus } from '../../services/dcrdexApi';

const dcrUsdcPolygonMarket = {
  name: 'dcr_usdc.polygon',
  base: 'dcr',
  quote: 'usdc.polygon',
  baseID: 42,
  quoteID: 966001,
  lotSize: 1_000_000_000,
  rateStep: 100,
  epochLen: 10_000,
  baseConvFactor: 1e8,
  quoteConvFactor: 1e6,
};

const catalogFixture: DexAsset[] = [
  {
    id: 42,
    symbol: 'dcr',
    name: 'Decred',
    isAccountBased: false,
    unitInfo: { atomicUnit: 'atoms', conventionalUnit: 'DCR', conversionFactor: 1e8 },
    availableWallets: [],
  },
  {
    id: 966,
    symbol: 'polygon',
    name: 'Polygon',
    isAccountBased: true,
    unitInfo: { atomicUnit: 'gwei', conventionalUnit: 'POLYGON', conversionFactor: 1e9 },
    availableWallets: [],
    tokens: [
      {
        id: 966001,
        symbol: 'usdc.polygon',
        name: 'USDC (Polygon)',
        parentID: 966,
        unitInfo: { atomicUnit: 'uusdc', conventionalUnit: 'USDC.POLYGON', conversionFactor: 1e6 },
        definition: {} as any,
      },
    ],
  },
];

const runningBot = {
  running: true,
  config: {
    host: 'dex.decred.org:7232',
    baseID: 42,
    quoteID: 966001,
    cexName: '',
    disabled: false,
  } as any,
  latestEpoch: null,
  cexProblems: null,
  runStats: {
    startTime: Math.floor(Date.now() / 1000) - 60,
    completedMatches: 0,
    tradedUSD: 0,
    pendingDeposits: 0,
    pendingWithdrawals: 0,
    profitLoss: { profit: 0, profitRatio: 0 } as any,
    dexBalances: {
      966: { available: 1_000_000_000, locked: 0, pending: 0, reserved: 0 },
    },
    cexBalances: {},
  } as any,
} as unknown as MMBotStatus;

vi.mock('../../services/dcrdexApi', async (importOriginal) => {
  const mod = await importOriginal<typeof import('../../services/dcrdexApi')>();
  return {
    ...mod,
    getDexConfig: vi.fn(
      async (): Promise<DexConfig> => ({
        host: 'dex.decred.org:7232',
        connectionStatus: 1,
        registered: true,
        bondExpiryDays: 60,
        bondConfs: 2,
        bondPerTierAtoms: 200_000_000,
        bondPerTierDcr: 2,
        bondAssets: [],
        marketCount: 1,
        markets: [dcrUsdcPolygonMarket as any],
        candleDurs: ['1h'],
      }),
    ),
    getDexMyOrders: vi.fn(async () => []),
    getDexAssetCatalog: vi.fn(async () => catalogFixture),
    getMMAvailableBalances: vi.fn(async () => ({ dexBalances: { 966: 5_000_000_000 }, cexBalances: {} })),
    updateRunningMMBotInventory: vi.fn(async () => {}),
  };
});

const h = vi.hoisted(() => {
  const noop = () => {};
  const connConnected = { status: 1 };
  const emptySpots = {};
  const emptyBook = { buys: [], sells: [], recentMatches: [] };
  const emptyCandles: any[] = [];
  const liveFeed = {
    book: emptyBook,
    candles: emptyCandles,
    connected: true,
    error: null,
  };
  const activeAcct = { acct: { effectiveTier: 1 }, status: { state: 'active' } };
  const cancelStub = { requestCancel: noop, modal: null };
  return { noop, connConnected, emptySpots, liveFeed, activeAcct, cancelStub };
});

vi.mock('./DexLiveProvider', () => ({
  useDexConn: () => h.connConnected,
  useDexRefreshOnNotes: h.noop,
  useDexSpots: () => h.emptySpots,
  useSeedDexSpots: () => h.noop,
  useMMBotRun: () => runningBot,
  useMMRefresh: () => h.noop,
}));

vi.mock('./useDexFeed', () => ({
  useDexFeed: () => h.liveFeed,
  statsFromCandles: () => null,
  spotToStats: () => null,
}));

vi.mock('./useDexAccount', () => ({
  useDexAccount: () => h.activeAcct,
}));

vi.mock('./DexCancelOrder', () => ({
  useDexCancel: () => h.cancelStub,
}));

vi.mock('./dexConfigCache', () => ({
  loadDexConfigCache: () => null,
  saveDexConfigCache: () => {},
}));

vi.mock('./DexStatsBar', () => ({ DexStatsBar: () => <div /> }));
vi.mock('./DexMarketsPanel', () => ({ DexMarketsPanel: () => <div /> }));
vi.mock('./DexChartPanel', () => ({ DexChartPanel: () => <div /> }));
vi.mock('./DexOrderBook', () => ({ DexOrderBook: () => <div /> }));
vi.mock('./DexOrdersPanel', () => ({ DexOrdersPanel: () => <div /> }));
vi.mock('./DexUserOrdersPanel', () => ({ DexUserOrdersPanel: () => <div /> }));
vi.mock('./DexOrderForm', () => ({ DexOrderForm: () => <div /> }));

import { DexMarketView } from './DexMarketView';
import { updateRunningMMBotInventory } from '../../services/dcrdexApi';

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe('DexMarketView running-bot parent fee asset scaling', () => {
  it('resolves non-market 9-decimal parent fee assets from the asset catalog instead of 1e8 fallback', async () => {
    render(<DexMarketView />);

    expect(await screen.findByText('POLYGON')).toBeTruthy();
    expect(screen.queryByText('#966')).toBeNull();

    fireEvent.click(screen.getByRole('button', { name: /Adjust/i }));
    const deltaInput = (await screen.findByPlaceholderText('0')) as HTMLInputElement;
    fireEvent.change(deltaInput, { target: { value: '1' } });
    fireEvent.click(screen.getByRole('button', { name: 'Apply' }));

    await waitFor(() => expect(updateRunningMMBotInventory).toHaveBeenCalled());
    expect(updateRunningMMBotInventory).toHaveBeenCalledWith(
      'dex.decred.org:7232',
      42,
      966001,
      { 966: 1_000_000_000 },
      {},
    );
  });
});
