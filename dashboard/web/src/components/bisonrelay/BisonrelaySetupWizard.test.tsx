// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { BisonrelaySetupWizard } from './BisonrelaySetupWizard';
import { getBisonrelayStatus } from '../../services/bisonrelayApi';
import { getLightningChannels, getLightningStatus, type LightningStage } from '../../services/lightningApi';

vi.mock('../../services/bisonrelayApi', async (original) => ({
  ...(await original<typeof import('../../services/bisonrelayApi')>()),
  getBisonrelayStatus: vi.fn(),
}));
vi.mock('../../services/lightningApi', async (original) => ({
  ...(await original<typeof import('../../services/lightningApi')>()),
  getLightningStatus: vi.fn(),
  getLightningChannels: vi.fn(),
}));

const renderWizard = (lnStage: LightningStage) => {
  vi.mocked(getBisonrelayStatus).mockRejectedValue(new Error('Request failed with status code 502'));
  vi.mocked(getLightningStatus).mockResolvedValue({ stage: lnStage });
  vi.mocked(getLightningChannels).mockResolvedValue({ channels: [] } as never);
  render(
    <MemoryRouter>
      <BisonrelaySetupWizard onReady={vi.fn()} />
    </MemoryRouter>,
  );
};

beforeEach(() => {
  // jsdom here has no localStorage; a map stands in for it, with the
  // disclaimer already accepted.
  const items = new Map<string, string>([['dcrpulse.br.disclaimer-accepted', 'true']]);
  vi.stubGlobal('localStorage', {
    getItem: (k: string) => items.get(k) ?? null,
    setItem: (k: string, v: string) => void items.set(k, v),
    removeItem: (k: string) => void items.delete(k),
  });
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.clearAllMocks();
});

describe('brclientd unreachable', () => {
  it('asks for Lightning when the wallet has no Lightning node yet', async () => {
    renderWizard('needs-setup');
    expect(await screen.findByText('Set up Lightning first')).toBeTruthy();
    expect(screen.queryByText('brclientd is not reachable yet')).toBeNull();
    expect(screen.getByRole('link', { name: /Set up Lightning/ })).toBeTruthy();
  });

  it('warns about brclientd once a Lightning node exists', async () => {
    renderWizard('needs-unlock');
    expect(await screen.findByText('brclientd is not reachable yet')).toBeTruthy();
    expect(screen.queryByText('Set up Lightning first')).toBeNull();
    expect(screen.getByRole('link', { name: /Unlock Lightning/ })).toBeTruthy();
  });
});
