// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { DialogProvider } from '../common/DialogProvider';
import { BrMcpSection } from './BrMcpSection';

const { br } = vi.hoisted(() => ({
  br: {
    getBrMcpSettings: vi.fn(),
    getBrMcpPending: vi.fn(),
    getBrMcpSpend: vi.fn(),
    resolveBrMcpPending: vi.fn(),
    setBrMcpSettings: vi.fn(),
  },
}));
vi.mock('../../services/bisonrelayApi', () => br);

afterEach(cleanup);

describe('BrMcpSection', () => {
  it('shows the connect URL on the configured bridge port', async () => {
    br.getBrMcpSettings.mockResolvedValue({
      enabled: true,
      port: '18891',
      token: '',
      tokenSet: true,
      mode: 'approval',
      perCallCapDcr: 0.1,
      perDayCapDcr: 1,
      allowedBots: [],
      allowedIps: [],
      approvalTimeoutSecs: 120,
      tipWaitSecs: 180,
      tls: false,
      tlsHosts: [],
    });
    br.getBrMcpPending.mockResolvedValue([]);
    br.getBrMcpSpend.mockResolvedValue({ entries: [], todayDcr: 0 });
    render(
      <MemoryRouter>
        <DialogProvider>
          <BrMcpSection />
        </DialogProvider>
      </MemoryRouter>,
    );
    expect(await screen.findByText('Agents connect to http://<ip address>:18891/mcp/<bot-uid>')).toBeTruthy();
  });
});
