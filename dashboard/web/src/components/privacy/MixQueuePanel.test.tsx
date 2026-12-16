// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import type { MixpoolGroup, MixpoolRequest, MixpoolSnapshot } from '../../services/api';
import { MixQueuePanel } from './MixQueuePanel';
import { clockTime } from './format';

afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

const nowSec = () => Math.floor(Date.now() / 1000);
const tally = (requests: number, outputs: number, input: number) => ({ requests, outputs, input });

const group = (mixAmount: number, requests: number, mine: number, enoughPeers: boolean): MixpoolGroup => ({
  mixAmount,
  scriptClass: 'P2PKH-secp256k1-v0',
  txVersion: 1,
  lockTime: 0,
  pairingFlags: 0,
  requests,
  outputs: requests,
  input: requests,
  mine: tally(mine, mine, mine),
  enoughPeers,
});

const snap = (over: Partial<MixpoolSnapshot> = {}): MixpoolSnapshot => ({
  available: true,
  updatedAt: new Date().toISOString(),
  epochSeconds: 600,
  nextEpoch: nowSec() + 300,
  minPeers: 4,
  groups: [],
  totals: tally(0, 0, 0),
  mine: tally(0, 0, 0),
  requests: [],
  ...over,
});

const unavailable = (reason: 'loading' | 'unsupported' | 'unreachable' | 'error'): MixpoolSnapshot =>
  snap({ available: false, reason, epochSeconds: 0, nextEpoch: 0, minPeers: 0, requests: undefined });

it('shows a loading note until the first snapshot', () => {
  render(<MixQueuePanel snapshot={null} failed={false} running />);
  expect(screen.queryByText('Reading the mixing queue…')).not.toBeNull();
  cleanup();
  render(<MixQueuePanel snapshot={unavailable('loading')} failed={false} running />);
  expect(screen.queryByText('Reading the mixing queue…')).not.toBeNull();
});

it('says the queue is unavailable when the first fetch fails', () => {
  render(<MixQueuePanel snapshot={null} failed running />);
  expect(screen.queryByText('Queue details are unavailable right now.')).not.toBeNull();
  expect(screen.queryByText('Reading the mixing queue…')).toBeNull();
});

it('explains quietly that the queue needs dcrd 2.2', () => {
  render(<MixQueuePanel snapshot={unavailable('unsupported')} failed={false} running />);
  expect(screen.queryByText('Mixing queue details need dcrd 2.2.')).not.toBeNull();
  expect(screen.queryByText('Mixing itself still works with this dcrd.')).not.toBeNull();
  expect(screen.queryByTestId('round-countdown')).toBeNull();
  expect(screen.queryByRole('alert')).toBeNull();
});

it('says when dcrd is unreachable', () => {
  render(<MixQueuePanel snapshot={unavailable('unreachable')} failed={false} running />);
  expect(screen.queryByText('Queue details are unavailable: dcrd is not reachable right now.')).not.toBeNull();
});

it('shows the dcrd error when the queue RPC itself fails', () => {
  const error = 'No information available about transaction 92d750c1';
  render(<MixQueuePanel snapshot={{ ...unavailable('error'), error }} failed={false} running />);
  expect(screen.queryByText('dcrd could not list the mixing queue.')).not.toBeNull();
  expect(screen.queryByText(error)).not.toBeNull();
  expect(screen.queryByText(/not reachable/)).toBeNull();
});

it('shows an empty pool with the countdown still running', () => {
  render(<MixQueuePanel snapshot={snap()} failed={false} running />);
  expect(screen.queryByText('Nothing is queued for the next round yet.')).not.toBeNull();
  expect(screen.queryByTestId('round-countdown')).not.toBeNull();
  expect(screen.queryAllByTestId('mix-group')).toHaveLength(0);
  expect(screen.queryByTestId('pool-totals')).toBeNull();
});

it('lists groups, highlights ours and marks them ready or waiting', () => {
  const groups = [group(277.10026564, 4, 0, true), group(10.73741824, 3, 1, false), group(2.68435456, 5, 2, true)];
  render(<MixQueuePanel snapshot={snap({ groups })} failed={false} running />);
  const rows = screen.getAllByTestId('mix-group');
  expect(rows).toHaveLength(3);

  expect(rows[0].getAttribute('data-yours')).toBeNull();
  expect(rows[0].textContent).toContain('277.10026564');
  expect(rows[0].textContent).toContain('Ready');
  expect(rows[0].textContent).not.toContain('Yours');

  expect(rows[1].getAttribute('data-yours')).toBe('true');
  expect(rows[1].textContent).toContain('3 / 4 peers');
  expect(rows[1].textContent).toContain('Waiting');
  expect(rows[1].textContent).toContain('Yours');
  const bar = within(rows[1]).getByRole('img');
  expect(bar.getAttribute('aria-label')).toBe('3 of 4 peers, 1 yours');
  expect(bar.querySelectorAll('[data-slot="mine"]')).toHaveLength(1);
  expect(bar.querySelectorAll('[data-slot="peer"]')).toHaveLength(2);
  expect(bar.querySelectorAll('[data-slot="empty"]')).toHaveLength(1);

  expect(rows[2].textContent).toContain('5 peers');
  expect(rows[2].textContent).toContain('Ready');
  expect(rows[2].textContent).toContain('Yours (2)');
});

it('summarises our waiting coins and the pool from the backend tallies', () => {
  render(
    <MixQueuePanel
      snapshot={snap({
        groups: [group(10.73741824, 3, 1, false)],
        mine: tally(2, 3, 13.4217728),
        totals: tally(9, 12, 1129.13),
      })}
      failed={false}
      running
    />,
  );
  const yours = screen.getByTestId('your-coins');
  expect(yours.textContent).toContain('13.42177280 DCR');
  expect(yours.textContent).toContain('2 requests, 3 outputs');
  const totals = screen.getByTestId('pool-totals');
  expect(totals.textContent).toContain('Requests9');
  expect(totals.textContent).toContain('Outputs12');
  expect(totals.textContent).toContain('Inputs1129.13 DCR');
});

it('shows the round that is mixing and drops it once it is gone', () => {
  const run = { epoch: nowSec() - 120, requests: 131, outputs: 140, input: 300, mine: tally(0, 0, 0) };
  const { rerender } = render(<MixQueuePanel snapshot={snap({ running: run })} failed={false} running />);
  expect(screen.getByTestId('running-round').textContent).toBe(`${clockTime(run.epoch)} round is mixing: 131 requests`);
  rerender(<MixQueuePanel snapshot={snap()} failed={false} running />);
  expect(screen.queryByTestId('running-round')).toBeNull();
});

it('notes our coins in the running round but counts only queued ones as waiting', () => {
  const run = { epoch: nowSec() - 120, requests: 131, outputs: 140, input: 300, mine: tally(2, 2, 5.36870912) };
  render(<MixQueuePanel snapshot={snap({ running: run })} failed={false} running />);
  const strip = screen.getByTestId('running-round').textContent;
  expect(strip).toContain(`${clockTime(run.epoch)} round is mixing: 131 requests, including 2 of yours`);
  expect(strip).toContain('(5.36870912 DCR)');
  expect(screen.getByTestId('your-coins').textContent).toContain('None right now.');
});

it('tells a stopped mixer to start before coins can wait', () => {
  render(<MixQueuePanel snapshot={snap()} failed={false} running={false} />);
  expect(screen.getByTestId('your-coins').textContent).toContain('Start the mixer to queue your coins.');
});

it('keeps request details in a drawer, ours first', () => {
  const req = (hash: string, mine: boolean): MixpoolRequest => ({
    hash,
    identity: `${hash}id`.repeat(2),
    mixAmount: 2.68435456,
    outputs: 2,
    input: 5.5,
    utxos: 3,
    expiry: 1000,
    mine,
  });
  const ours = 'a1'.repeat(32);
  const theirs = 'b2'.repeat(32);
  render(<MixQueuePanel snapshot={snap({ groups: [group(2.68435456, 2, 1, false)], requests: [req(ours, true), req(theirs, false)] })} failed={false} running />);
  expect(screen.queryAllByTestId('mix-request')).toHaveLength(0);
  const toggle = screen.getByRole('button', { name: 'Request details (2)' });
  expect(toggle.getAttribute('aria-expanded')).toBe('false');
  fireEvent.click(toggle);
  expect(toggle.getAttribute('aria-expanded')).toBe('true');
  const rows = screen.getAllByTestId('mix-request');
  expect(rows).toHaveLength(2);
  expect(rows[0].textContent).toContain('Yours');
  expect(rows[1].textContent).not.toContain('Yours');
  expect(within(rows[0]).getByTitle(ours).textContent).toBe(`${ours.slice(0, 8)}…${ours.slice(-8)}`);
  expect(within(rows[0]).getByTitle(`${ours}id`.repeat(2))).toBeTruthy();
});

it('counts down to the next round every second', () => {
  vi.useFakeTimers();
  vi.setSystemTime(nowSec() * 1000);
  const nextEpoch = nowSec() + 125;
  render(<MixQueuePanel snapshot={snap({ nextEpoch })} failed={false} running />);
  const text = () => screen.getByTestId('round-countdown').textContent;
  const progress = () => screen.getByRole('progressbar');

  expect(text()).toBe('2:05');
  expect(screen.queryByText(`at ${clockTime(nextEpoch)}`)).not.toBeNull();
  expect(progress().getAttribute('aria-valuenow')).toBe('475');

  act(() => vi.advanceTimersByTime(1000));
  expect(text()).toBe('2:04');
  expect(progress().getAttribute('aria-valuenow')).toBe('476');

  act(() => vi.advanceTimersByTime(124000));
  expect(text()).toBe('Starting');
  expect(progress().getAttribute('aria-valuenow')).toBe('600');
});
