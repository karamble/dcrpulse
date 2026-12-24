import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { DexAccount } from '../../services/dcrdexApi';

const mockAccount: DexAccount = {
  host: 'dex.example:7232',
  acctID: 'acct-1',
  registered: true,
  connectionStatus: 1,
  viewOnly: false,
  disabled: false,
  targetTier: 1,
  effectiveTier: 1,
  bondedTier: 1,
  penalties: 0,
  score: 0,
  penaltyThreshold: 20,
  maxScore: 60,
  bondAssetID: 42,
  bondAssetSymbol: 'DCR',
  bondExpiryDays: 60,
  bondPerTierAtoms: 200_000_000,
  bondPerTierConv: 2,
  maxBondedDcr: 10,
  penaltyComps: 0,
  bondsPendingRefund: 0,
  bondAssets: [
    { symbol: 'DCR', assetID: 42, confs: 2, amtAtoms: 200_000_000, amt: 2 },
    { symbol: 'BTC', assetID: 0, confs: 2, amtAtoms: 20_000, amt: 0.0002 },
  ],
  autoRenew: true,
  pendingBonds: [],
};

vi.mock('../../services/dcrdexApi', async (importOriginal) => {
  const mod = await importOriginal<typeof import('../../services/dcrdexApi')>();
  return {
    ...mod,
    getDexAccount: vi.fn(async () => mockAccount),
    setDexBondOptions: vi.fn(async () => {}),
  };
});

vi.mock('./DexLiveProvider', () => ({
  useDexConn: () => ({ status: 1 }),
  useDexRefreshOnNotes: () => {},
}));

vi.mock('./useDexBondPost', () => ({
  useDexBondPost: () => ({
    phase: 'none',
    error: null,
    submit: vi.fn(),
  }),
}));

import { DexAccountPanel } from './DexAccountPanel';
import { setDexBondOptions } from '../../services/dcrdexApi';

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe('DexAccountPanel bond asset switching', () => {
  it('updates the Max bonded unit label and clears the old asset ceiling when switching Bond asset', async () => {
    render(<DexAccountPanel host="dex.example:7232" />);

    expect(await screen.findByText('Max bonded (DCR)')).toBeTruthy();
    const maxInput = screen.getByPlaceholderText('default') as HTMLInputElement;
    expect(maxInput.value).toBe('10');

    const select = screen.getByRole('combobox') as HTMLSelectElement;
    fireEvent.change(select, { target: { value: '0' } });

    expect(screen.getByText('Max bonded (BTC)')).toBeTruthy();
    expect(maxInput.value).toBe('');

    fireEvent.click(screen.getByRole('button', { name: 'Save bond options' }));
    await waitFor(() => expect(setDexBondOptions).toHaveBeenCalled());
    expect(setDexBondOptions).toHaveBeenCalledWith('dex.example:7232', {
      targetTier: 1,
      bondAssetID: 0,
      maxBondedDcr: undefined,
      penaltyComps: undefined,
    });
  });

  it('leaves the maximum out when the Max bonded field is emptied', async () => {
    render(<DexAccountPanel host="dex.example:7232" />);

    const maxInput = (await screen.findByPlaceholderText('default')) as HTMLInputElement;
    expect(maxInput.value).toBe('10');
    fireEvent.change(maxInput, { target: { value: '' } });

    fireEvent.click(screen.getByRole('button', { name: 'Save bond options' }));
    await waitFor(() => expect(setDexBondOptions).toHaveBeenCalled());
    expect(setDexBondOptions).toHaveBeenCalledWith('dex.example:7232', {
      targetTier: 1,
      bondAssetID: 42,
      maxBondedDcr: undefined,
      penaltyComps: undefined,
    });
  });
});
