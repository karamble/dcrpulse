// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { useCallback, useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { Download, KeyRound, Plus, RefreshCw, ShieldCheck, X } from 'lucide-react';
import { getMCPSettings, setMCPTLS, type MCPTLS } from '../../services/api';
import { getBrMcpSettings, setBrMcpSettings } from '../../services/bisonrelayApi';
import { Alert } from '../common/Alert';
import { CopyButton } from '../common/CopyButton';
import { useConfirm } from '../common/DialogProvider';
import { Toggle } from './Toggle';
import { apiError } from '../../utils/apiError';
import { downloadBlob } from '../../utils/files';

export type McpSurface = 'agents' | 'bridge';

const surfaces: Record<McpSurface, { name: string; file: string }> = {
  agents: { name: 'the agents MCP server', file: 'dcrpulse-mcp.pem' },
  bridge: { name: 'the BR-MCP bridge', file: 'dcrpulse-brmcp-bridge.pem' },
};

const loadTLS = async (surface: McpSurface): Promise<{ tls: MCPTLS; port: string }> => {
  if (surface === 'agents') {
    const s = await getMCPSettings();
    return { tls: s.tls, port: s.port };
  }
  const s = await getBrMcpSettings();
  return { tls: { enabled: s.tls, hosts: s.tlsHosts, cert: s.cert }, port: s.port };
};

const saveTLS = async (surface: McpSurface, enabled: boolean, hosts: string[], renew: boolean): Promise<MCPTLS> => {
  if (surface === 'agents') return setMCPTLS(enabled, hosts, renew);
  // The bridge keeps TLS among its other settings, so the current ones ride
  // along unchanged.
  const current = await getBrMcpSettings();
  const s = await setBrMcpSettings({ ...current, recycleToken: false, tls: enabled, tlsHosts: hosts, renewCert: renew });
  return { enabled: s.tls, hosts: s.tlsHosts, cert: s.cert };
};

const isLoopback = (h: string) => h === 'localhost' || h === '127.0.0.1' || h === '::1' || h === '[::1]';

// McpCertificates switches TLS for one MCP listener and hands out its
// certificate: names it covers, fingerprint, download, and the client line.
export const McpCertificates = ({ surface }: { surface: McpSurface }) => {
  const confirm = useConfirm();
  const { name, file } = surfaces[surface];
  const [tls, setTls] = useState<MCPTLS | null>(null);
  const [port, setPort] = useState('');
  const [hosts, setHosts] = useState<string[]>([]);
  const [newHost, setNewHost] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [needsAppPassword, setNeedsAppPassword] = useState(false);

  const show = (t: MCPTLS) => {
    setTls(t);
    setHosts(t.hosts ?? []);
  };

  const refresh = useCallback(async () => {
    try {
      const loaded = await loadTLS(surface);
      setPort(loaded.port);
      show(loaded.tls);
      setNeedsAppPassword(false);
    } catch (e) {
      const res = (e as { response?: { status?: number; headers?: Record<string, string> } }).response;
      if (res?.status === 401 && res.headers?.['x-dashboard-auth'] === 'password-required') {
        setNeedsAppPassword(true);
        return;
      }
      setError(apiError(e, 'Failed to read the TLS settings'));
    }
  }, [surface]);

  useEffect(() => {
    refresh();
  }, [refresh]);

  const apply = async (enabled: boolean, nextHosts: string[], renew = false) => {
    setBusy(true);
    setError(null);
    try {
      show(await saveTLS(surface, enabled, nextHosts, renew));
    } catch (e) {
      setError(apiError(e, 'Failed to update TLS'));
      refresh();
    } finally {
      setBusy(false);
    }
  };

  if (needsAppPassword) {
    return (
      <Alert tone="warning" size="lg" title="Set a dashboard app password first">
        <p>MCP settings need a logged-in session. Set an app password under Settings &gt; Security.</p>
        <Link
          to="/wallet/settings/security"
          className="mt-3 inline-flex items-center gap-2 px-3 py-2 rounded-lg bg-gradient-primary text-white font-semibold text-sm"
        >
          <KeyRound className="h-4 w-4" />
          Set app password
        </Link>
      </Alert>
    );
  }

  if (!tls) {
    return error ? <Alert tone="error">{error}</Alert> : <div className="text-muted-foreground">Loading...</div>;
  }

  const switchTLS = async (next: boolean) => {
    const ok = await confirm({
      title: next ? 'Turn on TLS?' : 'Turn off TLS?',
      body: next
        ? `Agents then reach ${name} at https:// instead of http://, and they must trust its certificate. Every client already set up, demarchy included, stops connecting until you change its URL and install the certificate.`
        : `Agents then reach ${name} at http:// again, and the bearer token travels unencrypted. Every client set up for https:// stops connecting until you change its URL.`,
      confirmLabel: next ? 'Turn on TLS' : 'Turn off TLS',
      tone: next ? 'default' : 'danger',
    });
    if (ok) apply(next, hosts);
  };

  const addHost = (h: string) => {
    const v = h.trim().toLowerCase();
    if (!v || hosts.includes(v)) return;
    setHosts([...hosts, v]);
    setNewHost('');
  };

  const renew = async () => {
    const ok = await confirm({
      title: 'Issue a new certificate?',
      body: 'The current certificate stops working at once. Every agent has to install the new file before it can connect again.',
      confirmLabel: 'New certificate',
      tone: 'danger',
    });
    if (ok) apply(true, hosts, true);
  };

  const browserHost = window.location.hostname;
  const suggest = browserHost && !isLoopback(browserHost) && !hosts.includes(browserHost.toLowerCase());
  const hostsChanged = hosts.join(',') !== (tls.hosts ?? []).join(',');
  const cert = tls.cert;
  const clientLine = `NODE_EXTRA_CA_CERTS=/path/to/${file} claude`;

  return (
    <div className="p-6 rounded-xl bg-gradient-card backdrop-blur-sm border border-border/50 space-y-4">
      <div className="flex items-center gap-2">
        <ShieldCheck className="h-5 w-5 text-primary" />
        <h3 className="text-lg font-semibold">TLS certificate</h3>
      </div>
      <p className="text-sm text-muted-foreground">
        Serve {name} over HTTPS, so the bearer token is encrypted on the way from the agent. The
        certificate is self-signed with P-521 and valid for ten years; agents trust it by installing
        the file below. The bearer token stays the agent&apos;s credential.
      </p>

      <Toggle
        label="TLS"
        description={
          tls.enabled
            ? `On. Agents connect to https://<address>:${port}.`
            : `Off. Agents connect to http://<address>:${port}.`
        }
        checked={tls.enabled}
        disabled={busy}
        onChange={switchTLS}
      />

      <div className="space-y-2">
        <span className="font-medium block">Names agents dial</span>
        <span className="text-sm text-muted-foreground block">
          The certificate always covers localhost. Add every other name or address agents use to reach
          this machine, such as its LAN address, a VPN address or a DNS name. A name it does not cover yet
          gets a new certificate.
        </span>
        <div className="flex flex-wrap gap-2">
          {hosts.map((h) => (
            <span key={h} className="inline-flex items-center gap-1 px-2 py-1 rounded bg-muted/20 text-xs font-mono">
              {h}
              <button
                type="button"
                onClick={() => setHosts(hosts.filter((x) => x !== h))}
                className="text-muted-foreground hover:text-foreground"
                aria-label={`Remove ${h}`}
              >
                <X className="h-3 w-3" />
              </button>
            </span>
          ))}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <input
            type="text"
            value={newHost}
            onChange={(e) => setNewHost(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter') addHost(newHost);
            }}
            placeholder="umbrel.local or 192.168.1.20"
            aria-label="Name or address"
            className="flex-1 min-w-[12rem] px-3 py-1.5 rounded-lg bg-background border border-border text-sm font-mono"
          />
          <button
            type="button"
            onClick={() => addHost(newHost)}
            className="inline-flex items-center gap-1 px-3 py-1.5 rounded-lg text-sm bg-muted/20 hover:bg-muted/30"
          >
            <Plus className="h-4 w-4" />
            Add
          </button>
          {suggest && (
            <button
              type="button"
              onClick={() => addHost(browserHost)}
              className="inline-flex items-center gap-1 px-3 py-1.5 rounded-lg text-sm bg-muted/20 hover:bg-muted/30"
            >
              <Plus className="h-4 w-4" />
              Add {browserHost}
            </button>
          )}
          {hostsChanged && (
            <button
              type="button"
              onClick={() => apply(tls.enabled, hosts)}
              disabled={busy}
              className="px-3 py-1.5 rounded-lg text-sm bg-gradient-primary text-white font-semibold disabled:opacity-50"
            >
              Save names
            </button>
          )}
        </div>
      </div>

      {error && <Alert tone="error">{error}</Alert>}

      {tls.enabled && cert && (
        <div className="space-y-3 p-3 rounded-lg bg-muted/10 border border-border/50">
          <div className="grid grid-cols-[auto,1fr] gap-x-4 gap-y-1 text-sm">
            <span className="text-muted-foreground">SHA-256</span>
            <span className="flex items-start gap-1 min-w-0">
              <code className="font-mono text-xs break-all">{cert.fingerprint}</code>
              <CopyButton text={cert.fingerprint} iconOnly />
            </span>
            <span className="text-muted-foreground">Valid until</span>
            <span>{new Date(cert.notAfter).toLocaleDateString()}</span>
            <span className="text-muted-foreground">Covers</span>
            <span className="font-mono text-xs break-all">{[...cert.dnsNames, ...cert.ips].join(', ')}</span>
          </div>
          <div className="flex flex-wrap gap-2">
            <button
              type="button"
              onClick={() => downloadBlob(cert.pem, file, 'application/x-pem-file')}
              className="inline-flex items-center gap-2 px-3 py-1.5 rounded-lg text-sm bg-gradient-primary text-white font-semibold"
            >
              <Download className="h-4 w-4" />
              Download {file}
            </button>
            <button
              type="button"
              onClick={renew}
              disabled={busy}
              className="inline-flex items-center gap-2 px-3 py-1.5 rounded-lg text-sm bg-muted/20 hover:bg-muted/30 disabled:opacity-50"
            >
              <RefreshCw className="h-4 w-4" />
              New certificate
            </button>
          </div>
          <div className="space-y-1 text-sm">
            <span className="text-muted-foreground block">
              Start Claude Code with the certificate trusted, and add the server with its https:// URL:
            </span>
            <span className="flex items-start gap-1">
              <code className="font-mono text-xs break-all">{clientLine}</code>
              <CopyButton text={clientLine} iconOnly />
            </span>
          </div>
        </div>
      )}

      <p className="text-xs text-muted-foreground">
        Backups of the app&apos;s data include the certificate. Restored on another machine, it does not
        cover that machine&apos;s address: add the address here and install the new file in your agents.
      </p>
    </div>
  );
};
