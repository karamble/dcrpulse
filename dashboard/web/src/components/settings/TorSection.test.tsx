// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { TorSection } from './TorSection';
import { saveTorSettings } from '../../services/tor/client';

const fx = vi.hoisted(() => ({ supported: undefined as boolean | undefined }));

vi.mock('../../services/tor/client', () => {
  const settings = { enabled: true, isolation: true, dcrdOnion: false, lnOnion: true, circuitLimit: 32, rev: 1 };
  return {
    getTorSettings: async () => settings,
    saveTorSettings: vi.fn(async (s: unknown) => s),
    getTorStatus: async () => ({
      settings,
      proxyReachable: true,
      onionAddress: 'dcrdtestaddress.onion',
      daemons: [],
      dcrdOnionSupported: fx.supported,
    }),
    getTorControl: async () => ({
      reachable: false,
      bootstrapPct: 0,
      bootstrapTag: '',
      circuits: 0,
      bytesRead: 0,
      bytesWritten: 0,
      version: '',
    }),
    torNewIdentity: vi.fn(),
    torDaemonLabels: {},
  };
});

afterEach(cleanup);

// switchFor is the on/off button of a toggle row.
const switchFor = async (label: string) =>
  (await screen.findByText(label)).closest('div')!.parentElement!.querySelector('button')!;

// statusLoaded waits until the status poll has filled in the onion address.
const statusLoaded = () => screen.findByText('dcrdtestaddress.onion');

describe('dcrd onion toggle', () => {
  it('is greyed out with a note while dcrd cannot advertise an onion', async () => {
    fx.supported = false;
    render(<TorSection />);
    await statusLoaded();
    const dcrd = await switchFor('Host an inbound onion service (dcrd)');
    await waitFor(() => expect(dcrd.disabled).toBe(true));
    expect(screen.getByText('Needs dcrd 2.2.')).toBeTruthy();
    expect(screen.getByText(/needs dcrd 2\.2 to be advertised/)).toBeTruthy();
    const ln = await switchFor('Host an inbound onion service (Lightning)');
    expect(ln.disabled).toBe(false);
  });

  it('stays available when dcrd supports it', async () => {
    fx.supported = true;
    render(<TorSection />);
    await statusLoaded();
    const dcrd = await switchFor('Host an inbound onion service (dcrd)');
    expect(dcrd.disabled).toBe(false);
    expect(screen.queryByText('Needs dcrd 2.2.')).toBeNull();
  });

  it('stays available when dcrd could not be asked', async () => {
    fx.supported = undefined;
    render(<TorSection />);
    await statusLoaded();
    const dcrd = await switchFor('Host an inbound onion service (dcrd)');
    expect(dcrd.disabled).toBe(false);
    expect(screen.queryByText('Needs dcrd 2.2.')).toBeNull();
  });

  it('rolls back optimistic toggle state when saveTorSettings fails', async () => {
    fx.supported = true;
    vi.mocked(saveTorSettings).mockRejectedValueOnce(new Error('disk full'));
    render(<TorSection />);
    await statusLoaded();
    const ln = await switchFor('Host an inbound onion service (Lightning)');
    expect(ln.textContent).toBe('On');

    fireEvent.click(ln);
    expect(await screen.findByText('Failed to save Tor settings')).toBeTruthy();
    expect(ln.textContent).toBe('On');
  });
});
