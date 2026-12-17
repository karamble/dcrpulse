// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { BisonrelaySettingsTab, readHashSection, readMcpSub } from './BisonrelaySettingsTab';
import * as api from '../../services/bisonrelayApi';
import { getBrNotifPrefs } from './brNotifPrefs';

vi.mock('../../services/bisonrelayApi', async (original) => ({
  ...(await original<typeof import('../../services/bisonrelayApi')>()),
  getBisonrelayFilters: vi.fn(async () => []),
  getBisonrelayContacts: vi.fn(async () => []),
  listBisonrelayGCs: vi.fn(async () => []),
  upsertBisonrelayFilter: vi.fn(async () => ({})),
}));

afterEach(cleanup);

// FEBR-13: the Bison Relay client checks filter patterns with Go's regexp when
// they are saved, so a Go pattern the browser's engine rejects must go through.
it('saves a case-insensitive Go filter pattern', async () => {
  window.location.hash = '#settings/filters';
  render(<BisonrelaySettingsTab />);
  fireEvent.click(await screen.findByRole('button', { name: /Add filter/ }));
  fireEvent.change(screen.getByPlaceholderText('e.g. spam|casino'), { target: { value: '(?i)casino' } });
  await act(async () => {
    fireEvent.click(screen.getByRole('button', { name: /Save filter/ }));
  });
  expect(api.upsertBisonrelayFilter).toHaveBeenCalledTimes(1);
  expect(vi.mocked(api.upsertBisonrelayFilter).mock.calls[0][0].regexp).toBe('(?i)casino');
});

describe('call switches', () => {
  // The switch is the button next to its label.
  const toggle = (label: string) =>
    screen.getByText(label).closest('div.flex')!.querySelector('button') as HTMLButtonElement;

  beforeEach(() => {
    // jsdom here has no localStorage; a map stands in for it.
    const items = new Map<string, string>();
    vi.stubGlobal('localStorage', {
      getItem: (k: string) => items.get(k) ?? null,
      setItem: (k: string, v: string) => void items.set(k, v),
      removeItem: (k: string) => void items.delete(k),
    });
    window.location.hash = '#settings/notifications';
    Object.defineProperty(window, 'isSecureContext', { configurable: true, value: true });
  });
  afterEach(() => vi.unstubAllGlobals());

  it('turns the ring for incoming calls off', async () => {
    render(<BisonrelaySettingsTab />);
    const ring = await screen.findByText('Ring on incoming calls');
    expect(ring).toBeTruthy();
    expect(toggle('Ring on incoming calls').textContent).toBe('On');
    fireEvent.click(toggle('Ring on incoming calls'));
    expect(getBrNotifPrefs().callRing).toBe(false);
  });

  it('asks for permission and keeps desktop notifications off when refused', async () => {
    const requestPermission = vi.fn(async () => 'denied');
    vi.stubGlobal('Notification', { permission: 'default', requestPermission });
    render(<BisonrelaySettingsTab />);
    await screen.findByText('Desktop notification for incoming calls');
    await act(async () => {
      fireEvent.click(toggle('Desktop notification for incoming calls'));
    });
    expect(requestPermission).toHaveBeenCalled();
    expect(getBrNotifPrefs().callDesktop).toBe(false);

    requestPermission.mockResolvedValue('granted');
    await act(async () => {
      fireEvent.click(toggle('Desktop notification for incoming calls'));
    });
    expect(getBrNotifPrefs().callDesktop).toBe(true);
  });

  it('cannot turn desktop notifications on over plain http', async () => {
    Object.defineProperty(window, 'isSecureContext', { configurable: true, value: false });
    vi.stubGlobal('Notification', { permission: 'default', requestPermission: vi.fn() });
    render(<BisonrelaySettingsTab />);
    await screen.findByText('Desktop notification for incoming calls');
    expect(toggle('Desktop notification for incoming calls').disabled).toBe(true);
  });
});

describe('settings hash', () => {
  afterEach(() => {
    window.location.hash = '';
  });

  it('opens the MCP section on both of its sub-tabs', () => {
    window.location.hash = '#settings/mcp';
    expect(readHashSection()).toBe('mcp');
    expect(readMcpSub()).toBe('bridge');

    window.location.hash = '#settings/mcp/certificates';
    expect(readHashSection()).toBe('mcp');
    expect(readMcpSub()).toBe('certificates');
  });

  it('no longer knows the old AI agents hash', () => {
    window.location.hash = '#settings/aiagents';
    expect(readHashSection()).toBe('account');
  });
});
