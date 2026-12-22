# Bison Relay MCP (agent access to tool bots)

Bison Relay MCP lets an AI agent call MCP tool services offered by Bison
Relay bots, and pay for them per call with Lightning tips - all over Bison
Relay's encrypted, pay-per-use messaging, with no API keys and no public
endpoint on the bot side.

Your daemon runs the client half (the "bridge"): for each bot you allow, it
exposes a local streamable-HTTP MCP endpoint that an off-the-shelf MCP agent
(Claude Code, etc.) connects to. The bridge mirrors that bot's tools, relays
every call over Bison Relay, and settles paid calls by tipping the bot over
your Lightning node - under caps and an approval mode you control.

## Requirements

- Bison Relay connected (brclientd running and online).
- Lightning (dcrlnd) unlocked and funded with outbound liquidity - payments
  are Bison Relay tips over the Lightning Network.
- A key exchange (KX) completed with each bot you want to call; you allow it
  by its 64-hex uid.
- A dashboard app password set under **Settings -> Security**. All four bridge
  routes require it, and the section shows a "Set a dashboard app password
  first" panel until one exists.
  Turning the app password off also switches the bridge off and replaces its
  token, and the dashboard does the same at startup when it finds the bridge
  on without an app password. Each time this happens it is logged.

## Enabling it

Settings -> Bison Relay -> MCP -> Bridge:

1. Toggle it on. A bearer token is minted, but the plaintext reaches you only
   in the reply to a recycle, so press the recycle button beside the token to
   get one you can copy. It is shown that once and never again, and recycling
   cuts off any agent still using the previous token.
2. Add the uid of each bot you allow (default deny - no bot is callable
   until listed).
3. Set the spending policy:
   - Per-call cap and daily cap, in DCR. Both bind in every mode; zero means
     never pay.
   - Mode: approval (every payment waits for your yes/no) or autopay
     (payments under the caps settle unattended).
4. Optionally restrict where the token may be used from under **Allowed IP
   addresses** (single IPs or CIDR ranges; empty means any address).
5. Optionally set the approval and tip-wait timeouts.

The listener is loopback by default. To reach it from another device set
`MCP_BRIDGE_HOST=0.0.0.0` (and, if needed, `MCP_BRIDGE_PORT`) in your .env -
but it speaks plain HTTP behind the bearer token, so prefer an SSH tunnel or
a TLS reverse proxy, and pin the token to the caller's address with the
allowed-IP list. Nothing binds or answers until you enable it here.

### Allowed IP addresses (optional)

When the list is set, every request is checked against the connection's
source address after the token verifies; a request from anywhere else is
answered with a generic 401 indistinguishable from a bad token (deliberate:
it does not confirm token validity) and logged by brclientd. Forwarding
headers such as `X-Forwarded-For` are deliberately ignored - behind a
reverse proxy allowlist the proxy and restrict real clients there. Under
Docker an agent on the host usually appears as the bridge gateway (for
example `172.17.0.1`), not `127.0.0.1`: when a restricted agent is denied,
the section shows the most recent attempt ("An agent using this token was
denied from ...") with an **Allow this IP** button - the one-click fix when
you don't know which address the listener sees. The notice is in-memory
only and clears on the agent's next successful request.

## TLS

The bridge speaks plain HTTP until you turn on TLS under **Settings -> Bison
Relay -> MCP -> Certificates**. With TLS on it serves a self-signed P-521
certificate, valid for ten years, and the endpoint becomes
`https://<address>:8891/mcp/<BOT_UID>`.

- The certificate covers localhost and every name listed under **Names agents
  dial**. Add the address agents use to reach this machine (a LAN or VPN
  address, `umbrel.local`, a DNS name). A name it does not cover yet gets a new
  certificate; names it already covers never do, so restarts keep it.
- Download it there (`dcrpulse-brmcp-bridge.pem`) and start the agent trusting
  it: `NODE_EXTRA_CA_CERTS=/path/to/dcrpulse-brmcp-bridge.pem claude`. The
  SHA-256 fingerprint is shown beside it for clients that pin instead.
- **New certificate** replaces it at once; every agent installs the new file.
- Switching TLS on or off changes the URL scheme, so every configured agent has
  to be updated. The bearer token stays the credential either way.
- brclientd keeps the pair beside the bridge settings (`mcpclient.cert`,
  `mcpclient.key`). When it cannot write them the listener stays down rather
  than serving plain HTTP.

## Connecting an agent

Point the agent at the per-bot endpoint with the bearer token (`https://` with
TLS on):

    claude mcp add --transport http mybot http://127.0.0.1:8891/mcp/<BOT_UID> \
        --header "Authorization: Bearer <TOKEN>"

Then run `/mcp` in the agent to connect. The agent sees the bot's tools as
an ordinary MCP server; it needs no Bison Relay awareness, wallet, or keys.

## Paying for tools

When a tool costs money, the bot replies that payment is required. The
bridge checks your caps and mode, tips the exact amount to the bot over
Lightning, and retries the call. In approval mode the payment parks in this
page until you approve or deny it; the spend log below records every settled
payment and the rolling daily total. An agent granted the `brmcp` capability
domain on the dashboard's own MCP server can watch the parked approvals and
the spend log through the `dcrpulse://bisonrelay/mcp` resource, but approving
or denying a payment stays in this page: there is no MCP tool for it.

Envelope frames the agent and bot exchange are hidden from your chat history
automatically, and Bison Relay content filters that would match them are
refused (filtering them would break the sessions).
