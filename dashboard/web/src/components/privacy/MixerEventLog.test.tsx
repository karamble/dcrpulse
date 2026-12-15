// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import type { MixerEvent } from '../../services/api';
import type { SubscribeOpts } from '../../services/socket';

const stream: { emit?: (e: MixerEvent) => void; opts?: SubscribeOpts } = {};

vi.mock('../../services/api', () => ({
  subscribeMixerEvents: (emit: (e: MixerEvent) => void, opts?: SubscribeOpts) => {
    stream.emit = emit;
    stream.opts = opts;
    return () => {};
  },
}));

import { MAX_EVENTS, MixerEventLog } from './MixerEventLog';

beforeEach(() => {
  stream.emit = undefined;
  stream.opts = undefined;
});
afterEach(cleanup);

const ev = (source: MixerEvent['source'], message: string, level: MixerEvent['level'] = 'info'): MixerEvent => ({
  timestamp: new Date().toISOString(),
  level,
  message,
  source,
});

const mount = () =>
  render(
    <MemoryRouter>
      <MixerEventLog />
    </MemoryRouter>,
  );

const emit = (...events: MixerEvent[]) => act(() => events.forEach((e) => stream.emit!(e)));
const tab = (name: RegExp) => screen.getByRole('tab', { name });

it('shows dashboard events under Activity and wallet lines under Wallet log, newest first', () => {
  mount();
  emit(
    ev('dashboard', 'Queued 2 requests for the next round (5.36870912 DCR)'),
    ev('wallet', '[INF] MIXC: Created pair request'),
    ev('dashboard', 'Mixed 1 request (2.68435456 DCR)'),
  );
  expect(tab(/Activity/).getAttribute('aria-selected')).toBe('true');
  expect(tab(/Activity/).textContent).toContain('2');
  expect(tab(/Wallet log/).textContent).toContain('1');

  const activity = screen.getByTestId('activity-list');
  expect(activity.textContent).not.toContain('MIXC');
  const items = activity.querySelectorAll('li');
  expect(items[0].textContent).toContain('Mixed 1 request');
  expect(items[1].textContent).toContain('Queued 2 requests');

  fireEvent.click(tab(/Wallet log/));
  const wallet = screen.getByTestId('wallet-log-list');
  expect(wallet.textContent).toContain('[INF] MIXC: Created pair request');
  expect(wallet.textContent).not.toContain('Mixed 1 request');
  expect(screen.queryByTestId('activity-list')).toBeNull();
});

it('switches tabs with the arrow keys', () => {
  mount();
  fireEvent.keyDown(screen.getByRole('tablist'), { key: 'ArrowRight' });
  expect(tab(/Wallet log/).getAttribute('aria-selected')).toBe('true');
  expect(document.activeElement).toBe(tab(/Wallet log/));
  fireEvent.keyDown(screen.getByRole('tablist'), { key: 'ArrowLeft' });
  expect(tab(/Activity/).getAttribute('aria-selected')).toBe('true');
});

it('starts from empty on every (re)connect, since the stream replays its history', () => {
  mount();
  emit(ev('dashboard', 'Mixer connected'), ev('wallet', '[INF] TKBY: line'));
  act(() => stream.opts!.onOpen!());
  expect(screen.queryByTestId('activity-list')).toBeNull();
  expect(screen.queryByText('No mixer activity yet. Queue and round updates appear here.')).not.toBeNull();
  expect(tab(/Wallet log/).textContent).toContain('0');
});

it('caps each source on its own, so wallet chatter keeps dashboard events', () => {
  mount();
  emit(ev('dashboard', 'Mixer started'));
  emit(...Array.from({ length: MAX_EVENTS + 5 }, (_, i) => ev('wallet', `[DBG] MIXC: line ${i}`)));
  expect(tab(/Wallet log/).textContent).toContain(String(MAX_EVENTS));
  expect(screen.getByTestId('activity-list').textContent).toContain('Mixer started');
  fireEvent.click(tab(/Wallet log/));
  const wallet = screen.getByTestId('wallet-log-list');
  const texts = Array.from(wallet.querySelectorAll('li')).map((li) => li.textContent ?? '');
  expect(texts).toHaveLength(MAX_EVENTS);
  expect(texts.some((t) => /line [0-4]$/.test(t))).toBe(false);
  expect(texts[0]).toMatch(new RegExp(`line ${MAX_EVENTS + 4}$`));
  expect(texts[MAX_EVENTS - 1]).toMatch(/line 5$/);
});

it('marks warnings and errors in the activity list', () => {
  mount();
  emit(ev('dashboard', '1 request (1 DCR) not mixed in its round: 3 of 4 peers', 'warn'), ev('dashboard', 'Mixer stopped: boom', 'error'));
  expect(screen.queryByRole('img', { name: 'Warning' })).not.toBeNull();
  expect(screen.queryByRole('img', { name: 'Error' })).not.toBeNull();
});
