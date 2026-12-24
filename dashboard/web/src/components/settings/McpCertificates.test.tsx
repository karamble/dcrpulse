// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { DialogProvider } from '../common/DialogProvider';
import { McpCertificates } from './McpCertificates';
import type { MCPCert, MCPTLS } from '../../services/api';

const { api, br, files } = vi.hoisted(() => ({
  api: { getMCPSettings: vi.fn(), setMCPTLS: vi.fn() },
  br: { getBrMcpSettings: vi.fn(), setBrMcpSettings: vi.fn() },
  files: { downloadBlob: vi.fn() },
}));
vi.mock('../../services/api', () => api);
vi.mock('../../services/bisonrelayApi', () => br);
vi.mock('../../utils/files', () => files);

const now = new Date();
const cert = (fingerprint: string): MCPCert => ({
  pem: `-----BEGIN CERTIFICATE-----\n${fingerprint}\n-----END CERTIFICATE-----\n`,
  fingerprint,
  notAfter: new Date(now.getTime() + 3650 * 24 * 3600 * 1000).toISOString(),
  dnsNames: ['localhost', 'pulse.example'],
  ips: ['127.0.0.1'],
});

const renderPanel = (surface: 'agents' | 'bridge') =>
  render(
    <MemoryRouter>
      <DialogProvider>
        <McpCertificates surface={surface} />
      </DialogProvider>
    </MemoryRouter>,
  );

const confirmIn = async (label: string) => {
  const dialog = await screen.findByRole('dialog');
  fireEvent.click(within(dialog).getByRole('button', { name: label }));
};

beforeEach(() => {
  const on: MCPTLS = { enabled: true, hosts: ['pulse.example'], cert: cert('AA:01') };
  api.getMCPSettings.mockResolvedValue({ tls: on, port: '18090' });
  api.setMCPTLS.mockResolvedValue({ ...on, cert: cert('BB:02') });
});

afterEach(cleanup);

describe('McpCertificates', () => {
  it('names the port each listener is configured with', async () => {
    const { unmount } = renderPanel('agents');
    expect(await screen.findByText(/Agents connect to https:\/\/<address>:18090\./)).toBeTruthy();
    unmount();

    br.getBrMcpSettings.mockResolvedValue({ port: '18891', tls: false, tlsHosts: [] });
    renderPanel('bridge');
    expect(await screen.findByText(/Agents connect to http:\/\/<address>:18891\./)).toBeTruthy();
  });

  it('shows the fingerprint and downloads the served certificate', async () => {
    renderPanel('agents');
    expect(await screen.findByText('AA:01')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: /Download dcrpulse-mcp\.pem/ }));
    expect(files.downloadBlob).toHaveBeenCalledWith(cert('AA:01').pem, 'dcrpulse-mcp.pem', 'application/x-pem-file');
    expect(screen.getByText(/NODE_EXTRA_CA_CERTS=\/path\/to\/dcrpulse-mcp\.pem claude/)).toBeTruthy();
  });

  it('issues a new certificate only after the confirm', async () => {
    renderPanel('agents');
    fireEvent.click(await screen.findByRole('button', { name: /New certificate/ }));
    const dialog = await screen.findByRole('dialog');
    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(api.setMCPTLS).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole('button', { name: /New certificate/ }));
    await confirmIn('New certificate');
    await waitFor(() => expect(api.setMCPTLS).toHaveBeenCalledWith(true, ['pulse.example'], true));
    expect(await screen.findByText('BB:02')).toBeTruthy();
  });

  it('saves added names without renewing', async () => {
    renderPanel('agents');
    const input = await screen.findByLabelText('Name or address');
    fireEvent.change(input, { target: { value: ' Umbrel.Local ' } });
    fireEvent.click(screen.getByRole('button', { name: 'Add' }));
    fireEvent.click(screen.getByRole('button', { name: 'Save names' }));
    await waitFor(() => expect(api.setMCPTLS).toHaveBeenCalledWith(true, ['pulse.example', 'umbrel.local'], false));
  });

  it('offers no loopback address as a name', async () => {
    renderPanel('agents');
    await screen.findByText('AA:01');
    expect(window.location.hostname).toBe('localhost');
    expect(screen.queryByRole('button', { name: /Add localhost/ })).toBeNull();
  });

  it('offers the address the browser is using', async () => {
    const dom = (globalThis as unknown as { jsdom: { reconfigure: (o: { url: string }) => void } }).jsdom;
    const before = window.location.href;
    dom.reconfigure({ url: 'http://umbrel.local/wallet/settings/mcp/certificates' });
    try {
      renderPanel('agents');
      fireEvent.click(await screen.findByRole('button', { name: 'Add umbrel.local' }));
      expect(screen.queryByRole('button', { name: 'Add umbrel.local' })).toBeNull();
      fireEvent.click(screen.getByRole('button', { name: 'Save names' }));
      await waitFor(() => expect(api.setMCPTLS).toHaveBeenCalledWith(true, ['pulse.example', 'umbrel.local'], false));
    } finally {
      dom.reconfigure({ url: before });
    }
  });

  it('switches the bridge on with its other settings unchanged', async () => {
    const current = {
      enabled: true,
      token: '',
      tokenSet: true,
      mode: 'approval' as const,
      perCallCapDcr: 0.1,
      perDayCapDcr: 1,
      allowedBots: ['b'.repeat(64)],
      allowedIps: ['192.0.2.1'],
      approvalTimeoutSecs: 120,
      tipWaitSecs: 180,
      tls: false,
      tlsHosts: [],
    };
    br.getBrMcpSettings.mockResolvedValue(current);
    br.setBrMcpSettings.mockResolvedValue({ ...current, tls: true, cert: cert('CC:03') });
    renderPanel('bridge');
    fireEvent.click(await screen.findByRole('button', { name: 'Off' }));
    await confirmIn('Turn on TLS');
    await waitFor(() =>
      expect(br.setBrMcpSettings).toHaveBeenCalledWith({
        ...current,
        recycleToken: false,
        tls: true,
        tlsHosts: [],
        renewCert: false,
      }),
    );
    expect(await screen.findByText('CC:03')).toBeTruthy();
    expect(screen.getByRole('button', { name: /Download dcrpulse-brmcp-bridge\.pem/ })).toBeTruthy();
  });
});
