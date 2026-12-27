// Copyright (c) 2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, render, screen } from '@testing-library/react';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { useWalletReady } from '../hooks/useWalletReady';
import { OnChainTransactions } from './OnChainTransactions';

vi.mock('../hooks/useWalletReady', () => ({ useWalletReady: vi.fn() }));

afterEach(cleanup);

const tabsFor = (isWatchOnly: boolean) => {
  vi.mocked(useWalletReady).mockReturnValue({ isWatchOnly, loading: false } as ReturnType<typeof useWalletReady>);
  render(
    <MemoryRouter initialEntries={['/wallet/onchain/receive']}>
      <Routes>
        <Route path="/wallet/onchain/*" element={<OnChainTransactions />} />
      </Routes>
    </MemoryRouter>,
  );
  return screen.getAllByRole('link').map((a) => [a.textContent, a.getAttribute('href')]);
};

describe('OnChainTransactions tabs', () => {
  it('puts Offline signing in the place of Send for a watch-only wallet', () => {
    expect(tabsFor(true)).toEqual([
      ['Offline signing', '/wallet/onchain/offline'],
      ['Receive', '/wallet/onchain/receive'],
      ['History', '/wallet/onchain/history'],
      ['Export', '/wallet/onchain/export'],
      ['Sign & Verify', '/wallet/onchain/sign'],
    ]);
  });

  it('keeps Send first and shows no Offline signing tab for a full wallet', () => {
    expect(tabsFor(false)).toEqual([
      ['Send', '/wallet/onchain/send'],
      ['Receive', '/wallet/onchain/receive'],
      ['History', '/wallet/onchain/history'],
      ['Export', '/wallet/onchain/export'],
      ['Sign & Verify', '/wallet/onchain/sign'],
    ]);
  });
});
