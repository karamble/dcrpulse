# System Architecture

Technical overview of Decred Pulse architecture, component design, data flow, and integration patterns.

## High-Level Architecture

The React frontend is built to static files and embedded into the Go binary, so a
single "dashboard" service serves both the user interface and the JSON API on one
port (8080). It talks to a set of Decred daemons over their respective RPC
interfaces, all on a private Docker bridge network. An optional Tor proxy routes
outbound daemon traffic when enabled.

```
┌──────────────────────────────────────────────────────────────────┐
│                          User's Browser                          │
│                          (React SPA)                             │
└──────────────────────┬───────────────────────────────────────────┘
                       │ HTTP/JSON + WebSocket (same origin)
                       │
┌──────────────────────▼───────────────────────────────────────────┐
│                  dashboard (Go, Port 8080)                       │
│        Serves embedded React UI  +  /api JSON endpoints          │
│  ┌──────────────┬──────────────┬──────────────┬───────────────┐ │
│  │   Handlers   │   Services   │     RPC      │  Middleware   │ │
│  └──────────────┴──────────────┴──────────────┴───────────────┘ │
│  agents MCP :8090 (off by default, bearer token)                 │
└───┬──────────┬──────────┬──────────┬──────────┬──────────────────┘
    │ JSON-RPC │ JSON-RPC │  gRPC    │  HTTPS   │  HTTPS
    │          │  + gRPC  │          │  + WSS   │  + WSS
┌───▼────┐ ┌───▼──────┐ ┌─▼──────┐ ┌─▼────────┐ ┌─▼──────────┐
│  dcrd  │ │dcrwallet │ │ dcrlnd │ │brclientd │ │  dcrdex    │
│ 9108/  │ │ 9110 RPC │ │ 10009  │ │7676 setup│ │ (bisonw)   │
│ 9109   │ │ 9111 grpc│ │ gRPC   │ │7677 stat │ │ 5757/5758  │
└───┬────┘ └──────────┘ └────────┘ └──────────┘ └────────────┘
    │                                BR bridge MCP :8891
    │ Decred P2P Protocol (Port 9108) (off by default)
    │
┌───▼─────────────────────┐        ┌─────────────────────────┐
│   Decred Network        │        │   tor (SOCKS 9050,      │
│   (Global P2P)          │        │   control 9051)         │
└─────────────────────────┘        └─────────────────────────┘
```

All daemons depend, directly or indirectly, on dcrd being healthy. dcrwallet
backs dcrlnd and dcrdex; brclientd builds on dcrlnd. The dashboard reaches every
daemon by its service name on the bridge network.

---

## Component Overview

### Frontend (React + TypeScript)

**Purpose**: User interface for monitoring and managing a Decred node, wallet,
Lightning, Bison Relay, and DCRDEX

**Technology Stack**:
- **Framework**: React 18
- **Language**: TypeScript
- **Build Tool**: Vite
- **Styling**: Tailwind CSS (CSS-variable theming)
- **HTTP Client**: Axios (plus native fetch for some streams)
- **Icons**: Lucide React
- **Routing**: React Router DOM

**Architecture Pattern**: Component-based with a service layer

**Location**: `dashboard/web/src/`

**Build output**: `dashboard/web/dist/`. This directory is copied into the Go
build (`dashboard/cmd/dcrpulse/web/dist`) and embedded into the binary via
`go:embed`. There is no separate frontend container and no separate frontend
port in production - the Go binary serves the built SPA.

---

### Backend (Go API)

**Purpose**: Bridge between the frontend and the Decred RPC services; also serves
the embedded frontend

**Technology Stack**:
- **Language**: Go (module floor 1.26; images build with 1.27)
- **Router**: Gorilla Mux
- **RPC Client**: dcrd rpcclient v8 (plus dcrwallet gRPC and dcrlnd gRPC)
- **WebSockets**: Gorilla WebSocket
- **Concurrency**: Goroutines and channels

**Architecture Pattern**: Layered architecture (Handlers -> Services -> RPC)

**Location**: `dashboard/internal/` (handlers, services, rpc, config, middleware,
auth, types, utils, timestamp, dexassets) and `dashboard/cmd/dcrpulse/main.go`
for the entry point. Shared helper packages live under `dashboard/pkg/`.

---

### dcrd (Decred Node)

**Purpose**: Full Decred blockchain node

**Functionality**:
- Blockchain synchronization
- P2P networking
- Block validation
- Transaction relay
- RPC interface (consumed by the dashboard, dcrwallet, and tooling)

**Built From**: Official dcrd source (GitHub)

**Version**: Pinned via the `DCRD_VERSION` build arg (default: `release-v2.1.7`)

---

### dcrwallet (Decred Wallet)

**Purpose**: HD wallet for managing DCR and tickets

**Functionality**:
- HD wallet management
- Transaction creation/signing
- Ticket purchasing/voting
- Address generation
- Balance tracking

**Built From**: Official dcrwallet source (GitHub)

**Interfaces**: JSON-RPC (9110) and gRPC (9111, used for streaming sync/rescan)

---

### dcrlnd (Lightning)

**Purpose**: Decred Lightning Network daemon

**Functionality**:
- Lightning channels (open/close, balances)
- Payments and invoices
- Channel and graph queries

**Interface**: gRPC (10009), backed by dcrwallet's gRPC. Powers the Lightning
section of the dashboard.

---

### brclientd (Bison Relay)

**Purpose**: Headless Bison Relay client daemon

**Functionality**:
- Encrypted messaging, group chats, and posts over the relay
- File transfers, paid content, pages/storefront
- Realtime voice/text (RTDT) session control

**Interfaces**: clientrpc (7676) and a status server (7677). The dashboard
prefers the status-server REST endpoints; brclientd builds on dcrlnd for LN
payments.

---

### dcrdex / bisonw (DEX)

**Purpose**: Decred DEX client (bisonw) run backend-only (no built-in web UI)

**Functionality**:
- Order placement and trade lifecycle
- Multi-asset wallets
- Market-maker bot management

**Interfaces**: RPC (5757) and a WebSocket feed (5758). The dashboard renders a
native full-width DEX experience against these.

---

### tor (Proxy)

**Purpose**: Optional Tor proxy for outbound daemon traffic and onion services

**Interfaces**: SOCKS proxy (9050) and control port (9051). Toggled at runtime;
when enabled, daemons route through it via the `TOR_PROXY_IP`/`TOR_PROXY_PORT`
environment variables.

---

## Data Flow

### Node Dashboard Data Flow

```
┌─────────────┐
│   Browser   │
└──────┬──────┘
       │ 1. GET /api/dashboard
       │
┌──────▼───────────────────────────────────────────────┐
│            dashboard (backend)                       │
│                                                      │
│  2. GetDashboardDataHandler                          │
│         └─► 3. services.FetchDashboardData()         │
│                  │                                   │
│                  │  builds one chainSnapshot, then   │
│                  │  runs seven sections CONCURRENTLY │
│                  │                                   │
│                  ├─► nodeStatus                      │
│                  ├─► blockchainInfo                  │
│                  ├─► networkInfo                     │
│                  ├─► peers                           │
│                  ├─► supplyInfo                      │
│                  ├─► stakingInfo                     │
│                  └─► mempoolInfo                     │
│                                                      │
│  4. A section that fails is named in Degraded[]      │
│     (fixed order, not completion order) and the      │
│     rest of the page still renders.                  │
│  5. getblockchaininfo backs four sections, so a      │
│     transport failure there is reported as a         │
│     daemon error instead of zeroed sections.         │
│  6. Return JSON response                             │
└──────┬───────────────────────────────────────────────┘
       │
       │ 7. Response (JSON, possibly with Degraded[])
       │
┌──────▼──────┐
│   Browser   │
│             │
│ 8. Update   │
│    UI       │
└─────────────┘
```

The snapshot is shared so the sections that need the same `getblockchaininfo`
or block data pay for one RPC between them, not one each.

Node sync progress is additionally pushed over a WebSocket
(`/api/node/sync/stream`) and refreshed on dcrd block-connected notifications
rather than a fixed poll interval.

---

### Wallet Dashboard Data Flow

```
┌─────────────┐
│   Browser   │
└──────┬──────┘
       │ 1. GET /api/wallet/dashboard
       │
┌──────▼───────────────────────────────────────────────┐
│            dashboard (backend)                       │
│                                                      │
│  2. GetWalletDashboardHandler                        │
│       refuses early if dcrd is in initial block      │
│       download or still starting (503 with the       │
│       poller's own note)                             │
│                                                      │
│  3. FetchWalletStatus()  - sequential; an error      │
│       here aborts the whole request                  │
│                                                      │
│  4. then THREE goroutines, concurrently:             │
│         ├─► fetchAccountInfo()   ┐ share one         │
│         ├─► fetchAllAccounts()   ┘ memoized          │
│         │        getbalance, so both read the        │
│         │        same block                          │
│         └─► FetchWalletStakingInfo()  (optional)     │
│                 ├─► wallet.GetStakeInfo()            │
│                 ├─► dcrd.GetStakeDifficulty()        │
│                 └─► dcrd.EstimateStakeDiff()         │
│                                                      │
│     A failure in any of the three is logged and      │
│     folded into zero values; the page still renders. │
│                                                      │
│  5. ctx.Err() checked last: a fetch cut short by     │
│     the deadline returns the data AND an error, so   │
│     the handler answers 408 rather than 200 with     │
│     zeroed balances.                                 │
└──────┬───────────────────────────────────────────────┘
       │
       │ 6. Response (JSON), or 408 on timeout
       │
┌──────▼──────┐
│   Browser   │
│             │
│ 7. Update   │
│    UI, or   │
│    keep the │
│    last good│
│    data on  │
│    a 408    │
└─────────────┘
```

---

### Xpub Import & Rescan Flow

```
┌─────────────┐
│   Browser   │
└──────┬──────┘
       │ 1. POST /api/wallet/importxpub   (rate limited 1 / 30s)
       │    Body: {xpub, accountName, accountIndex?}
       │
┌──────▼───────────────────────────────────────────────┐
│            dashboard (backend)                       │
│                                                      │
│  2. ImportXpubHandler validates SYNCHRONOUSLY and    │
│     rejects before any work starts:                  │
│       400 name missing / too long / reserved,        │
│           accountIndex out of BIP44 range            │
│       409 index already imported, name taken,        │
│           xpub already imported                      │
│                                                      │
│  3. Answers 200 immediately, then in a goroutine:    │
│       ├─► importxpub      (JSON-RPC to dcrwallet)    │
│       ├─► record the BIP44 index for the new account │
│       ├─► discoverusage   (JSON-RPC)                 │
│       └─► startRescanViaGrpc(0)                      │
└──────┬───────────────────────────────────────────────┘
       │
       │ 4. Response: {success, message}
       │
┌──────▼──────┐
│   Browser   │
│             │
│ 5. One-shot │
│    GET      │
│    /api/    │
│    wallet/  │
│    sync-    │
│    progress │
│    on mount │
│             │
│ 6. Then     │
│    opens    │
│    the      │
│    WebSocket│
└──────┬──────┘
       │  ws /api/wallet/grpc/stream-rescan
       │  (server pushes the current snapshot on connect)
       │
┌──────▼───────────────────────────────────────────────┐
│            dashboard (backend)                       │
│                                                      │
│  7. dcrwallet's gRPC sync notifications arrive and   │
│     ApplyRpcSyncNotification updates one in-memory   │
│     SyncSnapshot: phase, peer count, cfilter and     │
│     header counts, rescan height, last error.        │
│                                                      │
│  8. Both the WebSocket and GetSyncProgressHandler    │
│     read that same snapshot. Nothing parses a log.   │
└──────┬───────────────────────────────────────────────┘
       │
       │ 9. Frames: {phase, isRescanning, progress, ...}
       │
┌──────▼──────┐
│   Browser   │
│             │
│ 10. Update  │
│     progress│
│     bar,    │
│     until   │
│     phase   │
│     reads   │
│     synced  │
└─────────────┘
```

Progress is snapshot-driven end to end: there is no log-scraping path and no
staleness timer. A rescan that has finished simply stops producing
notifications and the phase settles on `synced`.

---

## Backend Layer Architecture

### Layer 1: Handlers (`dashboard/internal/handlers/`)

**Responsibility**: HTTP request handling and response formatting

**Files**: One file per feature area, for example `node.go`, `wallet.go`,
`lightning.go`, `bisonrelay*.go`, `dcrdex*.go`, `explorer.go`, `treasury.go`,
`auth.go`, `tor.go`, `timestamp.go`.

**Functions**:
- Parse HTTP requests
- Validate input
- Call service layer
- Format JSON responses (or upgrade to WebSocket/SSE for streams)
- Handle errors

**Example**:
```go
func GetDashboardDataHandler(w http.ResponseWriter, r *http.Request) {
    // Call service layer
    data, err := services.FetchDashboardData()
    if err != nil {
        http.Error(w, err.Error(), http.StatusInternalServerError)
        return
    }

    // Return JSON
    w.Header().Set("Content-Type", "application/json")
    json.NewEncoder(w).Encode(data)
}
```

---

### Layer 2: Services (`dashboard/internal/services/`)

**Responsibility**: Business logic and RPC orchestration

**Files**: Feature-oriented files (node, wallet, staking, governance, lightning,
bisonrelay, dcrdex, treasury, explorer, and the wallet sync supervisor among
others).

**Functions**:
- Make RPC/gRPC calls
- Process/transform data (atoms-to-DCR conversion happens here, not the frontend)
- Aggregate multiple RPC responses
- Handle concurrency and long-lived streams
- Error handling

**Example**:
```go
func FetchDashboardData() (*types.DashboardData, error) {
    ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
    defer cancel()

    // Concurrent RPC calls
    results := make(chan result, 5)

    go fetchNodeStatus(ctx, results)
    go fetchBlockchainInfo(ctx, results)
    go fetchPeers(ctx, results)
    // ... more goroutines

    // Aggregate results
    return aggregateResults(results), nil
}
```

---

### Layer 3: Types (`dashboard/internal/types/`)

**Responsibility**: Data structure definitions

**Files**: `node.go`, `wallet.go`, `staking.go`, `governance.go`, `lightning.go`,
`explorer.go`, `treasury.go`, `settings.go`, `themes.go`, `tor.go`,
`wallet_loader.go`.

**Structures**:
```go
type DashboardData struct {
    NodeStatus     NodeStatus
    BlockchainInfo BlockchainInfo
    NetworkInfo    NetworkInfo
    Peers          []Peer
    MempoolInfo    MempoolInfo
    SupplyInfo     SupplyInfo
    StakingInfo    StakingInfo
    LastUpdate     time.Time
}
```

---

### Layer 4: RPC Clients (`dashboard/internal/rpc/`)

**Responsibility**: RPC/gRPC connection management for every daemon

**Files**: `client.go` (dcrd + dcrwallet), `dcrd_notify.go` (dcrd notification
websocket), `dcrlnd_client.go`, `brclientd_client.go`, `brclientd_ws.go`,
`dcrdex_client.go`, and `tlspin.go` (certificate pinning).

**Functions**:
- Initialize RPC/gRPC connections (lazily for daemons that generate certs on
  first run)
- Maintain connection state and reconnect
- Provide client instances to the service layer

**Global Variables**:
```go
var (
    NodeClient   *rpcclient.Client  // dcrd RPC
    WalletClient *rpcclient.Client  // dcrwallet RPC
)
```

Clients are initialized in `main.go` from environment variables, and re-dialed on
demand (for example after a wallet switch or once a locked daemon is unlocked).

---

### Layer 5: Config, Middleware, Auth, Utilities

**`dashboard/internal/config/`** - per-wallet and global configuration, data
paths, and the active-wallet pointer.

**`dashboard/internal/middleware/`** (`security.go`) - `SecurityHeaders` (CSP and
hardening headers), `RequireSameOrigin`, `LimitJSONBody`, and `RateLimit`.

**`dashboard/internal/auth/`** (`auth.go`) - the optional app-password gate and
its `RequireAuth` middleware (off by default; pass-through when disabled).

**`dashboard/internal/utils/`** (`formatters.go`) - formatting helpers (DCR
amounts, byte sizes, durations).

**`dashboard/internal/timestamp/`** - dcrtime timestamp worker. **`dexassets/`** -
generated DEX asset catalog. **`dashboard/pkg/`** - shared helpers (`bisonw`,
`exchangerate`).

---

## Frontend Architecture

### Component Structure

The frontend is a single-page app routed by React Router. Top-level pages live in
`dashboard/web/src/pages/`, reusable and feature components in
`dashboard/web/src/components/` (grouped by area: `accounts/`, `alerts/`,
`auth/`, `bisonrelay/`, `common/`, `dex/`, `explorer/`, `governance/`,
`lightning/`, `onchain/`, `privacy/`, `settings/`, `staking/`, `timestamp/`,
`wallet/`), and API integration in `dashboard/web/src/services/`.

```
src/
├── App.tsx                   # Routes + layout shell
├── main.tsx                  # Entry point
│
├── pages/                    # Page-level components (20 files)
│   ├── NodeDashboard.tsx    # Node monitoring (route: /)
│   ├── WalletDashboard.tsx  # Wallet hub (route: /wallet)
│   ├── WalletSelection.tsx  # Multi-wallet picker
│   ├── AccountsPage.tsx     # Accounts
│   ├── StakingPage.tsx      # Staking (sub-tabs)
│   ├── GovernancePage.tsx   # Consensus/Treasury/Proposals
│   ├── GovernanceDashboard.tsx # Treasury (route: /treasury)
│   ├── LightningPage.tsx    # Lightning (sub-tabs)
│   ├── PrivacyPage.tsx      # Mixer / privacy
│   ├── TimestampPage.tsx    # dcrtime timestamping
│   ├── VerifyTimestampPage.tsx # Standalone proof verification
│   ├── ExplorerLanding.tsx  # Block explorer
│   ├── BlockDetail.tsx MempoolView.tsx AddressView.tsx
│   ├── TransactionDetail.tsx OnChainTransactions.tsx
│   ├── DexPage.tsx          # DCRDEX (route: /dex)
│   ├── AlertsPage.tsx       # Alert center
│   └── SettingsPage.tsx     # Settings (sub-tabs)
│
├── components/               # Reusable + feature UI (15 area dirs)
│   ├── Header.tsx           # App header/navigation
│   ├── Footer.tsx           # Daemon version footer
│   ├── wallet/ accounts/ staking/ governance/ privacy/
│   ├── lightning/ dex/ explorer/ onchain/ timestamp/
│   ├── bisonrelay/          # Bison Relay (route: /br)
│   └── alerts/ settings/ auth/ common/
│
├── services/                 # API integration layer
│   ├── api.ts               # Axios client, core API functions
│   ├── lightningApi.ts dcrdexApi.ts bisonrelayApi.ts
│   ├── msigApi.ts explorerApi.ts treasuryApi.ts timestampApi.ts
│   ├── auth.ts socket.ts    # Session + WebSocket helpers
│   └── themes/ tor/         # CSS-variable theming, Tor helpers
│
└── index.css                 # Global styles (Tailwind)
```

Top-level routes (see `App.tsx`): `/` (Node), `/wallet` and its nested sections
(dashboard, accounts, staking, governance, lightning, privacy, timestamp,
transactions, settings, select), `/explorer/*`, `/treasury`, `/br` (Bison Relay),
and `/dex` (DCRDEX).

---

### State Management

**Pattern**: Component-level state with React hooks

**No global state library**: Keep it simple, use props and local/context state

**Data fetching**: `useEffect` + `useState` pattern, with WebSocket/SSE
subscriptions for live data (sync progress, chat, mixer, DEX feeds)

**Example**:
```typescript
const [data, setData] = useState<DashboardData | null>(null);
const [loading, setLoading] = useState(true);
const [error, setError] = useState<string | null>(null);

useEffect(() => {
  const fetchData = async () => {
    try {
      const response = await getDashboardData();
      setData(response);
    } catch (err) {
      setError(err.message);
    } finally {
      setLoading(false);
    }
  };

  fetchData();
  const interval = setInterval(fetchData, 30000); // Auto-refresh
  return () => clearInterval(interval);
}, []);
```

---

### API Service Layer

**File**: `dashboard/web/src/services/api.ts`

**Purpose**: Centralized API communication

**Pattern**: Axios instance with typed responses. The base URL is the relative
path `/api` (same origin as the served SPA), and requests send credentials so the
optional app-password session cookie is included.

**Example**:
```typescript
const api = axios.create({
  baseURL: '/api',
  timeout: 25000,
  withCredentials: true, // send the app-password session cookie (same-origin)
});

export const getDashboardData = async (): Promise<DashboardData> => {
  const response = await api.get<DashboardData>('/dashboard');
  return response.data;
};

export const importXpub = async (xpub: string, accountName: string) => {
  const response = await api.post('/wallet/importxpub', {
    xpub,
    accountName,
  });
  return response.data;
};
```

During local development the Vite dev server (port 3000) proxies `/api` to the Go
backend on `localhost:8080`, so the frontend still uses the same relative path.

---

## Communication Protocols

### Frontend <-> Backend

**Protocol**: HTTP/REST and WebSocket (live streams)

**Format**: JSON

**Method**: Axios / native fetch; Gorilla WebSocket for streams

**Endpoints**: `/api/*`, served from the same origin as the SPA

**Authentication**: Optional app-password gate (`RequireAuth`). Disabled by
default; when enabled, a signed HttpOnly session cookie protects every `/api`
route except the login handshake.

**Origin protection**: `RequireSameOrigin` rejects cross-origin state-changing
requests and read requests that a browser marks as cross-site; WebSocket
upgrades use the same host check.

---

### Backend <-> dcrd

**Protocol**: JSON-RPC over HTTPS (plus a notification WebSocket)

**Port**: 9109 (RPC); 9108 is dcrd's P2P port

**Authentication**: Username + Password (RPC credentials)

**TLS**: Self-signed certificate (shared via the app-data volume)

**Client**: `github.com/decred/dcrd/rpcclient/v8`

---

### Backend <-> dcrwallet

**Protocol**: JSON-RPC over HTTPS (9110) and gRPC (9111, for streaming)

**Authentication**: Username + Password (separate credentials)

**TLS**: Self-signed certificate

**Client**: `github.com/decred/dcrd/rpcclient/v8` (wallet mode) and a gRPC client

---

### Backend <-> dcrlnd / brclientd / dcrdex

**dcrlnd**: gRPC on 10009, authenticated with TLS cert + macaroon.

**brclientd**: clientrpc (7676) and status server (7677) over mutually
authenticated TLS; the dashboard prefers the status-server REST endpoints.

**dcrdex (bisonw)**: RPC on 5757 and a WebSocket feed on 5758, both over TLS with
credentials. Certificates are generated by each daemon on first run and pinned by
the dashboard (`rpc/tlspin.go`).

Most DEX calls go over one of those two transports, but bisonw's market-maker
routes for a bot that is already running take a **config file path on the
daemon's own filesystem** rather than a config. Two paths carry them, and both
are couplings worth knowing about:

- Read-only queries (`mmavailablebalances`) name bisonw's own market-maker
  config. supervisor.sh passes `--appdata` and no `--botConfigPath`, so that
  file is at bisonw's default `<appdata>/<network>/mm_cfg.json`
  (`config.DcrdexMMConfigPath`). The dashboard confirms it exists through its
  read-only mount of the same volume before naming it, so a wrong derivation is
  reported rather than guessed at. Re-verify this on any bisonw version bump.
- A config push cannot use that file: bisonw refuses `updatebotconfig` while the
  bot is running, so nothing can write it. The dashboard stages the one bot's
  config in the shared control directory instead (`config.DcrdexMMUpdateDir`),
  which it mounts read-write and every daemon read-only at the same absolute
  path, and deletes it after the call. bisonw's own config is never written to.

A pushed config applies in memory only. `mm.UpdateRunningBotCfg` takes a
`saveUpdate` flag its body never reads, so the change is lost on restart.

---

### dcrd <-> Decred Network

**Protocol**: Decred P2P wire protocol

**Port**: 9108 (P2P)

**Format**: Binary protocol messages

**Purpose**: Blockchain sync, transaction relay, block propagation

---

## Docker Architecture

### Container Orchestration

**Tool**: Docker Compose

**Network**: Bridge network (`decred-network`)

**Services**: `dcrd`, `dcrwallet`, `dcrlnd`, `brclientd`, `dcrdex`, `tor`, and
`dashboard`. The dashboard is the only service that publishes a user-facing port
(8080) and serves both the UI and the API.

**Volumes** (named, host-pathable via env):
- `app-data` - shared daemon data (dcrd chain, dcrwallet, dcrd rpc cert), mounted
  read-write by the daemons that own it and read-only where appropriate
- `dcrlnd-data` - dcrlnd state
- `brclientd-data` - Bison Relay state
- `dcrdex-data` - DEX (bisonw) state
- `dashboard-data` - dashboard config (themes, auth, settings)
- `tor-data` - Tor state and onion keys

dcrd's blockchain is the largest consumer of disk (the mainnet chain is about 30 GB and growing).

---

### Container Dependencies

```
                ┌──────────────┐
                │     tor      │ (depends_on: dcrd started)
                └──────────────┘

┌──────────────┐
│     dcrd     │ (root of the dependency tree; healthcheck-gated)
└──────┬───────┘
       │ service_healthy
   ┌───▼────────┐
   │ dcrwallet  │ (depends_on: dcrd healthy)
   └───┬────────┘
       │ service_healthy
   ┌───▼────────┐
   │  dcrlnd    │ (depends_on: dcrwallet healthy)
   └───┬────────┘
       │ service_started
   ┌───▼────────┐
   │ brclientd  │ (depends_on: dcrlnd started)
   └────────────┘

┌──────────────┐
│   dcrdex     │ (no compose dependency; waits on wallet at runtime)
└──────────────┘

┌──────────────┐
│  dashboard   │ (depends_on: dcrd healthy AND dcrwallet healthy)
└──────────────┘
```

**Health Checks**:
- dcrd: RPC `getinfo` answers, OR the log shows a one-time database
  upgrade/reindex in progress (so the stack can come up during an upgrade)
- dcrwallet: a freshly written control state file (supervisor heartbeat)
- dashboard, dcrlnd, brclientd, dcrdex, tor: no compose-level healthcheck; the
  dashboard exposes `/api/health` for external probes

---

### Build Process

**Dashboard build (multi-stage)**:
1. **Frontend stage** (`node:18-alpine`): `npm install` then `npm run build` to
   produce `web/dist`
2. **Go stage** (`golang:1.27-alpine`): copy `web/dist` into
   `cmd/dcrpulse/web/dist`, then `go build` so the SPA is embedded in the binary
3. **Runtime stage** (`alpine:latest`): copy the single static binary; it serves
   both UI and API

**Daemon builds** (dcrd shown; dcrwallet/dcrlnd analogous):
```dockerfile
# Stage 1: Build from source
FROM golang:1.27-alpine AS builder
RUN git clone --depth 1 --branch ${DCRD_VERSION} https://github.com/decred/dcrd.git
WORKDIR /go/src/github.com/decred/dcrd
RUN go install .

# Stage 2: Runtime
FROM alpine:latest
COPY --from=builder /go/bin/dcrd /usr/local/bin/
# ... setup user, directories, entrypoint
```

---

## Security Architecture

### Credential Management

**RPC Credentials**:
- Supplied via the `.env` file (not committed) and environment variables
- Passed to containers; never exposed to the frontend
- Daemons use self-signed TLS certificates shared through the app-data volume

**Certificate Handling**:
- Generated on first run by each daemon
- Stored in Docker volumes and mounted (read-only where the dashboard only reads)
- The dashboard pins daemon certificates (`rpc/tlspin.go`) rather than skipping
  verification

---

### Application Gate

**Optional app password**: A single-password gate (`internal/auth`) can be
enabled to protect the whole API and UI behind a signed, HttpOnly session cookie.
It is off by default. If its persisted state exists but cannot be read, the gate
locks the whole API until the config is repaired and the dashboard restarted,
since it cannot tell whether a password was set; an absent config leaves it off.

**Request hardening** (`internal/middleware`):
- `SecurityHeaders` sets a strict Content-Security-Policy plus
  `X-Content-Type-Options`, `X-Frame-Options`,
  `Cross-Origin-Resource-Policy`, `Referrer-Policy`, and `Permissions-Policy`
- `RequireSameOrigin` blocks cross-origin state-changing requests and read
  requests that a browser marks as cross-site
- `LimitJSONBody` caps request body sizes
- `RateLimit` throttles sensitive endpoints (login, wallet switch, rescans,
  treasury scans)

---

### Network Isolation

**Docker Network**:
- Private bridge network; containers communicate by service name
- Only the dashboard's port is published to the host by default

**Port Exposure**:
- 8080: dashboard UI + API (bound to 127.0.0.1 on the host by default;
  `DASHBOARD_HOST_BIND` widens it)
- 9108: dcrd P2P (published; bind address configurable, for peers)
- 9109: dcrd RPC (bound to 127.0.0.1 on the host)
- 9110 / 9111: dcrwallet RPC / gRPC (bound to 127.0.0.1 on the host)
- 7677: brclientd status (bound to 127.0.0.1 on the host)
- Other daemon ports (dcrlnd 10009, brclientd 7676, dcrdex 5757/5758) stay
  internal to the bridge network

---

### Frontend Security

**No sensitive data in the frontend**:
- RPC credentials never reach the browser
- All daemon RPC calls are proxied through the backend
- A strict CSP and same-origin checks constrain what the SPA can do

---

## Performance Considerations

### Backend Optimization

**Concurrent RPC Calls**:
```go
// Fetch multiple data sources concurrently
ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
defer cancel()

var (
    nodeStatus NodeStatus
    blockchain BlockchainInfo
    peers      []Peer
)

g, gctx := errgroup.WithContext(ctx)

g.Go(func() error {
    nodeStatus, err = fetchNodeStatus(gctx)
    return err
})

g.Go(func() error {
    blockchain, err = fetchBlockchainInfo(gctx)
    return err
})

g.Go(func() error {
    peers, err = fetchPeers(gctx)
    return err
})

if err := g.Wait(); err != nil {
    return nil, err
}
```

**Streaming over polling**: Sync progress, rescans, chat, mixer events, and DEX
feeds are pushed over WebSocket/SSE so the UI updates without tight polling.

**Server timeouts and limits**: `ReadHeaderTimeout` (15s) bounds header reads to
defeat Slowloris; read/write timeouts are intentionally left unset so long-lived
streams and large uploads are not cut off. `IdleTimeout` is 120s. Request headers
are capped at 64 KB on the dashboard and 16 KB on the agents MCP listener, which
also bounds each write and request body. Each listener holds a limited number of
connections at once (512 on the dashboard, 128 on the MCP listener); past that it
stops accepting and further connections wait in the kernel's backlog.

---

### Frontend Optimization

**Code Splitting**: Vite handles route/asset splitting

**Lazy Loading**: Heavy components loaded on demand

**Memoization**: `React.memo` for expensive renders

**Debouncing**: For search/input fields

---

### Database Optimization

**dcrd**:
- Configurable cache (`dbcache`)
- Transaction indexing optional (default build enables `--txindex`)

**dcrwallet**:
- Address gap-limit configuration
- Transaction indexing

---

## Monitoring & Observability

### Logging

**dashboard**: Standard library logging to stdout (captured by Docker)

**Daemons**: dcrd/dcrwallet/dcrlnd/brclientd/dcrdex write their own logs into
their data directories; some are surfaced in the UI (wallet logs, mixer events)

**Frontend**: Browser console + network inspector

---

### Health Checks

**dashboard**: `/api/health` endpoint

**dcrd**: RPC `getinfo` (also used by the compose healthcheck)

**dcrwallet**: supervisor state-file heartbeat (compose healthcheck)

**Docker**: Built-in healthcheck commands where defined

---

### Metrics

**Node Metrics**:
- Block height
- Peer count
- Mempool size
- Sync progress

**Wallet Metrics**:
- Balance
- Transaction count
- Ticket status
- Rescan progress

---

## Deployment Architecture

### Development

```
Local Machine
├── Frontend: http://localhost:3000 (Vite dev server, proxies /api -> :8080)
├── dashboard backend: http://localhost:8080 (Go binary)
├── dcrd, dcrwallet, dcrlnd, brclientd, dcrdex, tor: Docker containers
```

In this mode the frontend runs from the Vite dev server for fast iteration; the
Go binary still serves the embedded build when run on its own.

---

### Docker Compose (Recommended)

```
Host Machine
├── dcrd       (Docker container)
├── dcrwallet  (Docker container)
├── dcrlnd     (Docker container)
├── brclientd  (Docker container)
├── dcrdex     (Docker container)
├── tor        (Docker container)
└── dashboard  (Docker container, serves UI + API)
```

**Access**: `http://localhost:8080`

Two more listeners exist but ship off: the agents MCP server on the dashboard
(`8090` in the container) and the Bison Relay bridge on brclientd (`8891`).
Both bind loopback on the host by default.

---

### Production behind a reverse proxy

```
Server
├── Reverse proxy (TLS termination)
│   └── Proxy to the dashboard service
├── dashboard (UI + API)
└── dcrd / dcrwallet / dcrlnd / brclientd / dcrdex / tor
```

**Access**: `https://your-domain.com`

Behind a reverse proxy, set `TRUSTED_PROXY=true` so the same-origin checks honor
`X-Forwarded-Host`, and list the domain in `DASHBOARD_ALLOWED_HOSTS` or every
proxied request is refused with 403. Both are read from the dashboard's own
environment. See [Production Deployment](../deployment/production.md).

---

## Technology Choices

### Why Go for Backend?

- Native dcrd RPC client library
- Excellent concurrency (goroutines)
- Fast compilation and execution
- Strong typing
- Low memory footprint
- A single static binary that can embed the frontend

### Why React for Frontend?

- Component-based architecture
- Large ecosystem
- TypeScript support
- Fast development
- Virtual DOM performance

### Why Docker Compose?

- Simple orchestration
- Reproducible environments
- Easy dependency management
- Cross-platform compatibility
- Development/production parity

### Why Tailwind CSS?

- Utility-first approach
- Rapid prototyping
- Consistent design system (CSS-variable theming for the Themes feature)
- Small bundle size (purged)

---

## Related Documentation

- **[API Reference](../api/api-reference.md)** - API documentation
