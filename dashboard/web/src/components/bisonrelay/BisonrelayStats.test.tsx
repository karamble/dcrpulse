// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { BisonrelayStatsOverview } from '../../services/bisonrelayApi';
import * as brApi from '../../services/bisonrelayApi';
import { BisonrelayStats } from './BisonrelayStats';

vi.mock('../../services/bisonrelayApi', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../services/bisonrelayApi')>()),
  getBisonrelayStatsOverview: vi.fn(),
}));

const overview = (connectedSecsAgo: number): BisonrelayStatsOverview => ({
  nick: 'me',
  identity: 'ab'.repeat(32),
  stage: 'ready',
  connected_at: new Date(Date.now() - connectedSecsAgo * 1000).toISOString(),
  contacts_count: 0,
  posts_authored: 0,
  subscriptions_count: 0,
  subscribers_count: 0,
  total_sent_matoms: 0,
  total_received_matoms: 0,
  total_fees_matoms: 0,
  rmq_p50_ns: 0,
  top_contacts: [],
});

// The clock stands still, so the uptime is exactly the span given.
beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'] });
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.mocked(brApi.getBisonrelayStatsOverview).mockReset();
});

describe('BisonrelayStats uptime', () => {
  // The spans read as they did before the shared duration format.
  it.each([
    [42, '42s'],
    [2 * 60 + 5, '2m 5s'],
    [60 * 60 + 61, '1h 1m'],
    [25 * 3600 + 61, '1d 1h'],
  ])('shows %i seconds connected as %s', async (secs, text) => {
    vi.mocked(brApi.getBisonrelayStatsOverview).mockResolvedValue(overview(secs));
    render(
      <MemoryRouter>
        <BisonrelayStats />
      </MemoryRouter>,
    );
    const value = await screen.findByText(text);
    expect(value.parentElement!.textContent).toContain('Uptime');
  });
});
