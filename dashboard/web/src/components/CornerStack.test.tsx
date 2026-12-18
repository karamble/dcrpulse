// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const nowSecs = Math.floor(Date.now() / 1000);
const wallet = vi.hoisted(() => ({ loading: false, isWatchOnly: false }));
const pending = vi.hoisted(() => ({ used: 0 }));

vi.mock('../hooks/useWalletReady', () => ({ useWalletReady: () => wallet }));

vi.mock('../hooks/useAlerts', () => ({
  useAlertsSummary: () => ({ unread: 1, active: 0, severity: 'warning' }),
  refreshAlertsSummary: vi.fn(),
}));
vi.mock('./bisonrelay/BisonrelayLiveProvider', () => ({
  useBisonrelayLive: () => ({ addListener: () => () => {} }),
}));
vi.mock('./bisonrelay/realtime/IncomingCallsProvider', () => ({
  useIncomingCalls: () => ({
    calls: [
      {
        sessRV: 'ab'.repeat(32),
        inviter: 'ef'.repeat(32),
        inviterNick: 'frank',
        size: 2,
        description: 'Quick sync',
        asPublisher: true,
        isInstant: true,
        receivedMs: Date.now(),
        missed: false,
      },
    ],
    accept: vi.fn(),
    decline: vi.fn(),
    callBack: vi.fn(),
    busyRV: null,
    error: null,
  }),
}));
vi.mock('../hooks/useRealtimeNotices', () => ({
  useRealtimeNotices: () => ({ notices: [{ id: 1, text: 'The call with gina ended.', tone: 'info' }], dismiss: vi.fn() }),
}));
vi.mock('./wallet/shared/msigPendingStore', () => ({
  useMsigPending: () => (pending.used++, {
    count: 1,
    items: [],
    requests: [
      {
        tempId: 'w1',
        label: 'Family savings',
        txid: 'aa'.repeat(32),
        fromUid: 'cd'.repeat(32),
        fromNick: 'alice',
        amountAtoms: 100_000_000,
        createdAt: nowSecs - 60,
      },
    ],
  }),
}));

import { CornerStack } from './CornerStack';

afterEach(cleanup);
beforeEach(() => {
  wallet.loading = false;
  wallet.isWatchOnly = false;
  pending.used = 0;
});

const renderStack = () =>
  render(
    <MemoryRouter initialEntries={['/']}>
      <CornerStack />
    </MemoryRouter>,
  );

describe('CornerStack', () => {
  it('stacks the call card and the payment request without either losing its content', () => {
    const { container } = renderStack();
    expect(screen.getByText('Incoming call')).toBeTruthy();
    expect(screen.getByText('frank')).toBeTruthy();
    expect(screen.getByText('Quick sync')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Answer' })).toBeTruthy();
    const request = screen.getByRole('region', { name: 'Payment request' });
    expect(request.textContent).toContain('alice');
    expect(request.textContent).toContain('Family savings');
    expect(screen.getByRole('button', { name: 'Review' })).toBeTruthy();
    expect(screen.getByText('The call with gina ended.')).toBeTruthy();

    // One positioned column, the alerts pill at its foot and the call nearest it.
    const stack = container.firstElementChild as HTMLElement;
    expect(stack.className).toContain('fixed');
    expect(stack.className).toContain('flex-col-reverse');
    const order = Array.from(stack.children).map((el) => el.textContent ?? '');
    expect(order).toHaveLength(4);
    expect(order[0]).toContain('1');
    expect(stack.children[0].querySelector('button')?.getAttribute('aria-label')).toBe('Alerts (1)');
    expect(order[1]).toContain('Incoming call');
    expect(order[2]).toContain('Payment request');
    expect(order[3]).toContain('The call with gina ended.');
    for (const card of Array.from(stack.querySelectorAll('*'))) {
      expect(card.className.toString()).not.toMatch(/(^|\s)fixed(\s|$)/);
    }
  });

  for (const [name, set] of [
    ['a watch-only wallet', () => (wallet.isWatchOnly = true)],
    ['a wallet whose status has not arrived', () => (wallet.loading = true)],
  ] as const) {
    it(`reads no shared wallets for ${name}`, () => {
      set();
      renderStack();
      expect(screen.queryByRole('region', { name: 'Payment request' })).toBeNull();
      expect(pending.used).toBe(0);
      expect(screen.getByText('Incoming call')).toBeTruthy();
    });
  }
});
