// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, fireEvent, render as rtlRender, screen } from '@testing-library/react';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { MsigPendingItem, MsigPendingRequest } from '../../../services/msigApi';
import type { MsigPending } from './msigPendingStore';

const state = vi.hoisted(() => ({ pending: { count: 0, requests: [], items: [] } as MsigPending }));
vi.mock('./msigPendingStore', () => ({ useMsigPending: () => state.pending }));

import { MSIG_LATER_KEY, SharedWalletPill } from './SharedWalletPill';

const nowSecs = Math.floor(Date.now() / 1000);

const request = (over: Partial<MsigPendingRequest> = {}): MsigPendingRequest => ({
  tempId: 'w1',
  label: 'Family savings',
  txid: 'aa'.repeat(32),
  fromUid: 'cd'.repeat(32),
  fromNick: 'alice',
  amountAtoms: 125_000_000,
  createdAt: nowSecs - 120,
  ...over,
});

const invite = (over: Partial<MsigPendingItem> = {}): MsigPendingItem => ({
  walletName: 'main',
  tempId: 'w9',
  label: 'Club fund',
  m: 2,
  n: 3,
  status: 'invited',
  initiatorNick: 'carol',
  needsSwitch: false,
  kind: 'invite',
  ...over,
});

const setPending = (requests: MsigPendingRequest[], items: MsigPendingItem[] = []) => {
  state.pending = { count: requests.length + items.length, requests, items };
};

const Where = () => {
  const loc = useLocation();
  return <span data-testid="where">{`${loc.pathname}${loc.hash}`}</span>;
};
const ui = (
  <Routes>
    <Route
      path="*"
      element={
        <>
          <SharedWalletPill />
          <Where />
        </>
      }
    />
  </Routes>
);
const render = (at = '/wallet') => rtlRender(<MemoryRouter initialEntries={[at]}>{ui}</MemoryRouter>);

beforeEach(() => {
  sessionStorage.clear();
  setPending([]);
});
afterEach(cleanup);

describe('SharedWalletPill', () => {
  it('shows the oldest payment request with who asks, for how much and by when', () => {
    setPending(
      [request({ answerBy: nowSecs + 2 * 3600 + 30 }), request({ txid: 'bb'.repeat(32), fromNick: 'bob' })],
      [invite()],
    );
    render();
    const card = screen.getByRole('region', { name: 'Payment request' });
    expect(card.textContent).toContain('Payment request');
    expect(card.textContent).toContain('+2 waiting');
    expect(screen.getByText('alice')).toBeTruthy();
    expect(screen.getByText('Family savings')).toBeTruthy();
    expect(screen.getByText('1.25000000 DCR')).toBeTruthy();
    expect(screen.getByText('Received 2m ago')).toBeTruthy();
    expect(screen.getByText('Answer due in 2h 0m')).toBeTruthy();
    expect(screen.queryByText('bob')).toBeNull();
    expect(screen.queryByRole('button', { name: /approve|decline|sign/i })).toBeNull();
  });

  it('says nothing about a deadline it does not know or that has passed', () => {
    setPending([request({ answerBy: nowSecs - 60 })]);
    render();
    expect(screen.getByRole('region', { name: 'Payment request' }).textContent).not.toContain('+');
    expect(screen.queryByText(/Answer due/)).toBeNull();
  });

  it('opens the payments of the wallet on Review', () => {
    setPending([request(), request({ txid: 'bb'.repeat(32) })]);
    render();
    expect(screen.getByRole('region').textContent).toContain('+1 waiting');
    fireEvent.click(screen.getByRole('button', { name: 'Review' }));
    expect(screen.getByTestId('where').textContent).toBe('/wallet/shared/w1#payments');
  });

  it('shows an invitation of the active wallet once no request waits', () => {
    setPending([], [invite({ kind: 'confirm', tempId: 'w5' }), invite()]);
    render();
    const card = screen.getByRole('region', { name: 'Shared wallet invitation' });
    expect(card.textContent).toContain('Shared wallet invitation');
    expect(screen.getByText('carol')).toBeTruthy();
    expect(screen.getByText('Club fund')).toBeTruthy();
    expect(screen.getByText('Any 2 of 3 members can spend.')).toBeTruthy();
    expect(card.textContent).not.toContain('waiting');
    expect(screen.queryByRole('button', { name: /accept|decline/i })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Review' }));
    expect(screen.getByTestId('where').textContent).toBe('/wallet/shared/w9');
  });

  it("keeps quiet about another wallet's invitations", () => {
    setPending([], [invite({ needsSwitch: true, walletName: 'other' })]);
    render();
    expect(screen.queryByRole('region')).toBeNull();
  });

  it("steps aside on that shared wallet's own page", () => {
    setPending([request()]);
    render('/wallet/shared/w1');
    expect(screen.queryByRole('region')).toBeNull();
    cleanup();

    setPending([request(), request({ tempId: 'w2', label: 'Office', fromNick: 'dave' })]);
    render('/wallet/shared/w1');
    expect(screen.getByText('dave')).toBeTruthy();
    expect(screen.queryByText('alice')).toBeNull();
    expect(screen.getByRole('region').textContent).not.toContain('waiting');
  });

  it('puts everything waiting off for the session, and returns for something new', () => {
    setPending([request()], [invite()]);
    const first = render();
    fireEvent.click(screen.getByRole('button', { name: 'Later' }));
    expect(screen.queryByRole('region')).toBeNull();
    expect(JSON.parse(sessionStorage.getItem(MSIG_LATER_KEY) ?? '[]')).toHaveLength(2);
    first.unmount();

    render();
    expect(screen.queryByRole('region')).toBeNull();
    cleanup();

    setPending([request(), request({ txid: 'cc'.repeat(32), fromNick: 'erin' })], [invite()]);
    const second = render();
    expect(screen.getByText('erin')).toBeTruthy();
    expect(screen.getByRole('region').textContent).not.toContain('waiting');
    fireEvent.click(screen.getByRole('button', { name: 'Later' }));
    expect(screen.queryByRole('region')).toBeNull();
    second.unmount();
    render();
    expect(screen.queryByRole('region')).toBeNull();
  });

  it('forgets put-off items once they stop waiting', () => {
    sessionStorage.setItem(MSIG_LATER_KEY, JSON.stringify(['request:gone:' + 'ff'.repeat(32)]));
    setPending([request()]);
    render();
    fireEvent.click(screen.getByRole('button', { name: 'Later' }));
    expect(JSON.parse(sessionStorage.getItem(MSIG_LATER_KEY) ?? '[]')).toEqual([`request:w1:${'aa'.repeat(32)}`]);
  });
});
