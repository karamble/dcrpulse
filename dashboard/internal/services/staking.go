// Copyright (c) 2015-2025 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"dcrpulse/internal/config"
	"dcrpulse/internal/rpc"
	"dcrpulse/internal/types"
	"dcrpulse/internal/utils"

	pb "decred.org/dcrwallet/v5/rpc/walletrpc"
	"github.com/decred/dcrd/chaincfg/chainhash"
	"github.com/decred/dcrd/dcrutil/v4"
)

const (
	vspRegistryURL    = "https://api.decred.org/?c=vsp"
	vspInfoPathV3     = "/api/v3/vspinfo"
	vspCacheTTL       = 24 * time.Hour
	vspProbeTimeout   = 5 * time.Second
	vspRegistryTimout = 8 * time.Second
)

var (
	vspCacheMu   sync.RWMutex
	vspCache     []types.VSPInfo
	vspCacheTime time.Time
)

// VSPListingEnabled reports whether the VSP-registry external-request toggle is on.
func VSPListingEnabled() bool {
	return ExternalRequestAllowed(config.ExternalRequestVSPListing)
}

// ListVSPs returns the public registry of VSPs. Honors the global
// stakepool_listing toggle - when disabled, returns (nil, nil) without
// any outbound HTTP. Otherwise fetches and caches the slice for
// vspCacheTTL to avoid hammering api.decred.org.
func ListVSPs(ctx context.Context) ([]types.VSPInfo, error) {
	if !VSPListingEnabled() {
		return nil, nil
	}

	vspCacheMu.RLock()
	if time.Since(vspCacheTime) < vspCacheTTL && vspCache != nil {
		cached := vspCache
		vspCacheMu.RUnlock()
		return cached, nil
	}
	vspCacheMu.RUnlock()

	fetched, err := fetchVSPRegistry(ctx)
	if err != nil {
		return nil, err
	}

	vspCacheMu.Lock()
	vspCache = fetched
	vspCacheTime = time.Now()
	vspCacheMu.Unlock()
	return fetched, nil
}

// GetUsedVSPs returns the per-wallet used_vsps history sorted by
// LastUsed descending. Returns (nil, nil) if no entries exist.
func GetUsedVSPs(ctx context.Context) ([]types.VSPInfo, error) {
	network, err := CurrentNetwork(ctx)
	if err != nil || network == "" {
		return nil, nil
	}
	wc, err := config.LoadWalletCfg(network, CurrentWalletName())
	if err != nil {
		return nil, err
	}
	m, err := wc.UsedVSPs()
	if err != nil || len(m) == 0 {
		return nil, err
	}
	out := make([]types.VSPInfo, 0, len(m))
	for _, v := range m {
		out = append(out, types.VSPInfo{
			Host:          v.Host,
			PubKey:        v.Pubkey,
			FeePercentage: v.FeePercentage,
			VspdVersion:   v.VspdVersion,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return m[out[i].Host].LastUsed > m[out[j].Host].LastUsed
	})
	return out, nil
}

// rememberVSPUsed upserts a VSP into the per-wallet used_vsps map.
// Idempotent. Errors are logged and swallowed so the calling action
// (ticket purchase, autobuyer start, etc.) is not blocked by a
// best-effort persistence write.
func rememberVSPUsed(ctx context.Context, host, pubkey string) {
	if host == "" {
		return
	}
	network, err := CurrentNetwork(ctx)
	if err != nil || network == "" {
		stkeLog.Warnf("rememberVSPUsed: skipping, network not resolved: %v", err)
		return
	}
	wc, err := config.LoadWalletCfg(network, CurrentWalletName())
	if err != nil {
		stkeLog.Warnf("rememberVSPUsed: load wallet cfg: %v", err)
		return
	}
	meta := config.VSPMetadata{
		Host:     host,
		Pubkey:   pubkey,
		LastUsed: time.Now().Unix(),
	}
	// Best-effort enrich with the live fee% + vspd version so the stored entry
	// matches Decrediton's used_vsps (host + pubkey + fee + version). GetVSPInfo
	// applies its own probe timeout; a failure just leaves them unset.
	if info, perr := GetVSPInfo(ctx, host); perr == nil {
		meta.FeePercentage = info.FeePercentage
		meta.VspdVersion = info.VspdVersion
		if meta.Pubkey == "" {
			meta.Pubkey = info.PubKey
		}
	}
	if err := wc.UpsertUsedVSP(meta); err != nil {
		stkeLog.Warnf("rememberVSPUsed: upsert: %v", err)
		return
	}
	if err := wc.Save(); err != nil {
		stkeLog.Warnf("rememberVSPUsed: save: %v", err)
		return
	}
	// The autobuyer settings report this host's pubkey.
	invalidateAutobuyerSettings()
}

func fetchVSPRegistry(ctx context.Context) ([]types.VSPInfo, error) {
	rctx, cancel := context.WithTimeout(ctx, vspRegistryTimout)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodGet, vspRegistryURL, nil)
	if err != nil {
		return nil, fmt.Errorf("vsp registry request: %w", err)
	}
	resp, err := externalHTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("vsp registry: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("vsp registry: status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read vsp registry body: %w", err)
	}
	// Response shape: { "host1": { "feepercentage": ..., ... }, "host2": {...} }
	var raw map[string]struct {
		PubKey            string  `json:"pubkey"`
		Network           string  `json:"network"`
		APIVersions       []int   `json:"apiversions"`
		FeePercentage     float64 `json:"feepercentage"`
		VspdVersion       string  `json:"vspdversion"`
		BlockHeight       uint32  `json:"blockheight"`
		NetworkProportion float64 `json:"estimatednetworkproportion"`
		Voting            uint32  `json:"voting"`
		Voted             uint32  `json:"voted"`
		Expired           uint32  `json:"expired"`
		Missed            uint32  `json:"missed"`
		Closed            bool    `json:"closed"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("decode vsp registry: %w", err)
	}
	out := make([]types.VSPInfo, 0, len(raw))
	for host, v := range raw {
		if v.Closed {
			continue
		}
		out = append(out, types.VSPInfo{
			Host:              host,
			PubKey:            v.PubKey,
			Network:           v.Network,
			APIVersions:       v.APIVersions,
			FeePercentage:     v.FeePercentage,
			VspdVersion:       v.VspdVersion,
			BlockHeight:       v.BlockHeight,
			NetworkProportion: v.NetworkProportion,
			Voting:            v.Voting,
			Voted:             v.Voted,
			Expired:           v.Expired,
			Missed:            v.Missed,
		})
	}
	return out, nil
}

var disallowedProbePrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),       // RFC 1122 "this host on this network"
	netip.MustParsePrefix("100.64.0.0/10"),   // RFC 6598 Shared Address Space (CGNAT / Tailscale / Alibaba IMDS)
	netip.MustParsePrefix("192.0.0.0/24"),    // RFC 6890 IETF Protocol Assignments
	netip.MustParsePrefix("192.0.2.0/24"),    // RFC 5737 TEST-NET-1
	netip.MustParsePrefix("198.18.0.0/15"),   // RFC 2544 Benchmarking
	netip.MustParsePrefix("198.51.100.0/24"), // RFC 5737 TEST-NET-2
	netip.MustParsePrefix("203.0.113.0/24"),  // RFC 5737 TEST-NET-3
	netip.MustParsePrefix("240.0.0.0/4"),     // RFC 1112 Reserved
	netip.MustParsePrefix("255.255.255.255/32"),
	netip.MustParsePrefix("64:ff9b::/96"),   // RFC 6052 IPv4-IPv6 Translation
	netip.MustParsePrefix("64:ff9b:1::/48"), // RFC 8215 Local-Use NAT64
	netip.MustParsePrefix("100::/64"),       // RFC 6666 Discard-Only
	netip.MustParsePrefix("2001::/32"),      // RFC 4380 Teredo
	netip.MustParsePrefix("2001:db8::/32"),  // RFC 3849 Documentation
	netip.MustParsePrefix("2002::/16"),      // RFC 3056 6to4
}

// disallowedProbeIP reports whether ip is in a range an outbound probe must not
// reach, so a user-supplied VSP host cannot be used to reach the local host, the
// docker network, mesh/CGNAT interfaces, or a cloud metadata service (SSRF).
func disallowedProbeIP(ip net.IP) bool {
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	addr = addr.Unmap()
	if !addr.IsValid() || !addr.IsGlobalUnicast() || addr.IsLoopback() ||
		addr.IsPrivate() || addr.IsUnspecified() || addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() || addr.IsMulticast() {
		return true
	}
	for _, p := range disallowedProbePrefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// publicHTTPClient reaches hosts a user named: VSP probes and the Decred Pulse
// bot. It refuses redirects and refuses to connect to any non-public address,
// dialing the validated IP directly to avoid a DNS-rebinding window between
// the check and the connect. Timeouts come from the request contexts.
var publicHTTPClient = &http.Client{
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return fmt.Errorf("redirects are not allowed")
	},
	Transport: &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		// The dial path below depends on the live Tor toggle; without
		// keep-alives no pooled connection can outlive a flip.
		DisableKeepAlives: true,
		DialContext:       dialPublic,
	},
}

// dialPublic opens a connection to a host a user named, and only to a public
// address: with Tor on it goes through Tor, otherwise the name is resolved
// here, every address is checked and the checked one is dialed. A caller that
// follows redirects stays covered, since each new connection comes through it.
func dialPublic(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	lower := strings.ToLower(host)
	if lower == "localhost" || strings.HasSuffix(lower, ".localhost") {
		return nil, fmt.Errorf("refusing to connect to non-public host %s", host)
	}
	// Over Tor the hostname goes to the proxy unresolved: a local
	// lookup would leak DNS, and the connection originates at the
	// exit, away from any address the rebind guard protects. A
	// literal non-public IP is still refused.
	if ReadTorSettings().Enabled {
		if ip := net.ParseIP(host); ip != nil && disallowedProbeIP(ip) {
			return nil, fmt.Errorf("refusing to connect to non-public address %s", ip)
		}
		return dialTorSOCKS(ctx, network, addr)
	}
	if strings.HasSuffix(lower, ".onion") {
		return nil, fmt.Errorf("refusing to resolve .onion host %s without Tor enabled", host)
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	for _, ip := range ips {
		if disallowedProbeIP(ip.IP) {
			return nil, fmt.Errorf("refusing to connect to non-public address %s", ip.IP)
		}
	}
	d := &net.Dialer{Timeout: 15 * time.Second}
	return d.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
}

// ErrVSPAddress marks an address the caller supplied that cannot be probed, as
// opposed to a probe that was made and failed. The two deserve different
// answers: one is the caller's to fix.
var ErrVSPAddress = errors.New("invalid vsp address")

// vspBaseURL normalises a VSP address to an https base the request path can be
// appended to. VSP communication is https only, so the scheme is forced even
// when a http:// address was supplied.
func vspBaseURL(host string) (string, error) {
	// Strip the scheme before trimming slashes, or a bare "https://" trims to
	// "https:" and is then read as the host.
	host = strings.TrimSpace(host)
	host = strings.TrimPrefix(strings.TrimPrefix(host, "https://"), "http://")
	host = strings.TrimRight(host, "/")
	if host == "" {
		return "", fmt.Errorf("%w: must include a host", ErrVSPAddress)
	}
	// The request path is appended to this address, so a query or fragment
	// would take the path with it.
	if strings.ContainsAny(host, "?#") {
		return "", fmt.Errorf("%w: must not contain a query or fragment", ErrVSPAddress)
	}
	base := "https://" + host
	u, err := url.Parse(base)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrVSPAddress, err)
	}
	if u.Hostname() == "" {
		return "", fmt.Errorf("%w: must include a host", ErrVSPAddress)
	}
	return base, nil
}

// GetVSPInfo probes a single VSP host's /api/v3/vspinfo for its pubkey + fee.
func GetVSPInfo(ctx context.Context, host string) (*types.VSPInfo, error) {
	host, err := vspBaseURL(host)
	if err != nil {
		return nil, err
	}
	rctx, cancel := context.WithTimeout(ctx, vspProbeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodGet, host+vspInfoPathV3, nil)
	if err != nil {
		return nil, fmt.Errorf("vsp info request: %w", err)
	}
	resp, err := publicHTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("vsp info: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("vsp info: status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return nil, err
	}
	var raw struct {
		PubKey        string  `json:"pubkey"`
		Network       string  `json:"network"`
		APIVersions   []int   `json:"apiversions"`
		FeePercentage float64 `json:"feepercentage"`
		VspdVersion   string  `json:"vspdversion"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("decode vsp info: %w", err)
	}
	return &types.VSPInfo{
		Host:          strings.TrimPrefix(strings.TrimPrefix(host, "https://"), "http://"),
		PubKey:        raw.PubKey,
		Network:       raw.Network,
		APIVersions:   raw.APIVersions,
		FeePercentage: raw.FeePercentage,
		VspdVersion:   raw.VspdVersion,
	}, nil
}

var (
	ticketPurchaseMu     sync.Mutex
	ticketPurchaseActive bool
)

// IsTicketPurchaseInProgress reports whether a manual ticket purchase is
// currently running. A purchase pauses and then restarts the mixer itself, so
// the mixer must not be started mid-purchase.
func IsTicketPurchaseInProgress() bool {
	ticketPurchaseMu.Lock()
	defer ticketPurchaseMu.Unlock()
	return ticketPurchaseActive
}

// tryBeginTicketPurchase marks a purchase active and returns true, or returns
// false if one is already running. Pair a true return with endTicketPurchase.
// This is the single-flight guard shared by the synchronous (plain) path and
// the background worker (privacy) path so neither can race the other, the
// mixer, or the autobuyer.
func tryBeginTicketPurchase() bool {
	ticketPurchaseMu.Lock()
	defer ticketPurchaseMu.Unlock()
	if ticketPurchaseActive {
		return false
	}
	ticketPurchaseActive = true
	return true
}

func claimTicketPurchaseSlot() error {
	mixedSpendGuardMu.Lock()
	defer mixedSpendGuardMu.Unlock()
	if IsAutobuyerRunning() {
		return fmt.Errorf("stop the ticket autobuyer before purchasing tickets")
	}
	if !tryBeginTicketPurchase() {
		return fmt.Errorf("a ticket purchase is already in progress")
	}
	return nil
}

func endTicketPurchase() {
	ticketPurchaseMu.Lock()
	ticketPurchaseActive = false
	ticketPurchaseMu.Unlock()
}

const purchaseEventBufferSize = 200

var (
	purchaseLog = eventRing[types.PurchaseEvent]{max: purchaseEventBufferSize}
	purchaseBus eventBus[types.PurchaseEvent]

	purchaseResultMu    sync.Mutex
	purchaseLastErr     string
	purchaseLastHashes  []string
	purchaseLastSplitTx string
)

// setPurchaseResult records the most recent terminal outcome of the background
// purchase worker so a reloaded page can read it via PurchaseStatusSnapshot.
func setPurchaseResult(hashes []string, splitTx, errMsg string) {
	purchaseResultMu.Lock()
	purchaseLastHashes = append([]string(nil), hashes...)
	purchaseLastSplitTx = splitTx
	purchaseLastErr = errMsg
	purchaseResultMu.Unlock()
}

// PurchaseStatusSnapshot reports whether a manual purchase is running plus the
// last terminal result. Mirrors AutobuyerStatusSnapshot.
func PurchaseStatusSnapshot() types.PurchaseStatus {
	purchaseResultMu.Lock()
	defer purchaseResultMu.Unlock()
	return types.PurchaseStatus{
		InProgress:   IsTicketPurchaseInProgress(),
		LastError:    purchaseLastErr,
		TicketHashes: append([]string(nil), purchaseLastHashes...),
		SplitTxHash:  purchaseLastSplitTx,
	}
}

// LastPurchaseEvents returns up to n most-recent purchase events, oldest first.
// A reconnecting WebSocket replays these, so a page reload during a long mixed
// purchase still receives the terminal "done"/"error" event.
func LastPurchaseEvents(n int) []types.PurchaseEvent {
	return purchaseLog.last(n)
}

// SubscribePurchaseEvents returns a channel receiving every future purchase
// event plus a cleanup func to call when the subscriber detaches.
func SubscribePurchaseEvents() (<-chan types.PurchaseEvent, func()) {
	return purchaseBus.subscribe(32)
}

func emitPurchaseEvent(ev types.PurchaseEvent) {
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}
	purchaseLog.add(ev)
	purchaseBus.publish(ev)
}

func recordPurchaseEvent(level, msg string) {
	emitPurchaseEvent(types.PurchaseEvent{Level: level, Message: msg, Kind: "progress"})
}

// StartPurchaseWorker dispatches a privacy/mixed ticket purchase to a background
// goroutine and returns immediately. The purchase pauses the mixer, CSPP-mixes
// the split transaction (which only forms every ~10 minutes) and buys the
// ticket, so it cannot fit in a single HTTP round-trip. Progress and the
// terminal result/error are emitted as purchase events and streamed to the
// frontend over the purchase-events WebSocket. The passphrase is copied because
// the goroutine outlives the request and the caller zeroes its own slice.
func StartPurchaseWorker(accts TicketAccounts, numTickets uint32, vspHost, vspPubkey string, passphrase []byte) error {
	if IsAutobuyerRunning() {
		return fmt.Errorf("stop the ticket autobuyer before purchasing tickets")
	}
	if rpc.WalletGrpcClient == nil {
		return fmt.Errorf("wallet gRPC client not initialized")
	}
	if numTickets == 0 {
		return fmt.Errorf("numTickets must be > 0")
	}
	if vspHost == "" || vspPubkey == "" {
		return fmt.Errorf("vspHost and vspPubkey are required")
	}
	// Check the passphrase before detaching: once the worker is running the
	// caller has its 202 and a failure could only be reported as an event.
	// Against the account the purchase will unlock, which on a privacy wallet
	// is the mixed account rather than the one the caller named.
	verifyCtx, verifyCancel := context.WithTimeout(context.Background(), 10*time.Second)
	err := verifyAccountPassphrase(verifyCtx, accts.Source, passphrase)
	verifyCancel()
	if err != nil {
		return err
	}
	if err := claimTicketPurchaseSlot(); err != nil {
		return err
	}

	passCopy := append([]byte(nil), passphrase...)
	setPurchaseResult(nil, "", "") // clear any prior result while this one runs
	recordPurchaseEvent("info", fmt.Sprintf(
		"Purchasing %d mixed ticket(s). Funds are CSPP-mixed before the ticket is bought, which can take up to ~10 minutes.",
		numTickets))

	go func() {
		defer endTicketPurchase()
		defer utils.Zero(passCopy)

		// Detached context: the request context is cancelled once the 202 is
		// written, so the worker owns its own. No deadline is set: PurchaseTickets
		// with mixing pairs the CoinShuffle++ split only on epoch boundaries (10
		// min on mainnet) plus a 20-60s trickle delay per ticket, so any fixed
		// budget can be exceeded. dcrwallet drives the timing; the autobuyer's
		// RunTicketBuyer stream runs deadline-free for the same reason.
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		resp, err := purchaseTicketsCore(ctx, 0, accts, numTickets, vspHost, vspPubkey, passCopy)
		if err != nil {
			setPurchaseResult(nil, "", err.Error())
			emitPurchaseEvent(types.PurchaseEvent{Level: "error", Kind: "error", Message: "Purchase failed: " + err.Error()})
			return
		}
		setPurchaseResult(resp.TicketHashes, resp.SplitTxHash, "")
		msg := "Tickets purchased"
		if len(resp.TicketHashes) > 0 {
			msg = "Tickets purchased: " + strings.Join(resp.TicketHashes, ", ")
		}
		emitPurchaseEvent(types.PurchaseEvent{
			Level:        "info",
			Kind:         "done",
			Message:      msg,
			TicketHashes: resp.TicketHashes,
			SplitTxHash:  resp.SplitTxHash,
		})
	}()
	return nil
}

// purchaseTimeout bounds a detached synchronous purchase. It sits above
// dcrwallet's own ceilings, so it frees this side on a hang rather than
// interrupting work that is still progressing.
const purchaseTimeout = 2 * time.Hour

// PurchaseTickets runs a ticket purchase synchronously under the single-flight
// guard. Used for plain (non-privacy) purchases, which complete quickly.
func PurchaseTickets(ctx context.Context, accts TicketAccounts, numTickets uint32, vspHost, vspPubkey string, passphrase []byte) (*types.PurchaseTicketsResponse, error) {
	if err := claimTicketPurchaseSlot(); err != nil {
		return nil, err
	}
	defer endTicketPurchase()
	return purchaseTicketsCore(ctx, purchaseTimeout, accts, numTickets, vspHost, vspPubkey, passphrase)
}

// purchaseTicketsCore calls dcrwallet's PurchaseTickets gRPC with the modern VSP
// fields. Uses lazy per-account-encryption migration on the source account. The
// caller owns the single-flight guard (see tryBeginTicketPurchase) and bounds the
// detached wallet call with spendTimeout; 0 leaves it unbounded, which the mixed
// background worker needs since CSPP pairing has no fixed ceiling.
func purchaseTicketsCore(ctx context.Context, spendTimeout time.Duration, accts TicketAccounts, numTickets uint32, vspHost, vspPubkey string, passphrase []byte) (*types.PurchaseTicketsResponse, error) {
	if rpc.WalletGrpcClient == nil {
		return nil, fmt.Errorf("wallet gRPC client not initialized")
	}
	if numTickets == 0 {
		return nil, fmt.Errorf("numTickets must be > 0")
	}
	if vspHost == "" || vspPubkey == "" {
		return nil, fmt.Errorf("vspHost and vspPubkey are required")
	}

	// The caller resolved the accounts once (ResolveTicketAccounts) and, where
	// there is a grant, checked it against them. Spend exactly those: a mixed
	// purchase funds, splits and mixes from the mixed account and sends change
	// to the unmixed one; a plain one spends the accounts as named.
	sourceAccount, changeAcct, mixed := accts.Source, accts.Change, accts.Mixed

	// The continuous mixer and a ticket purchase both spend the mixed account,
	// so they must not run together: pause a running mixer for the purchase and
	// restart it afterwards. Mirrors Decrediton's purchaseTicketsAttempt.
	if mixed && IsMixerRunning() {
		StopMixer()
		WaitForMixerStop(5 * time.Second)
		// The caller zeroes the passphrase once this returns, but a restarted
		// mixer keeps it for its lifetime, so hand it a copy.
		mixerPass := append([]byte(nil), passphrase...)
		mixerMixed, mixerChange := sourceAccount, changeAcct
		mixerWallet := ActiveWalletName()
		defer func() {
			if err := restartMixerAfterPurchase(mixerWallet, mixerPass, mixerMixed, privacyMixedAccountBranch, mixerChange); err != nil {
				stkeLog.Warnf("restart mixer after ticket purchase: %v", err)
			}
		}()
	}

	beginUnlockedOp()
	defer endUnlockedOp()

	// Verify the passphrase and make the source account usable for signing,
	// migrating to per-account encryption if needed.
	didUnlock, err := unlockAccountForSpend(ctx, sourceAccount, passphrase)
	if err != nil {
		return nil, err
	}
	if didUnlock {
		// A mixed purchase waits a full CSPP epoch, so this relock can fire long
		// after the unlock: pin it to the wallet whose account was opened.
		unlockedOn := ActiveWalletName()
		defer relockAccountFor(unlockedOn, sourceAccount, func(msg string) { stkeLog.Infof("ticket purchase: %s", msg) })
	}

	// Do not set Passphrase. The source account is already unlocked per-account
	// above, which is all dcrwallet needs to sign: funding, split, mixed, voting
	// and the VSP fee all resolve to it. Passing the passphrase would instead hold
	// a wallet-wide unlock for the whole call - and for a mixed purchase that spans
	// the CoinShuffle++ mix. Mirrors Decrediton's purchaseTickets, which omits it.
	purchaseReq := &pb.PurchaseTicketsRequest{
		Account:       sourceAccount,
		NumTickets:    numTickets,
		VspHost:       "https://" + strings.TrimPrefix(strings.TrimPrefix(vspHost, "https://"), "http://"),
		VspPubkey:     vspPubkey,
		ChangeAccount: changeAcct,
	}
	if mixed {
		purchaseReq.EnableMixing = true
		purchaseReq.MixedAccount = sourceAccount
		purchaseReq.MixedSplitAccount = sourceAccount
		purchaseReq.MixedAccountBranch = privacyMixedAccountBranch
	}

	// A cancelled caller must not interrupt this: dcrwallet publishes tickets one
	// at a time, so an interrupt leaves some live and unaccounted for.
	rpcCtx := context.WithoutCancel(ctx)
	if spendTimeout > 0 {
		var cancel context.CancelFunc
		rpcCtx, cancel = context.WithTimeout(rpcCtx, spendTimeout)
		defer cancel()
	}
	resp, err := rpc.WalletGrpcClient.PurchaseTickets(rpcCtx, purchaseReq)
	if err != nil {
		return nil, fmt.Errorf("PurchaseTickets RPC: %w: %w", ErrSpendStarted, err)
	}

	out := &types.PurchaseTicketsResponse{
		TicketHashes: make([]string, 0, len(resp.TicketHashes)),
	}
	for _, h := range resp.TicketHashes {
		if hh, herr := chainhash.NewHash(h); herr == nil {
			out.TicketHashes = append(out.TicketHashes, hh.String())
		} else {
			out.TicketHashes = append(out.TicketHashes, hex.EncodeToString(h))
		}
	}
	if len(resp.SplitTx) > 0 {
		out.SplitTxHash = hex.EncodeToString(resp.SplitTx)
	}

	// Successful purchase - remember the VSP we used for next time the
	// picker is opened, even when the registry toggle is off. Mirrors
	// Decrediton's dispatch(updateUsedVSPs(vsp)) in ControlActions.js:379.
	invalidateTicketList()
	rememberVSPUsed(ctx, vspHost, vspPubkey)

	return out, nil
}

// ListTickets streams every wallet ticket and joins each with its VSP fee
// state. Errors from the VSP-fee-status calls are non-fatal: the records are
// still returned, just without a FeeStatus value.
// The tickets page, the dashboard card, the agent tool and the vote check all
// list the same tickets, none sharing a result, and a listing costs a stream of
// every ticket ever owned plus four fee-status calls. One listing is kept for
// ticketListTTL per wallet and tip, and dropped early when this process
// changes the set: a purchase or a fee-status run.
var ticketListTTL = 10 * time.Second

var ticketListCache struct {
	mu      sync.Mutex
	wallet  string
	tip     int64
	at      time.Time
	records []types.TicketRecord
}

func invalidateTicketList() {
	ticketListCache.mu.Lock()
	ticketListCache.records = nil
	ticketListCache.mu.Unlock()
}

// ListTickets lists the wallet's tickets with fee status and maturity, from
// the recent listing when there is one.
func ListTickets(ctx context.Context) ([]types.TicketRecord, error) {
	wallet, tip := CurrentWalletName(), GetNodeSyncSnapshot().Blocks
	ticketListCache.mu.Lock()
	if c := &ticketListCache; c.records != nil && c.wallet == wallet && c.tip == tip && time.Since(c.at) < ticketListTTL {
		out := append([]types.TicketRecord(nil), c.records...)
		ticketListCache.mu.Unlock()
		return out, nil
	}
	ticketListCache.mu.Unlock()

	records, err := listTickets(ctx)
	if err != nil {
		return nil, err
	}
	ticketListCache.mu.Lock()
	ticketListCache.wallet, ticketListCache.tip, ticketListCache.at = wallet, tip, time.Now()
	ticketListCache.records = append([]types.TicketRecord(nil), records...)
	ticketListCache.mu.Unlock()
	return records, nil
}

// ticketSeen is what the autobuyer's poll needs of a ticket.
type ticketSeen struct {
	hash   string
	height int32
}

// recentTicketHashes lists tickets mined at or after sinceHeight plus the
// unmined ones: a start height with no end ranges through the unmined set in
// dcrwallet. Hash and height only; no fee status, no maturity.
func recentTicketHashes(ctx context.Context, sinceHeight int32) ([]ticketSeen, error) {
	if rpc.WalletGrpcClient == nil {
		return nil, fmt.Errorf("wallet gRPC client not initialized")
	}
	stream, err := rpc.WalletGrpcClient.GetTickets(ctx, &pb.GetTicketsRequest{StartingBlockHeight: sinceHeight})
	if err != nil {
		return nil, fmt.Errorf("GetTickets RPC: %w", err)
	}
	var out []ticketSeen
	for {
		resp, err := stream.Recv()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, fmt.Errorf("GetTickets stream: %w", err)
		}
		rec := ticketRecordFromResponse(resp)
		if rec.Hash == "" {
			continue
		}
		out = append(out, ticketSeen{hash: rec.Hash, height: rec.BlockHeight})
	}
}

func listTickets(ctx context.Context) ([]types.TicketRecord, error) {
	if rpc.WalletGrpcClient == nil {
		return nil, fmt.Errorf("wallet gRPC client not initialized")
	}

	stream, err := rpc.WalletGrpcClient.GetTickets(ctx, &pb.GetTicketsRequest{})
	if err != nil {
		return nil, fmt.Errorf("GetTickets RPC: %w", err)
	}

	records := make([]types.TicketRecord, 0, 32)
	for {
		resp, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("GetTickets stream: %w", err)
		}
		records = append(records, ticketRecordFromResponse(resp))
	}

	feeStatusByHash := fetchFeeStatusMap(ctx)
	for i := range records {
		if fs, ok := feeStatusByHash[records[i].Hash]; ok {
			records[i].FeeStatus = fs
		}
	}

	// Annotate immature tickets with the blocks remaining until they mature into
	// the live pool, using the active network's ticket-maturity parameter.
	if ticketMaturity := currentTicketMaturity(ctx); ticketMaturity > 0 {
		if bestHeight, herr := chainTip(ctx); herr == nil && bestHeight > 0 {
			for i := range records {
				if records[i].Status != "IMMATURE" || records[i].BlockHeight <= 0 {
					continue
				}
				remaining := ticketMaturity - (int32(bestHeight) - records[i].BlockHeight)
				if remaining < 0 {
					remaining = 0
				}
				records[i].BlocksUntilMature = remaining
			}
		}
	}
	return records, nil
}

// currentTicketMaturity returns the active network's ticket maturity (the
// blocks a ticket must age before it becomes live), or 0 if the network can't
// be resolved so callers can skip the annotation.
func currentTicketMaturity(ctx context.Context) int32 {
	params, err := chainParams(ctx)
	if err != nil {
		return 0
	}
	return int32(params.TicketMaturity)
}

// ticketStatusNames maps the dcrwallet enum to the canonical short names we
// surface to the frontend.
var ticketStatusNames = map[pb.GetTicketsResponse_TicketDetails_TicketStatus]string{
	pb.GetTicketsResponse_TicketDetails_UNKNOWN:  "UNKNOWN",
	pb.GetTicketsResponse_TicketDetails_UNMINED:  "UNMINED",
	pb.GetTicketsResponse_TicketDetails_IMMATURE: "IMMATURE",
	pb.GetTicketsResponse_TicketDetails_LIVE:     "LIVE",
	pb.GetTicketsResponse_TicketDetails_VOTED:    "VOTED",
	pb.GetTicketsResponse_TicketDetails_MISSED:   "MISSED",
	pb.GetTicketsResponse_TicketDetails_EXPIRED:  "EXPIRED",
	pb.GetTicketsResponse_TicketDetails_REVOKED:  "REVOKED",
}

func ticketRecordFromResponse(r *pb.GetTicketsResponse) types.TicketRecord {
	out := types.TicketRecord{
		VSPHost: r.GetVspHost(),
	}
	if b := r.GetBlock(); b != nil {
		out.BlockHeight = b.GetHeight()
		out.BlockTime = b.GetTimestamp()
	}
	td := r.GetTicket()
	if td == nil {
		return out
	}
	out.Status = ticketStatusNames[td.GetTicketStatus()]
	var priceAtoms int64
	if t := td.GetTicket(); t != nil {
		if h, herr := chainhash.NewHash(t.GetHash()); herr == nil {
			out.Hash = h.String()
		} else {
			out.Hash = hex.EncodeToString(t.GetHash())
		}
		// The ticket price is the value of the stake submission output (index 0).
		// The wallet owns it (it pays to the voting address), so it is the credit
		// at index 0. Mirrors Decrediton's ticketPrice = credits[0].amount.
		for _, c := range t.GetCredits() {
			if c.GetIndex() == 0 {
				priceAtoms = c.GetAmount()
				break
			}
		}
		out.TicketPrice = dcrutil.Amount(priceAtoms).ToCoin()
	}
	if s := td.GetSpender(); s != nil {
		if h, herr := chainhash.NewHash(s.GetHash()); herr == nil {
			out.SpenderHash = h.String()
		} else {
			out.SpenderHash = hex.EncodeToString(s.GetHash())
		}
		out.SpenderTime = s.GetTimestamp()
		if td.GetTicketStatus() == pb.GetTicketsResponse_TicketDetails_VOTED {
			var spenderCredit int64
			for _, c := range s.GetCredits() {
				spenderCredit += c.GetAmount()
			}
			reward := dcrutil.Amount(spenderCredit - priceAtoms)
			if reward < 0 {
				reward = 0
			}
			out.Reward = reward.ToCoin()
		}
	}
	return out
}

// fetchFeeStatusMap returns ticket-hash -> short fee-status name.
func fetchFeeStatusMap(ctx context.Context) map[string]string {
	out := make(map[string]string)
	feeStatuses := []struct {
		enum pb.GetVSPTicketsByFeeStatusRequest_FeeStatus
		name string
	}{
		{pb.GetVSPTicketsByFeeStatusRequest_VSP_FEE_PROCESS_STARTED, "UNPAID"},
		{pb.GetVSPTicketsByFeeStatusRequest_VSP_FEE_PROCESS_PAID, "PAID"},
		{pb.GetVSPTicketsByFeeStatusRequest_VSP_FEE_PROCESS_ERRORED, "ERRORED"},
		{pb.GetVSPTicketsByFeeStatusRequest_VSP_FEE_PROCESS_CONFIRMED, "CONFIRMED"},
	}
	for _, fs := range feeStatuses {
		resp, err := rpc.WalletGrpcClient.GetVSPTicketsByFeeStatus(ctx, &pb.GetVSPTicketsByFeeStatusRequest{
			FeeStatus: fs.enum,
		})
		if err != nil {
			stkeLog.Warnf("GetVSPTicketsByFeeStatus(%s): %v", fs.name, err)
			continue
		}
		for _, raw := range resp.GetTicketsHashes() {
			if h, herr := chainhash.NewHash(raw); herr == nil {
				out[h.String()] = fs.name
			} else {
				out[hex.EncodeToString(raw)] = fs.name
			}
		}
	}
	return out
}

// countFeeStatuses tallies a fetchFeeStatusMap result into the four VSP
// fee-processing buckets.
func countFeeStatuses(m map[string]string) types.VSPFeeStatusCounts {
	var c types.VSPFeeStatusCounts
	for _, s := range m {
		switch s {
		case "UNPAID":
			c.Unpaid++
		case "PAID":
			c.Paid++
		case "ERRORED":
			c.Errored++
		case "CONFIRMED":
			c.Confirmed++
		}
	}
	return c
}

// SyncFailedVSPTickets retries fee payment for tickets with VSP fee errors
// against the given VSP. Uses the lazy per-account-encryption migration
// pattern from PurchaseTickets. The SyncVSPFailedTickets RPC returns no data,
// so progress is reported via before/after fee-status snapshots.
func SyncFailedVSPTickets(ctx context.Context, vspHost, vspPubkey string, account, changeAccount uint32, passphrase []byte) (*types.SyncFailedVSPTicketsResponse, error) {
	if rpc.WalletGrpcClient == nil {
		return nil, fmt.Errorf("wallet gRPC client not initialized")
	}
	if vspHost == "" || vspPubkey == "" {
		return nil, fmt.Errorf("vspHost and vspPubkey are required")
	}

	normHost := "https://" + strings.TrimPrefix(strings.TrimPrefix(vspHost, "https://"), "http://")

	before := countFeeStatuses(fetchFeeStatusMap(ctx))

	// Retry fee payment for errored tickets, then re-check all managed tickets
	// so paid-but-unconfirmed fees advance to confirmed. Mirrors Decrediton's
	// syncVSPTickets followed by processManagedTickets.
	if err := withUnlockedAccounts(ctx, passphrase, func() error {
		if _, err := rpc.WalletGrpcClient.SyncVSPFailedTickets(ctx, &pb.SyncVSPTicketsRequest{
			VspHost:       normHost,
			VspPubkey:     vspPubkey,
			Account:       account,
			ChangeAccount: changeAccount,
		}); err != nil {
			return fmt.Errorf("SyncVSPFailedTickets RPC: %w", err)
		}
		if _, err := rpc.WalletGrpcClient.ProcessManagedTickets(ctx, &pb.ProcessManagedTicketsRequest{
			VspHost:       normHost,
			VspPubkey:     vspPubkey,
			FeeAccount:    account,
			ChangeAccount: changeAccount,
		}); err != nil {
			return fmt.Errorf("ProcessManagedTickets RPC: %w", err)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	invalidateTicketList()
	rememberVSPUsed(ctx, vspHost, vspPubkey)

	after := countFeeStatuses(fetchFeeStatusMap(ctx))

	return &types.SyncFailedVSPTicketsResponse{
		VspHost: vspHost,
		Before:  before,
		After:   after,
	}, nil
}

// ProcessUnmanagedVSPTickets re-associates tickets that the wallet is not yet
// tracking against a VSP with the given VSP. After a seed restore or wallet
// import the on-chain tickets are recovered but their local VSP fee records are
// gone, so they show as untracked; this re-syncs known-paid tickets and pays
// genuinely-unpaid ones, while tickets the VSP does not recognize are skipped.
// Mirrors Decrediton's processUnmanagedTickets (one user-selected VSP per run).
func ProcessUnmanagedVSPTickets(ctx context.Context, vspHost, vspPubkey string, account, changeAccount uint32, passphrase []byte) (*types.SyncFailedVSPTicketsResponse, error) {
	if rpc.WalletGrpcClient == nil {
		return nil, fmt.Errorf("wallet gRPC client not initialized")
	}
	if vspHost == "" || vspPubkey == "" {
		return nil, fmt.Errorf("vspHost and vspPubkey are required")
	}

	normHost := "https://" + strings.TrimPrefix(strings.TrimPrefix(vspHost, "https://"), "http://")

	before := countFeeStatuses(fetchFeeStatusMap(ctx))

	if err := withUnlockedAccounts(ctx, passphrase, func() error {
		if _, err := rpc.WalletGrpcClient.ProcessUnmanagedTickets(ctx, &pb.ProcessUnmanagedTicketsRequest{
			VspHost:       normHost,
			VspPubkey:     vspPubkey,
			FeeAccount:    account,
			ChangeAccount: changeAccount,
		}); err != nil {
			return fmt.Errorf("ProcessUnmanagedTickets RPC: %w", err)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	invalidateTicketList()
	rememberVSPUsed(ctx, vspHost, vspPubkey)

	after := countFeeStatuses(fetchFeeStatusMap(ctx))

	return &types.SyncFailedVSPTicketsResponse{
		VspHost: vspHost,
		Before:  before,
		After:   after,
	}, nil
}

// GetStakingProfile reports how this wallet stakes: which accounts hold ticket
// value, which VSPs its tickets are registered with, and the mixing accounts a
// purchase is redirected to. Both sources are single calls - per-account stake
// balances come from getbalance and the VSP tally from the ticket list - so this
// costs no per-ticket lookups. A wallet that is not up yields an empty profile
// rather than an error, because every caller treats this as a hint.
func GetStakingProfile(ctx context.Context) types.StakingProfile {
	var out types.StakingProfile
	if accounts, err := FetchAllAccounts(ctx); err == nil {
		out.Accounts = stakingAccounts(accounts)
	}
	if tickets, err := ListTickets(ctx); err == nil {
		out.VSPs = ticketVSPUse(tickets)
	}
	if mixing, mixed := TicketMixingParams(ctx); mixed {
		m, c := mixing.Mixed, mixing.Change
		out.MixedAccount, out.ChangeAccount = &m, &c
	}
	return out
}

// stakingAccounts picks the accounts that demonstrably buy tickets. dcrwallet
// reports lockedbytickets as "coins locked by tickets" and
// immaturestakegeneration as immature stake coins returning from this account's
// votes, so either one means the account really stakes. votingauthority is
// deliberately not used: a wallet can hold voting authority over tickets it did
// not pay for, which would name an account a purchase cannot come from. The
// accounts a spend can never come from are skipped, the same set
// unlockAllAccountsForSpend skips.
func stakingAccounts(accounts []types.AccountInfo) []uint32 {
	var out []uint32
	for _, a := range accounts {
		if a.AccountName == "imported" || a.AccountName == "dex" || a.AccountNumber >= 1<<31 {
			continue
		}
		if a.LockedByTickets > 0 || a.ImmatureStakeGeneration > 0 {
			out = append(out, a.AccountNumber)
		}
	}
	return out
}

// ticketVSPUse tallies which VSPs the wallet's tickets are registered with, most
// used first, ties broken by host so the order is stable.
func ticketVSPUse(tickets []types.TicketRecord) []types.VSPUse {
	counts := map[string]int{}
	for _, t := range tickets {
		if t.VSPHost != "" {
			counts[t.VSPHost]++
		}
	}
	out := make([]types.VSPUse, 0, len(counts))
	for host, n := range counts {
		out = append(out, types.VSPUse{Host: host, Tickets: n})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Tickets != out[j].Tickets {
			return out[i].Tickets > out[j].Tickets
		}
		return out[i].Host < out[j].Host
	})
	return out
}
