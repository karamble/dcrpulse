// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, render, screen } from '@testing-library/react';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { afterEach, describe, expect, it } from 'vitest';
import { SettingsPage } from './SettingsPage';

afterEach(cleanup);

const renderAt = (path: string) =>
  render(
    <MemoryRouter initialEntries={[path]}>
      <Routes>
        <Route path="/wallet/settings/*" element={<SettingsPage />} />
      </Routes>
    </MemoryRouter>,
  );

describe('SettingsPage', () => {
  it('keeps MCP active on its certificates sub-tab', () => {
    renderAt('/wallet/settings/mcp/certificates');
    expect(screen.getByRole('link', { name: 'MCP' }).getAttribute('aria-current')).toBe('page');
    expect(screen.getByRole('link', { name: 'Wallet' }).getAttribute('aria-current')).toBeNull();
  });

  it('marks a plain tab active', () => {
    renderAt('/wallet/settings/tor');
    expect(screen.getByRole('link', { name: 'Tor' }).getAttribute('aria-current')).toBe('page');
    expect(screen.getByRole('link', { name: 'MCP' }).getAttribute('aria-current')).toBeNull();
  });

  it('names the tab MCP', () => {
    renderAt('/wallet/settings/mcp');
    expect(screen.queryByRole('link', { name: 'AI Agents' })).toBeNull();
    expect(screen.getByRole('link', { name: 'MCP' }).getAttribute('href')).toBe('/wallet/settings/mcp');
  });
});
