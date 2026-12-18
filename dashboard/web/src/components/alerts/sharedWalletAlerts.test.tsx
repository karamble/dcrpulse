// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import type { ReactElement } from 'react';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { AlertEntry } from '../../services/api';

const state = vi.hoisted(() => ({
  entries: [] as AlertEntry[],
  disabled: [] as string[],
  save: vi.fn(),
}));

vi.mock('../../hooks/useAlertEntries', () => ({
  useAlertEntries: ({ pick }: { pick?: (all: AlertEntry[]) => AlertEntry[] } = {}) => ({
    entries: pick ? pick(state.entries) : state.entries,
    loading: false,
    readOne: vi.fn(),
    readAll: vi.fn(),
  }),
}));
vi.mock('../../hooks/useAlerts', () => ({ refreshAlertsSummary: vi.fn() }));
vi.mock('../../services/api', async (importOriginal) => {
  const mod = await importOriginal<typeof import('../../services/api')>();
  return {
    ...mod,
    getAlertsSettings: vi.fn(async () => ({ schema: 1, disabled: state.disabled })),
    saveAlertsSettings: state.save,
  };
});

import { AlertsPage } from '../../pages/AlertsPage';
import { AlertsSection } from '../settings/AlertsSection';
import { AlertsPanel } from './AlertsPanel';
import { RecentAlertsCard } from './RecentAlertsCard';
import { alertRoute } from './AlertRow';

const now = Date.now();
const entry = (over: Partial<AlertEntry>): AlertEntry => ({
  id: `a-${Math.random()}`,
  kind: 'event',
  category: 'sharedwallet',
  severity: 'warning',
  code: 'msig_payment_request',
  title: 'Payment request to approve',
  createdAt: new Date(now - 60_000).toISOString(),
  read: false,
  ...over,
});

const Where = () => {
  const loc = useLocation();
  return <span data-testid="where">{loc.pathname}</span>;
};
const renderAt = (ui: ReactElement) =>
  render(
    <MemoryRouter initialEntries={['/alerts']}>
      <Routes>
        <Route
          path="*"
          element={
            <>
              {ui}
              <Where />
            </>
          }
        />
      </Routes>
    </MemoryRouter>,
  );

beforeEach(() => {
  state.entries = [];
  state.disabled = [];
  state.save.mockReset().mockResolvedValue(undefined);
});
afterEach(cleanup);

describe('shared-wallet alerts', () => {
  it('open the shared wallet they are about, and only those with a scope', () => {
    expect(alertRoute(entry({ scope: 'abc123' }))).toBe('/wallet/shared/abc123');
    expect(alertRoute(entry({}))).toBe('/wallet/shared');
    expect(alertRoute(entry({ category: 'system', code: 'disk_high', scope: '/data' }))).toBe('/');
    expect(alertRoute(entry({ category: 'staking', code: 'ticket_voted' }))).toBe('/wallet/staking');
  });

  const surfaces: [string, () => ReactElement][] = [
    ['the Alerts page', () => <AlertsPage />],
    ['the recent alerts card', () => <RecentAlertsCard />],
    ['the alerts panel', () => <AlertsPanel onClose={() => {}} />],
  ];
  for (const [name, ui] of surfaces) {
    it(`link to the wallet from ${name}`, () => {
      state.entries = [
        entry({ title: 'Payment request to approve', scope: 'w-77' }),
        entry({ title: 'Disk space low', category: 'system', code: 'disk_high', kind: 'condition', scope: '/data' }),
      ];
      renderAt(ui());
      fireEvent.click(screen.getByText('Payment request to approve'));
      expect(screen.getByTestId('where').textContent).toBe('/wallet/shared/w-77');
    });

    it(`keep other entries on their category page in ${name}`, () => {
      state.entries = [entry({ title: 'Disk space low', category: 'system', code: 'disk_high', kind: 'condition', scope: '/data' })];
      renderAt(ui());
      fireEvent.click(screen.getByText('Disk space low'));
      expect(screen.getByTestId('where').textContent).toBe('/');
    });
  }

  it('have their own filter on the Alerts page', () => {
    state.entries = [
      entry({ title: 'Shared wallet ready', code: 'msig_wallet_active', severity: 'info', scope: 'w-1' }),
      entry({ title: 'Ticket voted', category: 'staking', code: 'ticket_voted', severity: 'info' }),
    ];
    renderAt(<AlertsPage />);
    fireEvent.click(screen.getByRole('button', { name: 'Shared wallets' }));
    expect(screen.getByText('Shared wallet ready')).toBeTruthy();
    expect(screen.queryByText('Ticket voted')).toBeNull();
  });

  it('can be switched off in the alert settings', async () => {
    renderAt(<AlertsSection />);
    await act(async () => {});
    expect(screen.getByText('Shared wallets')).toBeTruthy();
    const row = screen.getByText('Shared wallets').closest('div')!.parentElement!;
    const toggle = row.querySelector('button')!;
    expect(toggle.textContent).toBe('On');
    fireEvent.click(toggle);
    await waitFor(() => expect(state.save).toHaveBeenCalledWith({ schema: 1, disabled: ['sharedwallet'] }));
    expect(toggle.textContent).toBe('Off');
  });
});
