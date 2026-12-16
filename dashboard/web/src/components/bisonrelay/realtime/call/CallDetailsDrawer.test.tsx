import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { CallDetailsDrawer, type CallStats } from './CallDetailsDrawer';
import { getBisonrelayRates } from '../../../../services/bisonrelayApi';

vi.mock('../../../../services/bisonrelayApi', () => ({ getBisonrelayRates: vi.fn() }));

const rate = (dcrUsd: number) =>
  vi.mocked(getBisonrelayRates).mockResolvedValue({ dcr_usd: dcrUsd } as Awaited<ReturnType<typeof getBisonrelayRates>>);

beforeEach(() => rate(0));
afterEach(() => { cleanup(); vi.clearAllMocks(); });

const stats = (over: Partial<CallStats> = {}): CallStats => ({
  packetsSent: 0, packetsInbound: 0, livePeers: 1, allowanceRefreshes: 0, allowanceAddedBytes: 0,
  lastRefreshAt: null, rttMs: null, paidMatoms: 0, ...over,
});

const drawer = (over: Partial<CallStats> = {}) =>
  render(<CallDetailsDrawer rv="aa" session={null} connection="Connected" stats={stats(over)} />);

describe('CallDetailsDrawer payments', () => {
  it('shows what the call cost in DCR, to the milliatom', () => {
    drawer({ paidMatoms: 98400 });
    expect(screen.getByText('0.000000984 DCR')).toBeTruthy();
  });

  it('adds the dollar value with two significant digits for a fraction of a cent', async () => {
    rate(8.5);
    drawer({ paidMatoms: 98400 });
    expect(await screen.findByText(/≈ \$0\.0000084/)).toBeTruthy();
  });

  it('shows cents for a larger amount', async () => {
    rate(8.5);
    drawer({ paidMatoms: 1e11 });
    expect(await screen.findByText(/≈ \$8\.50 /)).toBeTruthy();
  });

  it('leaves the dollar value out without a rate', async () => {
    drawer({ paidMatoms: 98400 });
    await vi.waitFor(() => expect(getBisonrelayRates).toHaveBeenCalled());
    expect(screen.queryByText(/≈/)).toBeNull();
  });

  it('says nothing was paid before the first payment', () => {
    drawer();
    expect(screen.getByText('Nothing yet')).toBeTruthy();
  });
});

describe('CallDetailsDrawer allowance', () => {
  it('counts the allowance in megabytes, not as money', () => {
    drawer({ allowanceRefreshes: 2, allowanceAddedBytes: 2_000_000, lastRefreshAt: Date.now() });
    expect(screen.getByText('+2 MB')).toBeTruthy();
    expect(screen.queryByText(/0\.00002 DCR/)).toBeNull();
  });
});
