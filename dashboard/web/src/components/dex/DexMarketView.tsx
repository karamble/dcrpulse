// Copyright (c) 2015-2025 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { memo, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { FlaskConical, Hourglass, ShieldAlert } from 'lucide-react';
import {
  dexAssetForId,
  getDexAssetCatalog,
  getDexConfig,
  getDexMyOrders,
  orderHasActiveMatches,
  type DexAccountStatus,
  type DexAsset,
  type DexConfig,
  type DexMarket,
  type DexOrder,
} from '../../services/dcrdexApi';
import { useDexFeed, statsFromCandles, spotToStats, type MarketStats, type MarketSpot } from './useDexFeed';
import { useDexConn, useDexRefreshOnNotes, useDexSpots, useMMBotRun, useSeedDexSpots } from './DexLiveProvider';
import { startVisiblePoll } from '../../hooks/useVisiblePoll';
import { loadDexConfigCache, saveDexConfigCache } from './dexConfigCache';
import { DexMMRunningCard } from './DexMMRunningCard';
import { DexStatsBar } from './DexStatsBar';
import { DexMarketsPanel as DexMarketsPanelBase } from './DexMarketsPanel';
import { DexChartPanel as DexChartPanelBase } from './DexChartPanel';
import { DexOrderBook } from './DexOrderBook';
import { DexOrdersPanel as DexOrdersPanelBase } from './DexOrdersPanel';
import { DexUserOrdersPanel as DexUserOrdersPanelBase } from './DexUserOrdersPanel';
import { DexOrderForm as DexOrderFormBase } from './DexOrderForm';
import { useDexCancel } from './DexCancelOrder';
import { useDexAccount } from './useDexAccount';
import { mockMarkets, mockBook, mockStats, mockCandles, mockOrders } from './dexMockData';
import { apiError } from '../../utils/apiError';
import { Alert } from '../common/Alert';
import { Spinner } from '../common/Spinner';

const HOST = 'dex.decred.org:7232';
const EMPTY_BOOK = { buys: [], sells: [], recentMatches: [] };

// Memoized at the consumer: DexMarketView re-renders on every coalesced book
// frame, but these panels' props are stable across book ticks (candles, orders,
// markets, and the now-stable callbacks), so React.memo skips reconciling them.
// DexOrderBook is intentionally left unmemoized - it is the panel that should
// update with the book.
const DexMarketsPanel = memo(DexMarketsPanelBase);
const DexChartPanel = memo(DexChartPanelBase);
const DexOrdersPanel = memo(DexOrdersPanelBase);
const DexUserOrdersPanel = memo(DexUserOrdersPanelBase);
const DexOrderForm = memo(DexOrderFormBase);

// Default to the DCR/BTC market (asset ids 42/0), falling back to the first
// market the server lists.
const defaultMarket = (ms: DexMarket[] | undefined) =>
  ms?.find((m) => m.baseID === 42 && m.quoteID === 0) || ms?.[0] || null;

// DexRegistrationGate replaces the order form while the account is not active
// (effective tier below 1), showing the bond confirmation progress. It mirrors
// the dcrdex web client, which only enables order entry once a bond is confirmed.
const DexRegistrationGate = ({ status }: { status: DexAccountStatus }) => {
  const confirming = status.state === 'confirming';
  const confs = status.pendingConfs ?? 0;
  return (
    <div className="flex h-full min-h-[220px] flex-col items-center justify-center gap-3 p-6 text-center">
      {confirming ? <Hourglass className="h-7 w-7 text-warning" /> : <ShieldAlert className="h-7 w-7 text-warning" />}
      <div className="text-sm font-semibold text-foreground">{confirming ? 'Bond confirming' : 'Account not active'}</div>
      {confirming ? (
        <p className="max-w-[16rem] text-xs text-muted-foreground">
          Waiting for your fidelity bond to confirm
          {status.requiredConfs ? ` (${Math.min(confs, status.requiredConfs)}/${status.requiredConfs} confirmations)` : ` (${confs} confirmations)`}
          . Trading unlocks automatically once it is confirmed.
        </p>
      ) : (
        <p className="max-w-[16rem] text-xs text-muted-foreground">
          Post a fidelity bond from the Account tab to reach trading tier 1 and start trading.
        </p>
      )}
    </div>
  );
};

// DexMarketView is the trading terminal: a market stats bar, a markets sidebar,
// a price chart, a live order book (with depth visualization) and recent
// trades, an order-entry form, and an open-orders panel. In preview mode it
// renders sample data (no server) so the UI can be developed without a
// reachable DEX server; the live candle and 24h-stats feeds are not wired yet.
export const DexMarketView = ({ preview = false }: { preview?: boolean }) => {
  // The last good market list is cached per host so the view renders even
  // while the DEX server can not be connected; the live fetch refreshes it.
  const cachedRef = useRef(preview ? null : loadDexConfigCache(HOST));
  const cached = cachedRef.current;
  const [markets, setMarkets] = useState<DexMarket[]>(preview ? mockMarkets : cached?.markets ?? []);
  const [sel, setSel] = useState<DexMarket | null>(preview ? mockMarkets[0] : defaultMarket(cached?.markets));
  const [loadErr, setLoadErr] = useState<string | null>(null);
  const [liveOrders, setLiveOrders] = useState<DexOrder[]>([]);
  const [catalog, setCatalog] = useState<DexAsset[]>([]);
  const [durs, setDurs] = useState<string[]>(cached?.candleDurs ?? []);
  const [dur, setDur] = useState(
    cached?.candleDurs?.length && !cached.candleDurs.includes('1h') ? cached.candleDurs[0] : '1h',
  );
  // Clicking a book level prefills the order form; seq lets a repeat click on
  // the same level re-apply.
  const pickSeq = useRef(0);
  const [pick, setPick] = useState<{ rate: number; qty: number; sell: boolean; seq: number } | null>(null);
  const onPick = (p: { rate: number; qty: number; sell: boolean }) => setPick({ ...p, seq: ++pickSeq.current });
  const seedSpots = useSeedDexSpots();
  const conn = useDexConn(HOST);
  // Account tier/bonds gate the order form: trading is unlocked only once the
  // account is active (effective tier >= 1), mirroring the dcrdex web client.
  const { acct: dexAcct, status: acctStatus } = useDexAccount(HOST);
  const marketsRef = useRef(markets);
  marketsRef.current = markets;

  const fetchConfig = useCallback(() => {
    getDexConfig(HOST)
      .then((c: DexConfig) => {
        if (!c.markets?.length) return;
        setMarkets(c.markets);
        setSel((prev) => prev || defaultMarket(c.markets));
        if (c.candleDurs?.length) {
          setDurs(c.candleDurs);
          setDur((d) => (c.candleDurs.includes(d) ? d : c.candleDurs[0]));
        }
        // Seed the shared spots map so the markets list shows last/24h for every
        // market immediately, before the first live `spots` update arrives.
        const snap: Record<string, MarketSpot> = {};
        c.markets.forEach((m) => {
          if (m.spot) snap[`${m.baseID}-${m.quoteID}`] = { ...m.spot, baseID: m.baseID, quoteID: m.quoteID };
        });
        seedSpots(snap);
        saveDexConfigCache(HOST, { markets: c.markets, candleDurs: c.candleDurs ?? [] });
        setLoadErr(null);
      })
      .catch((e: any) => {
        // With a cached market list on screen the failure is already conveyed
        // by the server banner; the error screen is for the nothing-to-render
        // case only.
        if (marketsRef.current.length) return;
        setLoadErr(apiError(e, 'Failed to load markets'));
      });
  }, [seedSpots]);

  useEffect(() => {
    if (preview) return;
    fetchConfig();
  }, [preview, fetchConfig]);

  useEffect(() => {
    if (preview) return;
    let alive = true;
    getDexAssetCatalog()
      .then((c) => {
        if (alive) setCatalog(c);
      })
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, [preview]);

  // Refetch when the server connection comes back so a view opened while the
  // server was down picks up the live market list without a reload.
  const prevConnStatus = useRef<number | null>(null);
  useEffect(() => {
    const status = conn?.status ?? null;
    const prev = prevConnStatus.current;
    prevConnStatus.current = status;
    if (!preview && status === 1 && prev !== null && prev !== 1) fetchConfig();
  }, [conn?.status, preview, fetchConfig]);

  const refreshOrders = useCallback(() => {
    if (preview) return;
    getDexMyOrders(HOST)
      .then(setLiveOrders)
      .catch(() => {});
  }, [preview]);
  // Poll fast while any order is still settling so the panels' swap-status bars
  // and statuses advance on their own; fall back to a slow idle backstop when
  // nothing is active. Live order/match notes still trigger an immediate refresh.
  const settling = !preview && liveOrders.some(orderHasActiveMatches);
  useEffect(() => {
    if (preview) return;
    return startVisiblePoll(refreshOrders, settling ? 10000 : 60000);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [preview, settling]);
  // A running bot places/cancels orders each epoch (epochreport) and on
  // start/stop (runstats); those drive the open-orders panels too now that MM
  // notes reach listeners.
  useDexRefreshOnNotes(['order', 'match', 'epochreport', 'runstats'], refreshOrders);

  // dcrdex-style cancel: a confirmation modal gated on isCancellable, shared by
  // the per-market and all-markets order panels. Refetches orders on success.
  const { requestCancel, modal: cancelModal } = useDexCancel(refreshOrders);

  const marketRef = sel
    ? { host: HOST, base: sel.baseID, quote: sel.quoteID, baseConvFactor: sel.baseConvFactor, quoteConvFactor: sel.quoteConvFactor }
    : null;
  const live = useDexFeed(preview ? null : marketRef, dur);
  const chartDurs = useMemo(() => (preview ? ['1h', '24h'] : durs.length ? durs : ['1h']), [preview, durs]);

  const book = preview ? (sel ? mockBook(sel) : EMPTY_BOOK) : live.book;
  // Best opposing book levels (conventional price) let the order form estimate a
  // market order's spend/receive: a market buy lifts the best ask, a market sell
  // hits the best bid.
  const bestBid = book.buys[0]?.rate;
  const bestAsk = book.sells[0]?.rate;
  // The connection dot reflects the real DEX server state (connected and
  // authenticated) from the live conn/dex_auth feed; until the first such note
  // arrives, fall back to the order-book relay socket's health.
  const connected = preview ? true : conn ? conn.status === 1 && conn.authed : live.connected;
  const previewCandles = useMemo(() => (preview && sel ? mockCandles(sel) : []), [preview, sel]);
  const candles = preview ? previewCandles : live.candles;
  const liveStats = useMemo(() => statsFromCandles(live.candles), [live.candles]);
  const orders = preview ? mockOrders : liveOrders;
  // 8-hex token prefixes (a book token is the order id's first 4 bytes) of the
  // user's own active orders on the selected market, so the order book can mark
  // the price levels where the user has an order.
  const mineTokens = useMemo(() => {
    const s = new Set<string>();
    if (!sel) return s;
    for (const o of orders) {
      if (o.baseID !== sel.baseID || o.quoteID !== sel.quoteID) continue;
      if (o.status !== 'booked' && o.status !== 'epoch') continue;
      s.add(o.id.slice(0, 8));
    }
    return s;
  }, [orders, sel]);
  const spots = useDexSpots();
  // Selected market keeps its richer candle-derived stats (live with
  // candle_update); other rows use the streamed spot feed, falling back to the
  // spot for the selected market before its candles load. Memoized so an
  // order-book tick (which changes neither spots nor liveStats) does not
  // re-render the memoized markets list.
  const statsFor = useCallback(
    (m: DexMarket): MarketStats | null => {
      if (preview) return mockStats(m);
      const s = spots[`${m.baseID}-${m.quoteID}`];
      const spot = s ? spotToStats(s, m) : null;
      const isSel = !!sel && m.baseID === sel.baseID && m.quoteID === sel.quoteID;
      return isSel ? liveStats ?? spot : spot;
    },
    [preview, sel, spots, liveStats],
  );

  // When a market-maker bot is running on the selected market, manual trading is
  // blocked (mirrors bisonw): the order form is replaced by a running-bot card.
  const botRun = useMMBotRun(HOST, sel?.baseID ?? -1, sel?.quoteID ?? -1);
  const botRunning = !preview && !!botRun?.running;
  // Gate the order form while the account is not yet active (bond confirming or
  // no bond), but only when the tier is positively known - a transient account
  // fetch failure leaves it ungated (the daemon still rejects untradable orders).
  const tradeGated = !preview && !!dexAcct && dexAcct.effectiveTier < 1;
  // After a bot stops no more MM notes fire while its cancellations settle over
  // the next epoch(s), so refresh the orders a few times across that window to
  // drain them promptly (a start, which cancels pre-existing orders, too).
  const wasBotRunning = useRef(false);
  useEffect(() => {
    const was = wasBotRunning.current;
    wasBotRunning.current = botRunning;
    if (preview || was === botRunning) return;
    const timers = [0, 4000, 10000, 20000, 35000, 55000].map((d) => window.setTimeout(refreshOrders, d));
    return () => timers.forEach((t) => window.clearTimeout(t));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [botRunning, preview]);
  // Resolve an asset id to its ticker and conversion factor for the running-bot
  // card's problem messages, inventory, and order report.
  const assetOf = useMemo(() => {
    const m: Record<number, { symbol: string; convFactor: number }> = {};
    for (const mk of markets) {
      m[mk.baseID] = { symbol: mk.base.toUpperCase(), convFactor: mk.baseConvFactor };
      m[mk.quoteID] = { symbol: mk.quote.toUpperCase(), convFactor: mk.quoteConvFactor };
    }
    return (id: number) => {
      const cat = dexAssetForId(catalog, id);
      if (cat) {
        return { symbol: cat.symbol.toUpperCase(), convFactor: cat.conversionFactor };
      }
      return m[id] ?? { symbol: `#${id}`, convFactor: 1e8 };
    };
  }, [markets, catalog]);
  // Below lg the four trading panes don't fit side by side; a segmented control
  // shows one at a time. The lg grid is unchanged.
  const [mobilePane, setMobilePane] = useState<'markets' | 'chart' | 'book' | 'trade'>('chart');

  if (!sel) {
    // No market list at all (nothing cached yet). While the server is not
    // connected the config fetch cannot succeed, so show a quiet note rather
    // than an endless spinner; the spinner is for the connected loading case.
    if (!preview && conn && conn.status !== 1) {
      return (
        <div className="min-h-[40vh] flex items-center justify-center px-4">
          <span className="text-sm text-muted-foreground text-center">
            Market data loads once the DEX server is connected.
          </span>
        </div>
      );
    }
    if (loadErr) {
      return (
        <div className="px-4">
          <Alert tone="error" size="lg" className="break-words">{loadErr}</Alert>
        </div>
      );
    }
    return (
      <div className="min-h-[40vh] flex items-center justify-center">
        <Spinner className="h-8 w-8" />
      </div>
    );
  }

  return (
    <div className="px-3 lg:px-4 space-y-3">
      {preview && (
        <Alert tone="warning" size="sm" icon={FlaskConical}>
          Preview mode - sample data, not connected to a DEX server. Orders are disabled.
        </Alert>
      )}

      <DexStatsBar market={sel} stats={statsFor(sel)} connected={connected} preview={preview} />
      {!preview && live.error && <div className="text-xs text-warning px-1">{live.error}</div>}

      <div className="lg:hidden grid grid-cols-4 gap-1 rounded-lg bg-muted/20 p-1 text-xs">
        {([['markets', 'Markets'], ['chart', 'Chart'], ['book', 'Order book'], ['trade', 'Trade']] as const).map(
          ([id, label]) => (
            <button
              key={id}
              type="button"
              onClick={() => setMobilePane(id)}
              className={`py-1.5 rounded-md font-medium transition-colors ${
                mobilePane === id ? 'bg-primary/20 text-primary' : 'text-muted-foreground hover:text-foreground'
              }`}
            >
              {label}
            </button>
          ),
        )}
      </div>

      <div className="grid grid-cols-1 gap-px rounded-xl overflow-hidden border border-border/60 bg-border/60 lg:grid-cols-[340px_1fr_340px]">
        {/* Left sidebar markets: sized to its rows so the trade card sits
            directly beneath it without a fixed gap. */}
        <section className={`bg-card min-h-0 min-w-0 h-[70vh] lg:h-auto lg:block lg:col-start-1 lg:row-start-1 ${mobilePane === 'markets' ? '' : 'hidden'}`}>
          <DexMarketsPanel markets={markets} selected={sel} onSelect={setSel} statsFor={statsFor} />
        </section>

        {/* Trade card: under the markets list in the left column, in full view
            without scrolling. */}
        <section className={`bg-card min-h-0 min-w-0 h-[70vh] overflow-y-auto lg:h-auto lg:overflow-visible lg:block lg:col-start-1 lg:row-start-2 ${mobilePane === 'trade' ? '' : 'hidden'}`}>
          {botRunning && botRun ? (
            <DexMMRunningCard bot={botRun} market={sel} assetOf={assetOf} />
          ) : tradeGated ? (
            <DexRegistrationGate status={acctStatus} />
          ) : (
            <DexOrderForm host={HOST} market={sel} preview={preview} pick={pick} bestBid={bestBid} bestAsk={bestAsk} onPlaced={refreshOrders} />
          )}
        </section>

        <section className={`bg-card min-h-0 min-w-0 h-[70vh] lg:h-auto lg:block lg:col-start-2 lg:row-start-1 lg:row-span-2 ${mobilePane === 'chart' ? '' : 'hidden'}`}>
          <DexChartPanel market={sel} candles={candles} durs={chartDurs} dur={dur} onDur={setDur} />
        </section>

        {/* Right sidebar order book: spans the left column's markets + trade
            card rows so plenty of levels show and the Trades tab's match
            history scrolls inside it rather than stretching the page. */}
        <section className={`bg-card min-h-0 min-w-0 h-[70vh] lg:h-auto lg:block lg:col-start-3 lg:row-start-1 lg:row-span-2 ${mobilePane === 'book' ? '' : 'hidden'}`}>
          <DexOrderBook market={sel} book={book} mineTokens={mineTokens} onPick={botRunning ? undefined : onPick} />
        </section>

        <section className="bg-card min-h-0 min-w-0 overflow-auto lg:col-start-1 lg:col-span-3 lg:row-start-3">
          <DexUserOrdersPanel orders={orders} market={sel} preview={preview} onCancel={requestCancel} />
        </section>

        <section className="bg-card min-h-0 min-w-0 overflow-hidden h-[340px] lg:h-[340px] lg:col-start-1 lg:col-span-3 lg:row-start-4">
          <DexOrdersPanel orders={orders} markets={markets} preview={preview} onCancel={requestCancel} />
        </section>
      </div>

      {cancelModal}
    </div>
  );
};
