// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { AgentsSection } from './AgentsSection';

const { api } = vi.hoisted(() => ({
  api: { getMCPSettings: vi.fn(), setMCPEnabled: vi.fn(), getAccounts: vi.fn() },
}));
vi.mock('../../services/api', () => api);
vi.mock('../../services/bisonrelayApi', () => ({ getBisonrelayContacts: vi.fn().mockResolvedValue([]) }));

const settings = (tls: boolean) => ({
  enabled: false,
  bind: '0.0.0.0',
  port: '18090',
  domains: ['node'],
  writeScopes: [],
  agents: [],
  sessions: [],
  grants: {},
  audit: [],
  notify: { enabled: false, contact: '' },
  logging: { enabled: false },
  tls: { enabled: tls, hosts: [] },
});

afterEach(cleanup);

const renderWith = async (tls: boolean) => {
  api.getMCPSettings.mockResolvedValue(settings(tls));
  api.getAccounts.mockResolvedValue([]);
  api.setMCPEnabled.mockResolvedValue({ enabled: true, bind: '0.0.0.0', port: '18090' });
  render(
    <MemoryRouter>
      <AgentsSection />
    </MemoryRouter>,
  );
  return screen.findByText(/agents connect on/);
};

describe('AgentsSection', () => {
  it('warns about the plain token before switching on without TLS', async () => {
    const hint = await renderWith(false);
    expect(hint.textContent).toContain('http://<ip address>:18090');
    fireEvent.click(screen.getAllByRole('button', { name: 'Off' })[0]);
    expect(await screen.findByText('Before you turn this on')).toBeTruthy();
    expect(api.setMCPEnabled).not.toHaveBeenCalled();
  });

  it('switches on at once when TLS is on', async () => {
    const hint = await renderWith(true);
    expect(hint.textContent).toContain('https://<ip address>:18090');
    fireEvent.click(screen.getAllByRole('button', { name: 'Off' })[0]);
    await waitFor(() => expect(api.setMCPEnabled).toHaveBeenCalledWith(true));
    expect(screen.queryByText('Before you turn this on')).toBeNull();
  });
});
