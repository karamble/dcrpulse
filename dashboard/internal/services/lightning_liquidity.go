// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"dcrpulse/internal/rpc"
	"dcrpulse/internal/types"

	"github.com/decred/dcrlnd/lnrpc"
	lpclient "github.com/decred/dcrlnlpd/client"
)

var lpLookupIPAddr = func(ctx context.Context, host string) ([]net.IPAddr, error) {
	return net.DefaultResolver.LookupIPAddr(ctx, host)
}

// liquidityDefault is the built-in liquidity provider per network, mirroring
// bisonrelay's client_onboard.go onboardOpenInboundChan defaults.
type liquidityDefault struct {
	server  string
	certPEM string
}

const hub0MainnetCertPEM = `-----BEGIN CERTIFICATE-----
MIIBwzCCAWigAwIBAgIQJNKWfgRSQnnMdBwKsVshhTAKBggqhkjOPQQDAjAxMREw
DwYDVQQKEwhkY3JsbmxwZDEcMBoGA1UEAxMTaHViMC5iaXNvbnJlbGF5Lm9yZzAe
Fw0yNDA5MTIxNTMyNTVaFw0zNDA5MTExNTMyNTVaMDExETAPBgNVBAoTCGRjcmxu
bHBkMRwwGgYDVQQDExNodWIwLmJpc29ucmVsYXkub3JnMFkwEwYHKoZIzj0CAQYI
KoZIzj0DAQcDQgAE8BvBcDlzJs+DLRHa08bLVx1ya9S+PX+b7obfhq45VdkenSNt
xk9OJZUGnpTkDbt1CBLjQg6RRqYkADYviCuDfaNiMGAwDgYDVR0PAQH/BAQDAgKE
MA8GA1UdEwEB/wQFMAMBAf8wHQYDVR0OBBYEFBkc97rEXLNm3S/166Q7OqOoBuwd
MB4GA1UdEQQXMBWCE2h1YjAuYmlzb25yZWxheS5vcmcwCgYIKoZIzj0EAwIDSQAw
RgIhAKW0WpOpb0HyXofI1ML0Yu29NqU+WNwyOVzD9IlOluerAiEA84ltFlil8D1i
L6izsBzTqk6GKYSfl095BKOGyIrT+1c=
-----END CERTIFICATE-----`

var liquidityDefaults = map[string]liquidityDefault{
	"mainnet": {server: "https://hub0.bisonrelay.org:9130", certPEM: hub0MainnetCertPEM},
	"simnet":  {server: "https://127.0.0.1:29130"},
}

// liquidityNetwork resolves the active network from dcrlnd itself so the
// default LP always matches the node the payment will flow through.
func liquidityNetwork(ctx context.Context) (string, error) {
	lnc := rpc.Dcrlnd()
	if lnc.Lightning == nil {
		return "", fmt.Errorf("dcrlnd not available")
	}
	info, err := lnc.Lightning.GetInfo(ctx, &lnrpc.GetInfoRequest{})
	if err != nil {
		return "", fmt.Errorf("GetInfo: %w", err)
	}
	if len(info.Chains) == 0 || info.Chains[0].Chain != "decred" {
		return "", fmt.Errorf("not connected to a decred lightning network")
	}
	return info.Chains[0].Network, nil
}

// GetLiquidityDefaults returns the built-in LP server + cert for the active
// network so the request wizard can pre-fill them. Server is empty when the
// network has no default (e.g. testnet).
func GetLiquidityDefaults(ctx context.Context) (*types.LiquidityDefaults, error) {
	network, err := liquidityNetwork(ctx)
	if err != nil {
		return nil, err
	}
	d := liquidityDefaults[network]
	return &types.LiquidityDefaults{
		Network: network,
		Server:  d.server,
		CertPEM: d.certPEM,
	}, nil
}

// resolveServerCert applies the network defaults for fields the caller left
// blank, mirroring how bruig pre-fills from its built-in table, then validates
// the address that will be used.
func resolveServerCert(ctx context.Context, server, certPEM string) (string, []byte, bool, error) {
	server = strings.TrimSpace(server)
	certPEM = strings.TrimSpace(certPEM)
	network, err := liquidityNetwork(ctx)
	if err != nil {
		return "", nil, false, err
	}
	d := liquidityDefaults[network]
	if server == "" {
		server = d.server
	}
	if certPEM == "" {
		certPEM = d.certPEM
	}
	if server == "" {
		return "", nil, false, fmt.Errorf("no liquidity provider server configured for this network")
	}
	allowNonPublic := network == "simnet" || (d.server != "" && server == d.server)
	server, err = checkLPServer(ctx, server, d.server, network)
	if err != nil {
		return "", nil, false, err
	}
	var certBytes []byte
	if certPEM != "" {
		certBytes = []byte(certPEM)
	}
	return server, certBytes, allowNonPublic, nil
}

// checkLPServer validates a liquidity provider address before it is used. The
// dcrlnlpd client builds its own http.Client and exposes no dial, redirect or
// timeout hook, so the address itself is all there is to check. The built-in
// default is accepted as supplied: the request wizard pre-fills the field from
// it, and on simnet it points at localhost.
func checkLPServer(ctx context.Context, server, defaultServer, network string) (string, error) {
	if defaultServer != "" && server == defaultServer {
		return server, nil
	}
	if !strings.Contains(server, "://") {
		server = "https://" + server
	}
	server = strings.TrimRight(server, "/")
	// The client appends its request path to this address, so a query or
	// fragment would truncate it.
	if strings.ContainsAny(server, "?#") {
		return "", fmt.Errorf("liquidity provider address must not contain a query or fragment")
	}
	u, err := url.Parse(server)
	if err != nil {
		return "", fmt.Errorf("invalid liquidity provider address: %w", err)
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && network == "simnet") {
		return "", fmt.Errorf("liquidity provider address must use https")
	}
	host := u.Hostname()
	if host == "" {
		return "", fmt.Errorf("liquidity provider address must include a host")
	}
	// Simnet providers run on localhost.
	if network == "simnet" {
		return server, nil
	}
	if ip := net.ParseIP(host); ip != nil {
		if disallowedProbeIP(ip) {
			return "", fmt.Errorf("refusing to connect to non-public address %s", ip)
		}
		return server, nil
	}
	ips, err := lpLookupIPAddr(ctx, host)
	if err != nil {
		return "", fmt.Errorf("liquidity provider address: %w", err)
	}
	if len(ips) == 0 {
		return "", fmt.Errorf("liquidity provider address: no IP addresses found")
	}
	for _, ip := range ips {
		if disallowedProbeIP(ip.IP) {
			return "", fmt.Errorf("refusing to connect to non-public address %s", ip.IP)
		}
	}
	return server, nil
}

// startHardenedLPProxy interposes an ephemeral loopback HTTP listener in front
// of lpclient.New (which builds an unconfigurable http.Client) so outbound LP
// requests refuse HTTP redirects, re-verify and pin public IPs at dial time,
// and strip arbitrary upstream error response bodies.
func startHardenedLPProxy(targetBase string, certBytes []byte, allowNonPublic bool) (string, func(), error) {
	var tlsCfg *tls.Config
	if len(certBytes) > 0 {
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(certBytes) {
			return "", nil, fmt.Errorf("failed to parse certificates")
		}
		tlsCfg = &tls.Config{
			RootCAs:    pool,
			MinVersion: tls.VersionTLS12,
		}
	}

	tr := &http.Transport{
		DisableKeepAlives: true,
		TLSClientConfig:   tlsCfg,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			d := &net.Dialer{Timeout: 15 * time.Second}
			if ip := net.ParseIP(host); ip != nil {
				if !allowNonPublic && disallowedProbeIP(ip) {
					return nil, fmt.Errorf("refusing to connect to non-public address %s", ip)
				}
				return d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			}
			ips, err := lpLookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			if len(ips) == 0 {
				return nil, fmt.Errorf("no IP addresses resolved for %s", host)
			}
			for _, ip := range ips {
				if !allowNonPublic && disallowedProbeIP(ip.IP) {
					return nil, fmt.Errorf("refusing to connect to non-public address %s", ip.IP)
				}
			}
			return d.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
		},
	}
	upstream := &http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return fmt.Errorf("redirects are not allowed")
		},
		Transport: tr,
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, fmt.Errorf("start liquidity proxy: %w", err)
	}

	srv := &http.Server{
		ReadHeaderTimeout: 10 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || !strings.HasPrefix(r.URL.Path, "/api/v1/") {
				http.Error(w, "invalid LP request", http.StatusBadRequest)
				return
			}
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
			if err != nil {
				http.Error(w, "invalid LP request body", http.StatusRequestEntityTooLarge)
				return
			}
			upReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, targetBase+r.URL.Path, bytes.NewReader(body))
			if err != nil {
				http.Error(w, "invalid LP upstream URL", http.StatusBadGateway)
				return
			}
			if ct := r.Header.Get("Content-Type"); ct != "" {
				upReq.Header.Set("Content-Type", ct)
			}
			resp, err := upstream.Do(upReq)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
				w.WriteHeader(resp.StatusCode)
				_, _ = fmt.Fprintf(w, "HTTP %d", resp.StatusCode)
				return
			}
			if ct := resp.Header.Get("Content-Type"); ct != "" {
				w.Header().Set("Content-Type", ct)
			}
			w.WriteHeader(http.StatusOK)
			_, _ = io.Copy(w, io.LimitReader(resp.Body, 1<<20))
		}),
	}
	go func() { _ = srv.Serve(ln) }()

	var once sync.Once
	closeFn := func() {
		once.Do(func() {
			_ = srv.Close()
			tr.CloseIdleConnections()
		})
	}
	return "http://" + ln.Addr().String(), closeFn, nil
}

// lpErr bounds an error surfaced by the dcrlnlpd client: on a non-200 it
// embeds the provider's whole response body in the error text.
func lpErr(err error) error {
	const max = 512
	s := err.Error()
	if len(s) <= max {
		return err
	}
	return errors.New(strings.ToValidUTF8(s[:max], "") + " ... (truncated)")
}

// errEstimateAbort is returned from the PolicyFetched callback during the
// estimate phase to abort RequestChannel before any side effects; the
// dcrlnlpd client only connects to the LP peer and requests the invoice
// after PolicyFetched returns nil.
var errEstimateAbort = errors.New("liquidity estimate complete")

// liquidityQuote prices one provider policy for the requested channel size.
// Both the estimate and the live confirmation hand the caller this same shape,
// so the figures a user is shown cannot drift from the ones that are checked.
func liquidityQuote(chanSizeAtoms int64, p lpclient.ServerPolicy) types.LiquidityEstimateResponse {
	return types.LiquidityEstimateResponse{
		ChanSizeAtoms:          chanSizeAtoms,
		EstimatedFeeAtoms:      int64(lpclient.EstimatedInvoiceAmount(uint64(chanSizeAtoms), p.ChanInvoiceFeeRate)),
		MinChanSizeAtoms:       int64(p.MinChanSize),
		MaxChanSizeAtoms:       int64(p.MaxChanSize),
		MaxNbChannels:          uint32(p.MaxNbChannels),
		MinChanLifetimeSeconds: int64(p.MinChanLifetime / time.Second),
		Node:                   p.Node.String(),
		Addresses:              p.NodeAddresses,
	}
}

// LiquidityConfirmer decides whether to pay the fee the provider's live policy
// implies. It runs before anything is paid, so returning an error aborts the
// request with nothing spent. RequestLiquidityChannel takes one as a required
// argument: there is no zero value meaning "pay whatever is asked".
type LiquidityConfirmer func(ctx context.Context, quote types.LiquidityEstimateResponse) error

// ApprovedFeeCeiling confirms a quote against a ceiling the caller named in
// advance. A zero ceiling approves a free channel and nothing more, so a caller
// that names no ceiling cannot pay anything.
func ApprovedFeeCeiling(atoms int64) LiquidityConfirmer {
	return func(_ context.Context, q types.LiquidityEstimateResponse) error {
		if q.EstimatedFeeAtoms > atoms {
			return fmt.Errorf("liquidity provider quotes a fee of %d atoms, above the approved %d atoms; request a new estimate", q.EstimatedFeeAtoms, atoms)
		}
		return nil
	}
}

// EstimateLiquidityChannel fetches the LP policy for the requested channel
// size and returns the estimated fee plus the policy limits without paying
// anything. The dcrlnlpd client validates size bounds, the per-node channel
// limit, outbound capacity and the payment route BEFORE PolicyFetched, so
// those failures surface here as the raw library errors.
// ErrLiquidityOverTor refuses a liquidity request while Tor is on. The
// provider client dials directly with no way to route it through Tor, and the
// request carries this node's Lightning identity.
var ErrLiquidityOverTor = errors.New("liquidity requests cannot go through Tor yet, so they are refused while Tor is on; turn Tor off to request inbound liquidity")

// liquidityTorEnabled is the Tor check the liquidity calls make; a variable so
// tests can pin it.
var liquidityTorEnabled = func() bool { return ReadTorSettings().Enabled }

func EstimateLiquidityChannel(ctx context.Context, req *types.RequestLiquidityEstimateRequest) (*types.LiquidityEstimateResponse, error) {
	if req.ChanSizeAtoms <= 0 {
		return nil, fmt.Errorf("chanSizeAtoms must be positive")
	}
	if liquidityTorEnabled() {
		return nil, ErrLiquidityOverTor
	}
	lnc := rpc.Dcrlnd()
	if lnc.Lightning == nil {
		return nil, fmt.Errorf("dcrlnd not available")
	}
	server, certBytes, allowNonPublic, err := resolveServerCert(ctx, req.Server, req.CertPEM)
	if err != nil {
		return nil, err
	}
	proxyAddr, closeProxy, err := startHardenedLPProxy(server, certBytes, allowNonPublic)
	if err != nil {
		return nil, err
	}
	defer closeProxy()
	var out types.LiquidityEstimateResponse
	c, err := lpclient.New(lpclient.Config{
		LC:      lnc.Lightning,
		Address: proxyAddr,
		PolicyFetched: func(p lpclient.ServerPolicy) error {
			out = liquidityQuote(req.ChanSizeAtoms, p)
			return errEstimateAbort
		},
	})
	if err != nil {
		return nil, err
	}
	err = c.RequestChannel(ctx, uint64(req.ChanSizeAtoms))
	if errors.Is(err, errEstimateAbort) {
		return &out, nil
	}
	if err != nil {
		return nil, lpErr(err)
	}
	return nil, fmt.Errorf("liquidity estimate did not abort as expected")
}

// RequestLiquidityChannel confirms the provider's live fee through confirm and,
// if that returns nil, pays the LP and returns once its channel to us is seen
// pending. The confirmation runs on the caller's context, so a caller that goes
// away aborts before anything is paid. dcrlnlpd's RequestChannel only returns when the channel is
// fully OPEN (several confirmations), so it runs detached on a background
// context and the HTTP caller is answered at the PendingChannel callback;
// cancelling the watcher at that point would not stop the LP-driven open
// anyway, but letting it run keeps the event stream observed.
func RequestLiquidityChannel(ctx context.Context, req *types.RequestLiquidityRequest,
	confirm LiquidityConfirmer) (*types.RequestLiquidityResponse, error) {

	// Above the client check on purpose: below it a caller reads "dcrlnd not
	// available" and never learns the real reason. The size guard also keeps a
	// negative from wrapping through the uint64 the pricing takes.
	if req.ChanSizeAtoms <= 0 {
		return nil, fmt.Errorf("chanSizeAtoms must be positive")
	}
	if confirm == nil {
		return nil, fmt.Errorf("no fee confirmation supplied")
	}
	if liquidityTorEnabled() {
		return nil, ErrLiquidityOverTor
	}
	lnc := rpc.Dcrlnd()
	if lnc.Lightning == nil {
		return nil, fmt.Errorf("dcrlnd not available")
	}
	server, certBytes, allowNonPublic, err := resolveServerCert(ctx, req.Server, req.CertPEM)
	if err != nil {
		return nil, err
	}
	proxyAddr, closeProxy, err := startHardenedLPProxy(server, certBytes, allowNonPublic)
	if err != nil {
		return nil, err
	}
	type pendingChan struct {
		chanPoint string
		capacity  uint64
	}
	pendingCh := make(chan pendingChan, 1)
	doneCh := make(chan error, 1)
	c, err := lpclient.New(lpclient.Config{
		LC:      lnc.Lightning,
		Address: proxyAddr,
		// Upstream calls this after it has priced the channel and before it
		// asks for the invoice, so refusing here costs nothing.
		PolicyFetched: func(p lpclient.ServerPolicy) error {
			return confirm(ctx, liquidityQuote(req.ChanSizeAtoms, p))
		},
		PendingChannel: func(chanID string, capacity uint64) {
			select {
			case pendingCh <- pendingChan{chanPoint: chanID, capacity: capacity}:
			default:
			}
		},
	})
	if err != nil {
		closeProxy()
		return nil, err
	}
	// Bounded so an LP that never broadcasts cannot leak the channel-events
	// stream forever; normal opens complete well within this.
	runCtx, runCancel := context.WithTimeout(context.Background(), 2*time.Hour)
	go func() {
		defer closeProxy()
		defer runCancel()
		doneCh <- c.RequestChannel(runCtx, uint64(req.ChanSizeAtoms))
	}()
	select {
	case p := <-pendingCh:
		return &types.RequestLiquidityResponse{
			ChannelPoint:  p.chanPoint,
			CapacityAtoms: int64(p.capacity),
		}, nil
	case err := <-doneCh:
		// The provider flow already ran, so a failure here says nothing about
		// whether the fee was paid.
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrSpendStarted, lpErr(err))
		}
		return nil, fmt.Errorf("channel opened without an observed pending event")
	case <-ctx.Done():
		// RequestChannel keeps running on its own context, so the caller giving
		// up does not stop the payment.
		return nil, fmt.Errorf("%w: %w", ErrSpendStarted, ctx.Err())
	}
}
