# Decred Pulse for ZimaOS

This directory holds the ZimaOS app for Decred Pulse: one `docker-compose.yml`
with the app's store metadata in its top-level `x-casaos` block. It follows the
[ZimaOS AppStore](https://github.com/IceWhaleTech/CasaOS-AppStore) format, which
CasaOS reads as well.

## Services

| Service | Role |
|---------|------|
| `init` | One-shot: creates the app folders, hands them to uid 1000 and writes the RPC credentials |
| `dcrd` | Decred full node with transaction indexing |
| `dcrwallet` | Wallet (multi-wallet, staking, mixing) |
| `dcrlnd` | Lightning node, idle until Lightning is set up |
| `brclientd` | Bison Relay client, idle until Bison Relay is set up |
| `dcrdex` | DCRDEX client (bisonw) |
| `dashboard` | Web UI and the agents MCP server |
| `tor` | Optional Tor proxy for the stack |

All images come from GitHub Container Registry (`ghcr.io/karamble/dcrpulse-*`),
pinned by digest.

## Data and credentials

Everything lives under `/DATA/AppData/$AppID/`, one folder per service plus
`control/` and `secrets/`. On first start `init` writes random RPC credentials
to `secrets/rpc.env` (mode 0600). dcrd, dcrwallet, bisonw and the dashboard read
that file when they start, so every install has its own credentials and the RPC
ports are never published.

ZimaOS expands variables in the compose file twice, so the file uses no
variable other than `$AppID`, and its scripts and health checks use none.

## Ports

| Host port | Purpose |
|-----------|---------|
| 8735 | Web UI |
| 9108 | Decred peer-to-peer |
| 8750 | Agents MCP server, silent until switched on in Settings > MCP |
| 8751 | Bison Relay MCP bridge, silent until switched on in Bison Relay > Settings > MCP |

## Host names

The dashboard answers to IP addresses and `.local` names. To open it under
another name, such as `zimaos.lan` from your router, put that name into
`DASHBOARD_ALLOWED_HOSTS` in the app's settings (comma separated).

## Store assets

The icon and screenshots come from [`../store-assets/`](../store-assets/).

## Checking the file

```bash
AppID=dcrpulse docker compose -f docker-compose.yml config -q
```

The AppStore repository's validator (`.github/actions/validate-compose`) checks
the top-level `name`, `x-casaos.id` and the same `docker compose config`.
