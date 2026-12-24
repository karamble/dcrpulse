# AI Agents (MCP)

dcrpulse can expose your node, wallet, and the rest of the dashboard to AI agents
over the [Model Context Protocol](https://modelcontextprotocol.io) (MCP). An agent
connects with its own bearer token and, by default, can read only node and
blockchain status. Everything else (wallet, staking, Lightning, DEX, Bison Relay,
and any ability to move funds) is granted by you, per agent, and is bounded by hard
limits you set. The agent never receives your wallet passphrase.

## Overview

The MCP server runs in-process inside the dashboard and reuses the same code paths
as the web UI, so an agent sees the same data and can perform the same actions you
can, subject to the access you grant it.

The security model has five layers:

- **Per-agent tokens.** Each agent has its own named bearer token. Only a SHA-256
  hash is stored; the plaintext is shown once.
- **Allowed IP addresses.** Each agent's token can optionally be pinned to specific
  source IPs or CIDR ranges; a request from anywhere else is answered exactly like
  a bad token and logged.
- **Capability domains.** A new agent can use only the `node` domain. You grant
  other domains (wallet, staking, etc.) per agent in the dashboard.
- **Spend grants.** Moving funds additionally requires an account-scoped grant with
  literal per-transaction and daily caps. You enter the passphrase once; it is held
  in memory and used on the agent's behalf, never sent to the agent.
- **Tripwire, freeze, and optional Bison Relay approvals.** A cap violation blocks
  the offending agent; a one-click freeze blocks all agents; and you can require a
  Bison Relay approval before every fund move.

The listener is bound to localhost by default. The Umbrel and ZimaOS apps set
`MCP_BIND=0.0.0.0` and publish host port `8750` for the agents server and `8751`
for the Bison Relay bridge. The TrueNAS app offers `30694` and `30696`, which stay
unpublished until you publish them in the app's form. Published ports answer on every
interface of the host once you switch the servers on.

## Enabling the server

Open **Settings -> MCP** and toggle the MCP server on. The toggle is persisted
and survives restarts.

The app password under **Settings -> Security** is a precondition. Every route that
mints tokens or widens an agent's authority requires it, so while no password is set
the enable request is refused with `401 set a dashboard app password before managing
AI agent access` and an `X-Dashboard-Auth: password-required` header, and the listener
stays down at startup whatever the toggle or `MCP_ENABLE` says.

The listener address is configured by environment variables on the `dashboard`
service:

| Variable | Default | Meaning |
| --- | --- | --- |
| `MCP_ENABLE` | `false` | First-run default for the on/off state (the persisted toggle wins after that). |
| `MCP_BIND` | `127.0.0.1` | Interface the listener binds to. |
| `MCP_PORT` | `8090` | Listener port. |

The agent server ships off. The bundled `docker-compose.yml` sets
`MCP_ENABLE=${MCP_ENABLE:-false}`, `MCP_BIND=0.0.0.0` and
`MCP_PORT=${MCP_AGENTS_PORT:-8090}` on the dashboard container, and publishes that
port to the host loopback only:

```yaml
ports:
  - "${MCP_AGENTS_HOST:-127.0.0.1}:${MCP_AGENTS_PORT:-8090}:${MCP_AGENTS_PORT:-8090}"
```

Turning it on under Settings -> MCP is the normal path, and that choice is
remembered and overrides `MCP_ENABLE` from then on. Setting `MCP_ENABLE=true` in
`.env` only matters on an install where the toggle has never been used. If you are
upgrading from a build that shipped `MCP_ENABLE=true` and you never touched the
toggle, your listener will stay down after the upgrade until you do one of those two
things; the startup log says so.

Security: the MCP port grants programmatic control of your wallet (within the limits
you set). Keep it on localhost. Expose it beyond this machine only with TLS on (see
below), over a VPN, or behind an authenticated, TLS-terminating reverse proxy, and
remember that each agent still needs its own token and starts limited to node status.

## TLS

The listener speaks plain HTTP until you turn on TLS under **Settings -> MCP ->
Certificates**. With TLS on it serves a self-signed P-521 certificate from dcrd's
`certgen`, valid for ten years, and the endpoint becomes `https://<address>:8090/`.

- The certificate covers localhost and every name listed under **Names agents dial**.
  Add the address agents use to reach this machine: a LAN or VPN address,
  `umbrel.local`, a DNS name. The panel offers the address your browser is using. A
  name it does not cover yet gets a new certificate; names it already covers never
  do, so container restarts keep it.
- Download it there (`dcrpulse-mcp.pem`) and start the agent trusting it:
  `NODE_EXTRA_CA_CERTS=/path/to/dcrpulse-mcp.pem claude`. The SHA-256 fingerprint is
  shown beside it for clients that pin instead.
- **New certificate** replaces it at once; every agent installs the new file.
- Switching TLS on or off restarts only the listener and changes the URL scheme, so
  every configured client, demarchy included, has to be updated. The bearer token
  stays the credential either way.
- The pair lives beside `config.json` in the dashboard data volume (`mcp.cert`, key
  `mcp.key` readable by the dashboard only), so backups carry it. Restored on another
  machine it does not cover that machine's address: add it and reinstall the file.
- When the certificate cannot be written the listener stays down rather than serving
  plain HTTP.

## Creating an agent token

In **Settings -> MCP -> Create an agent token**, enter a name. The dashboard
returns the plaintext token exactly once, in the form `mcp_<random>`. Copy it then;
only its hash is stored and it cannot be recovered later.

A newly created agent starts with the `node` domain only.

## Granting access: domains and scopes

Access has two independent axes.

### Capability domains (visibility)

A domain controls which tools and resources an agent can see at all. Grant them per
agent under **Settings -> MCP** (toggle the domains for an agent). A node-only
agent literally cannot see wallet tools.

Domains: `node` (always granted), `wallet`, `staking`, `governance`, `treasury`,
`lightning`, `privacy`, `explorer`, `timestamp`, `tor`, `dex`, `bisonrelay`,
`audit` (the cross-agent spend feed), and `brmcp` (the Bison Relay MCP bridge
view: bot payments awaiting approval and the bridge spend log).

### Write scopes (authorization)

Reading is covered by the domain alone. A tool that changes state or moves funds
follows a two-key model: it needs **both** its read domain (to be visible) **and** a
matching write scope in the agent's grant.

Write scopes: `governance`, `lightning`, `dex`, `dex.spend`, `bisonrelay`,
`bisonrelay.admin`, `timestamp`, `tor`, `staking`, `privacy`, `wallet.broadcast`.
Some carry extra risk or move funds and are separate tiers you enable deliberately:

- `dex.spend` - posting a fidelity bond and arming bond auto-renewal on the DEX
  (moves funds).
- `staking` - ticket purchase and VSP fee maintenance (moves funds, so caps are
  required). The fee tools also need the grant to cover the accounts the fee and its
  change come from. The VSP names the address its fee is paid to, so an agent may
  not point the wallet at a host of its own choosing: a ticket purchase takes a VSP
  this wallet has already used or a public registry entry, and a fee maintenance
  run takes only a VSP the wallet already uses. A maintenance run registers every
  ticket that has no VSP yet, so with a registry VSP an agent could move tickets,
  their fee and their vote to a VSP you never chose.
- `bisonrelay.admin` - destructive group-chat and room administration.
- `wallet.broadcast` - publish an already-signed transaction. It needs no spend grant
  or passphrase: a human signs the transaction on a hardware wallet first, so the
  signature is the authorization and the agent only relays the bytes.

### Allowed IP addresses (optional)

Each agent card has an **Allowed IP addresses** list: single IPs or CIDR ranges
(IPv4 or IPv6), one per line. When the list is empty (the default) the agent may
connect from any address; when set, every request is checked against the
connection's source address after the token verifies. Changes apply immediately,
including to an agent that is already connected.

A request from a non-allowed address is answered with a generic `401 unauthorized`,
deliberately indistinguishable from a wrong token so a probe cannot confirm that a
stolen token is valid. Every such denial is written to the dashboard log with the
agent name and the observed address, regardless of the activity-log toggle.

Caveats:

- The check uses the connection's real source address; forwarding headers such as
  `X-Forwarded-For` are deliberately ignored (they are forgeable). Behind a reverse
  proxy every request appears to come from the proxy - allowlist the proxy address
  and restrict real clients at the proxy itself.
- Under Docker, an agent on the host machine usually appears as the bridge gateway
  (for example `172.17.0.1`), not `127.0.0.1`. Connect once and use the address
  shown next to **Connected** on the agent card.
- When a restricted agent is denied, the Allowed IP addresses section shows the
  most recent attempt ("An agent using this token was denied from ...") with an
  **Allow this IP** button - the one-click fix when you don't know which address
  the server sees. The notice is in-memory only and clears on the agent's next
  successful request; the agent itself still sees only the generic 401.

## Spend grants

Moving DCR (on-chain sends, ticket purchases, Lightning payments, DEX spends, Bison
Relay tips) requires a spend grant in addition to the domain and scope. Grant it per
agent in **Settings -> MCP** (Spend & action grant):

- **Accounts** - which wallet accounts the agent may spend from.
- **Per-transaction cap** and **daily cap** (in DCR) - literal hard limits. `0` means
  zero: there is no "unlimited". Fund-moving access requires positive caps.
- **Allowlist** (optional) - restrict on-chain sends to specific addresses.
- **Expiry** (optional) - auto-revoke after N hours.

You enter the wallet passphrase when granting. It is verified once, then held in
memory and used on the agent's behalf. It is never persisted, never sent to the
agent, and is wiped on dashboard restart, so grants must be re-created after a
restart.

Fund-moving tools include `wallet_send`, `staking_purchase`,
`staking_sync_failed_vsp_tickets`, `staking_process_unmanaged_vsp_tickets`, `ln_pay`,
`ln_open_channel`, `ln_liquidity_request`, `dex_post_bond`, `dex_place_order`,
`br_tip_user`, and `br_content_get` with a nonzero `maxCostAtoms`.

Lightning payments are sent with dcrlnd's default routing fee limit, which an agent
cannot change. The per-transaction cap applies to the amount the agent chose; the
fee ceiling is reserved against the daily cap on top, and `ln_pay` returns the
unused part once the payment settles. A paid `br_content_get` keeps the whole
authorized ceiling counted, because the download runs in the background with no
completion signal. VSP fees are an operating cost and are not counted against the
caps.

## Safety controls

- **Tripwire.** A spend attempt that exceeds a cap revokes that agent's grant and
  blocks its token. The blast radius is the one offending agent; others are
  unaffected. Wrong-account or non-allowlisted denials do not trip it, nor does a
  daily cap that is short only of a payment's routing fee.
- **Freeze all agents.** A confirm-guarded button (Settings -> MCP) revokes
  every grant and blocks every token at once. Restore agents individually afterwards.
- **Audit trail.** Every spend attempt (allowed, denied, error, blocked) is recorded
  and shown in the dashboard, and is persisted append-only to
  `/dashboard-data/mcp_audit.jsonl`. Export the full trail from the UI.
- **Unblock + re-grant.** A blocked agent is restored by Unblocking it and granting a
  fresh spend capability.

### Activity log (optional)

Settings -> MCP -> "Agent activity log" (off by default) writes agent
activity to the dashboard's own log file, viewable under Settings -> Logs ->
dcrpulse (`/dashboard-data/logs/dcrpulse.log`, 10 MB rotation, 3 gzipped rolls).
Recorded per request: the agent, the method, the tool name, the duration, and
the outcome - never tool arguments. Tool calls and resource activity log at
info; protocol probes (initialize, discover, list calls) at debug. MCP server
lifecycle lines (listening/stopped/errors) always log regardless of the toggle,
and the toggle flips are themselves logged so gaps in the file are explained.
Like the daemon logs, the viewer is available to any authenticated dashboard
session; changing the toggle requires the app password.

### Bison Relay approvals (optional)

When enabled (Settings -> MCP -> Bison Relay oversight: toggle on and pick a
contact), every fund move must be approved by you over a Bison Relay direct message
before it executes. The same applies to the three actions that arm a component which
then spends on its own: `dex_set_bond_options` (DEX bond auto-renewal), enabling
Lightning autopilot, and `dex_mm_update_cex_config` (storing exchange API
credentials, which sets where a market-maker bot deposits funds). None moves funds
in the call itself, so the approval is the last checkpoint before the daemon starts
posting bonds, opening channels, or depositing to an exchange. Turning autopilot
back off is not gated, so a timed-out approval can never keep a running autopilot
alive. The dashboard DMs the selected contact:

```
dcrpulse approval [a1b2]: agent "trader" wants to send 0.50000000 DCR to Dsxxx.
Reply "yes a1b2" to approve, "no a1b2" to deny, or "no a1b2 freeze" to deny and
block this agent. Expires in 2 min.
```

You reply over Bison Relay:

- `yes <id>` - approve this one spend.
- `no <id>` - deny it (no funds move; the agent is not blocked).
- `no <id> freeze` (or `block`) - deny it and immediately block the agent (revoke its
  grant and block its token, the same effect as the tripwire).

The id is required, so a stale or late reply cannot resolve a different request.
Caps and the tripwire still apply on top of approvals. Successful spends and blocks
are also reported to the contact. If you do not reply within the window, the spend is
refused.

### What an agent cannot send in chat

Bison Relay carries machine protocols as chat messages: shared wallets, the
MCP bridge and games each use a tag of the form `--name[...]--` followed by
their data. An agent never sees these frames in the history it reads, and it
cannot send one either. A private message, group chat message, image caption
or call chat line from an agent is refused when it contains a `--name[`
sequence anywhere, whatever the name is, and the refusal is recorded in the
agent audit log as denied. This keeps an agent from speaking a protocol under
your Bison Relay identity.

The same rule refuses a raw `--embed[` tag typed by hand. To send an image use
`br_send_message_image` or `br_send_groupchat_image`; to offer a shared file
use `br_send_message_file_offer` or `br_send_groupchat_file_offer`, which take
the file id from `br_shared_files` and build the tag from the share record.

Posts, post comments, pages and store templates are documents, not chat, and
are not affected: tags are normal content there.

## Connecting an agent

- **Endpoint:** `http://127.0.0.1:8090/`, or `https://` with TLS on (streamable
  HTTP; the whole listener is the root path).
- **Auth:** send `Authorization: Bearer mcp_<token>` on every request.
- **Protocol:** both MCP generations are served per request - 2026-07-28
  (`server/discover`, per-request `_meta`) and the legacy revisions through
  2025-11-25 (`initialize`). The endpoint is stateless: no `Mcp-Session-Id` is
  issued and `GET`/`DELETE` answer 405.
- **Limits:**
  - A request body may be about 400 KB, sized for the largest transaction the
    wallet tools accept. An agent with the Bison Relay domain and write scope
    may send 16 MiB, for file uploads.
  - A body must arrive within 30 seconds plus one second per 128 KiB.
  - JSON-RPC batch arrays are refused; send one request per call.
  - An agent may have 16 calls running at once, not counting listen streams.
    A call beyond that is answered with an error and can be repeated.
  - A refused request (bad token, address not allowed, agent blocked, MCP
    switched off) closes its connection.
  - Switching MCP off refuses new calls at once and lets calls already running
    finish.

Point any MCP-capable client, or a custom agent built on an MCP SDK, at that endpoint
with the bearer token. The server advertises tools and resources scoped to the
agent's granted domains.

### Validate with the bundled harness

`dashboard/cmd/mcptest` is a Go client that exercises the server end to end the way an
agent would. Run it from the `dashboard` directory:

```bash
# full read sweep + assert every write tool is gated without a grant
go run ./cmd/mcptest -token mcp_xxx

# resources: list, read, subscribe, and confirm a pushed update
go run ./cmd/mcptest -token mcp_xxx -resources

# interactive, user-confirmed live spends (wallet domain only here)
go run ./cmd/mcptest -token mcp_xxx -only=wallet -live
```

Flags: `-endpoint` (default `http://127.0.0.1:8090/`), `-token` (or `MCP_TEST_TOKEN`),
`-only` (a domain or tool name), `-live`, `-resources`, `-call-timeout` (seconds; raise
it for the approval flow, which blocks until you reply), `-invoice`, `-no-color`.

### Low-level: connecting with curl

MCP streamable HTTP is JSON-RPC 2.0 and the endpoint is stateless, so every POST
stands alone - there is no session id to capture:

```bash
TOKEN=mcp_xxx
H='-H Authorization:Bearer '"$TOKEN"' -H Content-Type:application/json -H Accept:application/json,text/event-stream'

# call a tool (the JSON result arrives on the SSE "data:" line)
curl -sS $H http://127.0.0.1:8090/ \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"node_status","arguments":{}}}' \
  | sed -n 's/^data: //p' | jq .

# a legacy initialize still works and shows the negotiated version
curl -sS $H http://127.0.0.1:8090/ \
  -d '{"jsonrpc":"2.0","id":2,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"curl","version":"0"}}}' \
  | sed -n 's/^data: //p' | jq .result.protocolVersion

# 2026-07-28 callers probe with server/discover and mirror the two standard
# headers on every request
curl -sS $H -H Mcp-Protocol-Version:2026-07-28 -H Mcp-Method:server/discover \
  http://127.0.0.1:8090/ \
  -d '{"jsonrpc":"2.0","id":3,"method":"server/discover","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}}' \
  | sed -n 's/^data: //p' | jq .result.supportedVersions
```

## Capabilities and resources

### Tools

The server exposes over 200 tools across the domains above (node, wallet, staking,
governance, treasury, lightning, privacy, explorer, timestamp, tor, dex, bisonrelay).
Rather than list them all here, discover the live set from the client:

- `tools/list` returns the tools visible to your agent (filtered by granted domains).
- The `capabilities` tool (always available) reports the agent's domains, its spend
  grant, and the resources it can see.

Tools are annotated so a client can tell reads from writes: read-only tools carry the
read-only hint; state-changing and fund-moving tools carry the destructive hint.

Read tools return lean payloads by default and accept optional parameters to narrow or
shape the result:

- `governance_proposals` (and `governance_refresh_proposals`) accept an optional
  `status` bucket (`pre-vote`, `voting`, `finished`, `abandoned`); it defaults to
  `voting`.
- `governance_proposal_detail` (and `governance_refresh_proposal_detail`) omit the
  rendered HTML copies of the markdown body and comments by default; pass
  `includeHtml: true` to get them.
- `dex_trades` accepts an optional `limit` to cap how many recent matches are returned.
- `dex_market_summary` returns a market's last trade rate (conventional and USD where
  the quote can be priced) plus 24h stats in a single call; with no `host` it covers
  every market.

Some tools compose into multi-step workflows worth calling out:

- **Air-gapped spending.** `wallet_construct_transaction` builds an unsigned
  transaction (no keys; works on a watch-only wallet); a human signs it on a hardware
  wallet; `wallet_decode_signed_transaction` previews the signed result; and
  `wallet_broadcast_signed_transaction` (scope `wallet.broadcast`) publishes it.
- **Trickle voting.** `governance_vote_trickle_start` signs a proposal's ballots up
  front then submits them spread over time; follow it with
  `governance_vote_trickle_status` / `governance_vote_trickle_events` and stop it with
  `governance_vote_trickle_stop`.
- **Bison Relay housekeeping.** Manage downloads (`br_download_delete`), the
  notification bell (`br_notification_delete`, `br_notifications_clear`), and
  storefront media (`br_store_files`, `br_store_file_get`, `br_store_file_delete`).
- **Contact resolution.** `br_resolve_nick` maps a nick, alias, or name to its
  64-hex uid and returns ALL matches (nicks are not unique on Bison Relay);
  `br_resolve_uid` maps a uid back to its nick, alias, and name. `br_contacts`
  lists the address book without avatar bytes or key material (each entry
  carries `hasAvatar`), and `br_contact_avatar` fetches a single contact's
  avatar as base64 with a sniffed content type.

### Resources (live state)

The server also exposes subscribable MCP resources, so an agent can react to events
instead of polling. Each is gated by the same domain as the matching tools.

| URI | Domain | Contents |
| --- | --- | --- |
| `dcrpulse://node/sync` | node | Node sync state and chain tip |
| `dcrpulse://wallet/sync` | wallet | Wallet sync progress |
| `dcrpulse://wallet/balance` | wallet | Per-account balances |
| `dcrpulse://bisonrelay/messages` | bisonrelay | Recent incoming PMs and group-chat messages |
| `dcrpulse://lightning/events` | lightning | Recent channel and invoice events |
| `dcrpulse://staking/activity` | staking | Recent ticket-purchase and autobuyer events |
| `dcrpulse://privacy/mixer` | privacy | Recent mixer events |
| `dcrpulse://mcp/audit` | audit | Recent agent spend attempts (all agents) |
| `dcrpulse://bisonrelay/mcp` | brmcp | BR-MCP bridge: settings summary, bot payments awaiting approval, spend log (read-only; approve/deny stays in the dashboard) |

How updates are delivered depends on the client's MCP revision. Clients on the
2026-07-28 wire (e.g. go-sdk >= v1.7.0 `ClientSession.Subscribe`) subscribe via a
long-lived `subscriptions/listen` call and receive `resources/updated`
notifications (the URI only) on that stream. The legacy `resources/subscribe` is
still accepted and gated the same way, but the stateless endpoint has no legacy
standalone SSE stream (`GET` answers 405), so receiving pushes requires a
2026-07-28 client. Read the new value with `resources/read` either way.

## Examples

Read the node status (needs only the default `node` domain):

```json
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"node_status","arguments":{}}}
```

Send 0.01 DCR (needs the `wallet` domain and a spend grant covering the account and
amount; if Bison Relay oversight is on, you approve it over a DM first):

```json
{"jsonrpc":"2.0","id":3,"method":"tools/call",
 "params":{"name":"wallet_send","arguments":{"account":0,"address":"Dsxxx","amountDcr":0.01}}}
```

Subscribe to the agent audit feed (needs the `audit` domain; legacy-wire frame -
on the 2026-07-28 wire subscriptions ride `subscriptions/listen`):

```json
{"jsonrpc":"2.0","id":4,"method":"resources/subscribe","params":{"uri":"dcrpulse://mcp/audit"}}
```

## Management API

The dashboard manages agents through authenticated endpoints under
`/api/settings/mcp` (these back the Settings UI; use the UI unless you are
automating):

- `GET /api/settings/mcp` - server state, domains, agents, sessions, grants, audit,
  and oversight config.
- `POST /api/settings/mcp/enable` - start/stop the listener.
- `POST /api/settings/mcp/tokens`, `DELETE /api/settings/mcp/tokens/{id}` - create
  (returns the plaintext once) / revoke an agent.
- `POST /api/settings/mcp/agents/{id}/domains` - set granted domains.
- `POST /api/settings/mcp/agents/{id}/ips` - set the source-IP allowlist (single IPs
  or CIDR ranges; an empty list allows any address).
- `POST` / `DELETE /api/settings/mcp/agents/{id}/grant` - set / clear a spend grant.
- `POST /api/settings/mcp/agents/{id}/unblock` - clear a tripwire/freeze block.
- `POST /api/settings/mcp/freeze-all` - revoke all grants and block all tokens.
- `POST /api/settings/mcp/notify` - configure Bison Relay oversight (on/off + contact).
- `POST /api/settings/mcp/logging` - turn the agent activity log on/off.
- `GET /api/settings/mcp/audit/export` - download the full audit trail.

## Troubleshooting

- **HTTP 401** - missing or wrong bearer token. Check the `Authorization: Bearer
  mcp_...` header.
- **HTTP 401 with a token you know is right** - the agent's allowed-IP list does not
  match the request's source address (the denial deliberately reads like a bad
  token; the dashboard log names the agent and the observed address). Behind Docker
  or a proxy the observed address is the bridge or proxy IP - allow the address
  shown next to **Connected**, or clear the list.
- **HTTP 403, "agent blocked"** - the agent tripped a cap or was frozen. Unblock it in
  Settings -> MCP and grant a fresh spend capability.
- **A tool returns "no spend grant" or "no write grant"** - the agent has no grant.
  Fund tools say "no spend grant" (grant an account + caps); scoped actions say
  "no write grant" and name the write scope to enable. A grant that exists but
  lacks the scope says "does not include the ... write scope".
- **A tool is not in `tools/list`** - its domain is not granted to this agent. Grant
  the domain (and, for writes, the matching write scope).
- **A spend hangs, then is refused with "approval timed out"** - Bison Relay oversight
  is on. Reply to the approval DM with `yes <id>` within the window.
