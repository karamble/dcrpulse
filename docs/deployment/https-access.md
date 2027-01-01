# HTTPS Access for Calls

Browsers only allow the microphone and the camera on a secure page: one opened
over HTTPS or as `localhost`. A dashboard opened as `http://192.168.1.10:8735`,
or over Tailscale or NetBird as `http://100.64.0.10:8735`, is not one. The VPN
encrypts the traffic, but the browser does not know that.

These features need a secure page:

- voice and video calls and voice notes in Bison Relay
- scanning QR codes with the camera for offline signing
- desktop notifications and the copy buttons

Everything else works over plain HTTP.

The VPN only carries the traffic between your browser and your server. The call
itself goes from your server through the Bison Relay server, so no port has to
be opened for it.

## Which way fits

| Server | Tailscale | NetBird | Home network |
|--------|-----------|---------|--------------|
| Umbrel 2.0 or later | [Built in](#umbrel) | [Built in](#umbrel) | [Built in](#umbrel) |
| TrueNAS, ZimaOS, Docker | [Tailscale Serve](#tailscale-serve) | [Reverse proxy](#reverse-proxy) | [Reverse proxy](#reverse-proxy) |
| Any, from one computer | [SSH tunnel](#ssh-tunnel) | [SSH tunnel](#ssh-tunnel) | [SSH tunnel](#ssh-tunnel) |

The default dashboard ports are `8735` on Umbrel and ZimaOS, `30726` on TrueNAS
and `8080` with Docker Compose. The examples use `8735`. If you changed the port,
use yours: it is the number in the address you open the dashboard with.

Set the dashboard's app password before you open it to other devices.

## Umbrel

umbrelOS 2.0 and later answers on the same port over HTTP and HTTPS, and its
certificate covers the addresses of the Tailscale and NetBird apps too.

1. Open `https://<address>:8735` with the address you use now, for example
   `https://100.64.0.10:8735` or `https://umbrel.local:8735`.
2. The browser may show a privacy warning the first time, because the
   certificate comes from your Umbrel. Check that the address is your Umbrel's,
   then continue.

Use the IP address over a VPN. The dashboard refuses a `ts.net` name on Umbrel,
which has no setting to allow it.

## Tailscale Serve

Tailscale can put a trusted certificate in front of the dashboard. It stays
reachable from your tailnet only.

1. In the Tailscale admin console, open **DNS**, turn on **MagicDNS** and choose
   **Enable HTTPS** under HTTPS Certificates. The names of machines that get a
   certificate appear in a public log, so rename the machine first if its name
   is private.
2. Run this on the server, with your dashboard port at the end:

   ```bash
   tailscale serve --bg --https=8443 http://127.0.0.1:8735
   ```

   If Tailscale runs in a container, run it in that container's shell. The
   container must use the host network, which is the default of the TrueNAS app.

   `127.0.0.1` works as long as the dashboard port is published on all addresses
   or on `127.0.0.1`. If you bound it to one address of the server (**Host IPs** on
   TrueNAS), add `127.0.0.1` there. If port `8443` is taken, pick another one.
3. Allow the name it prints, without `https://` and the port, for example
   `nas.example.ts.net`:
   - **TrueNAS**: edit the Decred Pulse app and add it under **Allowed Hosts**.
   - **ZimaOS**: set `DASHBOARD_ALLOWED_HOSTS` in the app's settings.
   - **Docker Compose**: set `DASHBOARD_ALLOWED_HOSTS=nas.example.ts.net` in
     `.env` and run `docker compose up -d dashboard`.
4. Open `https://nas.example.ts.net:8443`.

Turn it off with `tailscale serve --https=8443 off`. Do not use
`tailscale funnel`: it opens the dashboard to the whole internet.

## Reverse proxy

NetBird gives the server a name but no certificate for it, so something has to
serve HTTPS in front of the dashboard:

- **Your own domain** with Caddy, Traefik or nginx. Point the name at the VPN or
  home address of the server. The certificate then has to be issued with a DNS
  challenge, because the address cannot be reached from the internet. See
  [Production Deployment](production.md) for a proxy setup.
- **NetBird's reverse proxy** with NetBird-only access, which limits it to your
  own peers. It is in beta and not available on every NetBird setup. See the
  [NetBird documentation](https://docs.netbird.io/manage/reverse-proxy).

Pass the browser's `Host` header and WebSocket connections through to the
dashboard, and allow the name as in step 3 of [Tailscale Serve](#tailscale-serve).

## SSH tunnel

This needs no certificate, but works only on a computer with SSH access to the
server:

```bash
ssh -L 8135:127.0.0.1:8735 user@<server>
```

Leave it running and open `http://localhost:8135`.

## If it does not work

- **"Calls need a secure connection"**: the page is still open over `http://`.
- **"host not served by this dashboard"**: the name is not allowed yet, see
  step 3 of [Tailscale Serve](#tailscale-serve).
- **"Calls require Chrome 130+ or Firefox 130+"**: the connection is fine, the
  browser lacks the audio encoder. Use a recent Chrome, Edge or Firefox.
- **No microphone or camera**: allow both for this address in the browser's site
  settings.
