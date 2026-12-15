// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { describe, expect, it } from 'vitest';
import type { MixpoolGroup, MixpoolRunning, MixpoolSnapshot } from '../../services/api';
import { deriveMixerState } from './mixerState';
import { clockTime, countdown, fmtDcrTrim, spokenCountdown } from './format';

const nowSec = () => Math.floor(Date.now() / 1000);
const tally = (requests = 0) => ({ requests, outputs: requests, input: requests });

const group = (mixAmount: number, requests: number, mine: number, enoughPeers: boolean): MixpoolGroup => ({
  mixAmount,
  scriptClass: 'P2PKH-secp256k1-v0',
  txVersion: 1,
  lockTime: 0,
  pairingFlags: 0,
  requests,
  outputs: requests,
  input: requests,
  mine: tally(mine),
  enoughPeers,
});

const snap = (groups: MixpoolGroup[], mine = 0): MixpoolSnapshot => ({
  available: true,
  updatedAt: new Date().toISOString(),
  epochSeconds: 600,
  nextEpoch: nowSec() + 300,
  minPeers: 4,
  groups,
  totals: tally(groups.reduce((n, g) => n + g.requests, 0)),
  mine: tally(mine),
  requests: [],
});

const unavailable = (reason: 'loading' | 'unsupported' | 'unreachable'): MixpoolSnapshot => ({
  available: false,
  reason,
  updatedAt: new Date().toISOString(),
  epochSeconds: 0,
  nextEpoch: 0,
  minPeers: 0,
  groups: [],
  totals: tally(),
  mine: tally(),
});

// running is a round that started 90 s ago with `mine` of our requests in it.
const running = (mine: number): MixpoolRunning => ({
  epoch: nowSec() - 90,
  requests: 131,
  outputs: 131,
  input: 131,
  mine: tally(mine),
});

const derive = (snapshot: MixpoolSnapshot) => deriveMixerState({ running: true, autobuyerRunning: false, snapshot });

describe('deriveMixerState', () => {
  it('is stopped when the mixer is not running', () => {
    const s = deriveMixerState({ running: false, autobuyerRunning: false, snapshot: snap([]) });
    expect(s.kind).toBe('stopped');
    expect(s.label).toBe('Stopped');
  });

  it('reports the autobuyer when it blocks a stopped mixer', () => {
    const s = deriveMixerState({ running: false, autobuyerRunning: true, snapshot: null });
    expect(s.kind).toBe('autobuyer');
    expect(s.label).toBe('Autobuyer running');
  });

  it('is plainly running without queue data', () => {
    for (const snapshot of [null, unavailable('unsupported'), unavailable('unreachable')]) {
      expect(deriveMixerState({ running: true, autobuyerRunning: false, snapshot }).kind).toBe('running');
    }
  });

  it('is idle when none of our coins are queued', () => {
    const p = snap([group(10.73741824, 3, 0, false)]);
    const s = deriveMixerState({ running: true, autobuyerRunning: false, snapshot: p });
    expect(s.kind).toBe('idle');
    expect(s.summary).toBe(`No coins queued for the ${clockTime(p.nextEpoch)} round.`);
  });

  it('is queued for the next round when our group has enough peers', () => {
    const p = snap([group(277.10026564, 4, 0, true), group(2.68435456, 5, 1, true)], 1);
    const s = deriveMixerState({ running: true, autobuyerRunning: false, snapshot: p });
    expect(s.kind).toBe('queued');
    expect(s.label).toBe('Queued');
    expect(s.summary).toBe(`Queued for the ${clockTime(p.nextEpoch)} round. Your coins have enough peers.`);
  });

  it('says how many of our requests are ready when only some are', () => {
    const p = snap([group(10.73741824, 3, 1, false), group(2.68435456, 4, 1, true)], 2);
    const s = deriveMixerState({ running: true, autobuyerRunning: false, snapshot: p });
    expect(s.kind).toBe('queued');
    expect(s.summary).toBe(`Queued for the ${clockTime(p.nextEpoch)} round. 1 of 2 requests has enough peers.`);
  });

  it('is waiting for peers when every group of ours lacks them', () => {
    const p = snap([group(277.10026564, 4, 0, true), group(10.73741824, 3, 1, false)], 1);
    const s = deriveMixerState({ running: true, autobuyerRunning: false, snapshot: p });
    expect(s.kind).toBe('waiting');
    expect(s.label).toBe('Waiting for peers');
    expect(s.summary).toBe(`Queued for the ${clockTime(p.nextEpoch)} round with 3 of 4 peers so far.`);
  });

  it('reports the best of several waiting groups', () => {
    const p = snap([group(0.67108864, 3, 1, false), group(0.16777216, 2, 1, false)], 2);
    const s = deriveMixerState({ running: true, autobuyerRunning: false, snapshot: p });
    expect(s.kind).toBe('waiting');
    expect(s.summary).toBe(`Queued for the ${clockTime(p.nextEpoch)} round. Your groups have up to 3 of 4 peers so far.`);
  });
});

describe('deriveMixerState with a running round', () => {
  it('is mixing while our coins are in the running round', () => {
    const p = { ...snap([]), running: running(2) };
    const s = derive(p);
    expect(s.kind).toBe('mixing');
    expect(s.label).toBe('Mixing');
    expect(s.summary).toBe(`Your coins are mixing in the ${clockTime(p.running.epoch)} round.`);
  });

  it('puts mixing ahead of waiting and queued, and says what is queued next', () => {
    const waiting = { ...snap([group(10.73741824, 3, 1, false)], 1), running: running(1) };
    const s = derive(waiting);
    expect(s.kind).toBe('mixing');
    expect(s.summary).toBe(
      `Your coins are mixing in the ${clockTime(waiting.running.epoch)} round. 1 request queued for the ${clockTime(waiting.nextEpoch)} round.`,
    );
    const queued = { ...snap([group(2.68435456, 5, 2, true)], 2), running: running(1) };
    expect(derive(queued).kind).toBe('mixing');
  });

  it('leaves the state alone when none of our coins are in the running round', () => {
    expect(derive({ ...snap([group(10.73741824, 3, 0, false)]), running: running(0) }).kind).toBe('idle');
    expect(derive({ ...snap([group(10.73741824, 3, 1, false)], 1), running: running(0) }).kind).toBe('waiting');
  });

  it('is stopped, not mixing, when the mixer is not running', () => {
    const p = { ...snap([]), running: running(2) };
    expect(deriveMixerState({ running: false, autobuyerRunning: false, snapshot: p }).kind).toBe('stopped');
  });
});

describe('format', () => {
  it('formats countdowns as m:ss and h:mm:ss', () => {
    expect(countdown(125)).toBe('2:05');
    expect(countdown(59)).toBe('0:59');
    expect(countdown(3725)).toBe('1:02:05');
  });

  it('spells countdowns out for screen readers', () => {
    expect(spokenCountdown(125)).toBe('2 minutes 5 seconds');
    expect(spokenCountdown(60)).toBe('1 minute');
    expect(spokenCountdown(1)).toBe('1 second');
  });

  it('trims trailing zeros without touching significant digits', () => {
    expect(fmtDcrTrim(1.5)).toBe('1.5');
    expect(fmtDcrTrim(2)).toBe('2');
    expect(fmtDcrTrim(0.01048576)).toBe('0.01048576');
  });
});
