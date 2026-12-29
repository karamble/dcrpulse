# TrueNAS Package

`dcrpulse-truenas/` holds the **TrueNAS SCALE app** for Decred Pulse, written for
the [TrueNAS community apps catalog](https://github.com/truenas/apps) (the
`community` train).

It deploys the full Decred Pulse stack as seven containers behind a single web
dashboard, plus a one-shot permissions container from the TrueNAS app library:

| Container | Role |
|-----------|------|
| `dcrd` | Decred full node (blockchain sync, P2P, RPC) |
| `dcrwallet` | HD wallet with staking / mixing support |
| `dcrlnd` | Lightning Network node |
| `brclientd` | Bison Relay client (encrypted messaging) |
| `dcrdex` | Decentralized exchange client |
| `dashboard` | Web UI / block explorer (the portal) |
| `tor` | Optional Tor SOCKS proxy for the stack |

All images are pulled from GitHub Container Registry (`ghcr.io/karamble/dcrpulse-*`);
nothing is built on the TrueNAS host.

## Layout

This is the native TrueNAS app format (not a runnable `docker-compose.yml` like the
ZimaOS / Umbrel packaging). The compose file is a Jinja2 template that the TrueNAS
renderer turns into a real compose file using the values the user picks in the UI.

```
dcrpulse-truenas/
├── app.yaml                       # App metadata (versions, maintainer, icon, ...)
├── item.yaml                      # Catalog entry (category, tags, icon)
├── ix_values.yaml                 # Static values: container images + constants
├── questions.yaml                 # The configuration form shown in the TrueNAS UI
├── README.md                      # The catalog README shown in the TrueNAS UI
└── templates/
    ├── docker-compose.yaml        # Jinja2 template (uses the ix-lib render API)
    └── test_values/
        └── basic-values.yaml      # CI test scenario
```

`templates/library/` (the rendering library) is not vendored here: the catalog's
`ci.py` copies the library version named by `lib_version` in `app.yaml` (`2.4.0`)
and keeps `lib_version_hash` and `item.yaml` current.

## Images

`ix_values.yaml` pins every image as `version@digest`, the form the catalog uses. The
dashboard is the main image under the key `image`: the catalog's update bot takes
`app_version` from that key. The other images are `<service>_image`. Each daemon image
carries the upstream version it runs (dcrd and dcrwallet `2.1.7`, dcrlnd `0.8.1`,
dcrdex `1.0.6`, brclientd `0.3.1`, tor `0.4.9.11`) and the dashboard the Decred Pulse
version.

## Configuration

The TrueNAS UI exposes:

- The RPC credentials are not asked for: the template uses the user name `decred` and
  generates a separate password for `dcrd`, `dcrwallet` and `dcrdex`. They are used
  between the containers only.
- **Transaction index** (`--txindex`) - on by default, required for the block explorer.
- **Allowed hosts**, a list of extra host names for the dashboard (`DASHBOARD_ALLOWED_HOSTS`), for opening it under a
  DNS name such as `truenas.lan`; IP addresses and `.local` names work without it.
- **Additional environment variables** for the dashboard, as in other catalog apps.
- **Web UI port** (default `30726`) and **dcrd P2P port** (default `30728`).
- **Agents MCP port** (default `30729`) and **Bison Relay MCP bridge port** (default `30730`).
  Neither is published by default: set the port to published in the app's form and
  switch MCP on in the dashboard.
- Each of the four services listens inside its container on the port set in the form,
  so the dashboard shows the ports clients connect to.
- **Storage** - eight datasets (dcrd, dcrwallet, control, dcrlnd, brclientd, dcrdex,
  dashboard, tor), each selectable as an automatically created ixVolume or an existing
  host path, plus the catalog's additional storage list.
- Standard **networks**, **labels** and **resource limits**.

## Security / runtime notes

- All containers run as a non-root user/group (`1000:1000`); a permissions init
  container fixes dataset ownership on first start.
- Every service has its own dataset, mounted at its own path under `/app-data`. A
  container mounts its own dataset read-write and only the others it reads, read-only:
  the `dcrd` dataset for the RPC certificate and the `control` dataset for the settings
  the dashboard writes.
- Every container has a health check. Tor is checked on its SOCKS port and the dashboard
  over HTTP. The five daemons are checked by the `healthcheck` command of their image.
  It passes while a daemon is idle on purpose (no wallet yet, SPV mode), answers on
  its port or has been up for 30 seconds, and fails for a daemon that keeps exiting.
  TrueNAS shows the app as deploying until every container is healthy.
- The dashboard web port and the dcrd P2P port are published, the two MCP ports only
  when you publish them; all
  inter-service RPC stays on the app's internal Docker network.
- Initial blockchain sync can take several hours and needs around 30 GB of disk space.

## Testing locally

With Docker available, from a checkout of the
[truenas/apps](https://github.com/truenas/apps) repo (copy `dcrpulse-truenas/` to
`ix-dev/community/dcrpulse/` first):

```bash
# Render only (no deploy)
./.github/scripts/ci.py --app dcrpulse --train community \
  --test-file basic-values.yaml --render-only=true --skip-metadata

# Full deploy: waits until every container is healthy, then cleans up
./.github/scripts/ci.py --app dcrpulse --train community \
  --test-file basic-values.yaml --skip-metadata
```

`--skip-metadata` is needed outside a catalog submission: the metadata step accepts
icon and screenshot URLs only on TrueNAS's own media host.

## Submitting to the TrueNAS catalog

1. Open an issue on [truenas/apps](https://github.com/truenas/apps/issues) to discuss
   the addition, then fork the repo.
2. Copy `dcrpulse-truenas/` to `ix-dev/community/dcrpulse/`.
3. Run `ci.py` (above) to generate `templates/library/`, `item.yaml` and
   `lib_version_hash`, and to validate the render.
4. Open a PR against `truenas/apps` following its
   [CONTRIBUTIONS.md](https://github.com/truenas/apps/blob/master/CONTRIBUTIONS.md).
   The icon and screenshots in [`store-assets/`](../../store-assets/) are provided to
   the reviewer for upload to the TrueNAS CDN.
