// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"dcrpulse/internal/config"
)

// The Decred Pulse invite bot (brulse) is an external service that issues a
// Bison Relay invite into the community "Decred Pulse" group chat. It defaults
// to the TLS-fronted community instance; set BRULSE_API_URL to override (for
// example to a local plaintext instance during development).
const (
	// DefaultDecredPulseBotURL is the fallback brulse base URL used when neither
	// the BRULSE_API_URL env var nor the decred_pulse_bot_url config setting is
	// set.
	DefaultDecredPulseBotURL = "https://brulse.decredcommunity.org"
	decredPulseBotTimeout    = 20 * time.Second
	// decredPulseBotHealthTimeout bounds the /healthz reachability probe run
	// when an operator saves a new bot URL; generous enough for a Tor circuit.
	decredPulseBotHealthTimeout = 15 * time.Second
	// powSolveCap bounds the proof-of-work search so a misbehaving or
	// overly-difficult challenge cannot spin forever.
	powSolveCap = 1 << 28
	// powMaxBits is the hardest challenge worth attempting: expected work is
	// 2^bits hashes, so anything above this cannot finish inside the caller's
	// deadline or the cap. brulse itself allows an operator up to 32 bits,
	// which no interactive client can serve; refuse instead of spinning.
	powMaxBits = 26
)

// DecredPulseBotEnabled reports whether the Decred Pulse bot external-request
// toggle is on.
func DecredPulseBotEnabled() bool {
	return ExternalRequestAllowed(config.ExternalRequestDecredPulseBot)
}

// decredPulseBotURL returns the brulse base URL with any trailing slash removed.
// Precedence: the BRULSE_API_URL env override, then the decred_pulse_bot_url
// global config setting, then the community-hosted https default.
func decredPulseBotURL() string {
	if v := strings.TrimRight(os.Getenv("BRULSE_API_URL"), "/"); v != "" {
		return v
	}
	if gc, err := config.LoadGlobalCfg(); err == nil {
		var u string
		if ok, _ := gc.Get(config.KeyDecredPulseBotURL, &u); ok {
			if u = strings.TrimRight(strings.TrimSpace(u), "/"); u != "" {
				return u
			}
		}
	}
	return DefaultDecredPulseBotURL
}

type botChallenge struct {
	Nonce       string `json:"nonce"`
	Bits        uint   `json:"bits"`
	Expires     int64  `json:"expires"`
	PoWRequired bool   `json:"powRequired"`
}

// DecredPulseInvite binds the invitation key to its issuing bot and target group.
type DecredPulseInvite struct {
	InviteKey string `json:"inviteKey"`
	BotUID    string `json:"botUID"`
	GCID      string `json:"gcid"`
}

func validCommunityID(s string) bool {
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == 32 && hex.EncodeToString(b) == s
}

var defaultExternalHTTPClient = externalHTTPClient

func noBotRedirect(*http.Request, []*http.Request) error {
	return fmt.Errorf("redirects are not allowed")
}

var botProbeHTTPClient = &http.Client{
	CheckRedirect: noBotRedirect,
	Transport: &http.Transport{
		Proxy:             http.ProxyFromEnvironment,
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			lowerHost := strings.ToLower(host)
			if lowerHost == "localhost" || strings.HasSuffix(lowerHost, ".localhost") {
				return nil, fmt.Errorf("refusing to connect to non-public host %s", host)
			}
			if ReadTorSettings().Enabled {
				if ip := net.ParseIP(host); ip != nil && disallowedProbeIP(ip) {
					return nil, fmt.Errorf("refusing to connect to non-public address %s", ip)
				}
				return dialTorSOCKS(ctx, network, addr)
			}
			if strings.HasSuffix(lowerHost, ".onion") {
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
		},
	},
}

func botHTTPClient(allowLocal bool) *http.Client {
	if externalHTTPClient != defaultExternalHTTPClient {
		return &http.Client{
			Transport:     externalHTTPClient.Transport,
			Timeout:       externalHTTPClient.Timeout,
			CheckRedirect: noBotRedirect,
		}
	}
	if allowLocal {
		return &http.Client{
			Transport:     ExternalTransport(),
			CheckRedirect: noBotRedirect,
		}
	}
	return botProbeHTTPClient
}

// ValidateDecredPulseBotURL parses and validates a Decred Pulse invite-bot base
// URL, rejecting query strings, fragments, userinfo, and (unless allowLocal is
// set for an explicit BRULSE_API_URL environment override) plaintext clearnet
// http:// schemes and non-public/loopback addresses.
func ValidateDecredPulseBotURL(raw string, allowLocal bool) (*url.URL, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return nil, fmt.Errorf("no bot URL provided")
	}
	if strings.ContainsAny(trimmed, " \t\r\n?#") {
		return nil, fmt.Errorf("Decred Pulse bot URL must not contain query strings, fragments, or whitespace")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("invalid Decred Pulse bot URL: %w", err)
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery {
		return nil, fmt.Errorf("Decred Pulse bot URL must not contain credentials, query strings, or fragments")
	}
	host := strings.ToLower(u.Hostname())
	if u.Host == "" || host == "" {
		return nil, fmt.Errorf("Decred Pulse bot URL is missing a host")
	}
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return nil, fmt.Errorf("Decred Pulse bot URL has an invalid port")
		}
	}
	isOnion := strings.HasSuffix(host, ".onion")
	switch {
	case allowLocal:
		if u.Scheme != "https" && u.Scheme != "http" {
			return nil, fmt.Errorf("Decred Pulse bot URL must start with https:// or http://")
		}
	default:
		if u.Scheme != "https" && !(u.Scheme == "http" && isOnion) {
			return nil, fmt.Errorf("Decred Pulse bot URL must use https:// (or .onion)")
		}
		if host == "localhost" || strings.HasSuffix(host, ".localhost") {
			return nil, fmt.Errorf("Decred Pulse bot URL must not target localhost")
		}
		if ip := net.ParseIP(host); ip != nil && disallowedProbeIP(ip) {
			return nil, fmt.Errorf("Decred Pulse bot URL must not target a non-public address")
		}
	}
	return u, nil
}

func isEnvBotOverride(base string) bool {
	envBase := strings.TrimRight(strings.TrimSpace(os.Getenv("BRULSE_API_URL")), "/")
	return envBase != "" && strings.TrimRight(strings.TrimSpace(base), "/") == envBase
}

func RequestDecredPulseInvite(ctx context.Context, pubkeyHex string) (DecredPulseInvite, error) {
	return requestDecredPulseInviteAt(ctx, decredPulseBotURL(), pubkeyHex)
}

func requestDecredPulseInviteAt(ctx context.Context, base, pubkeyHex string) (DecredPulseInvite, error) {
	if !DecredPulseBotEnabled() {
		return DecredPulseInvite{}, fmt.Errorf("Decred Pulse bot requests are disabled in settings")
	}

	ctx, cancel := context.WithTimeout(ctx, decredPulseBotTimeout)
	defer cancel()

	ch, err := fetchBotChallenge(ctx, base)
	if err != nil {
		return DecredPulseInvite{}, err
	}

	var nonce, solution string
	if ch.PoWRequired {
		nonce = ch.Nonce
		solution, err = solvePoW(ctx, ch.Nonce, ch.Bits)
		if err != nil {
			return DecredPulseInvite{}, err
		}
	}

	return requestBotInvite(ctx, base, pubkeyHex, nonce, solution)
}

func fetchBotChallenge(ctx context.Context, base string) (*botChallenge, error) {
	allowLocal := isEnvBotOverride(base)
	u, err := ValidateDecredPulseBotURL(base, allowLocal)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.JoinPath("challenge").String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := botHTTPClient(allowLocal).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 2048))
		return nil, fmt.Errorf("invite bot challenge: HTTP %d", resp.StatusCode)
	}
	var ch botChallenge
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<10)).Decode(&ch); err != nil {
		return nil, fmt.Errorf("decode challenge: %w", err)
	}
	return &ch, nil
}

// botHealth is the shape of the brulse /healthz response.
type botHealth struct {
	Status string `json:"status"`
}

// CheckDecredPulseBotHealth probes the bot's /healthz endpoint over a
// no-redirect, public-IP-pinned (or Tor-routed) client, returning nil only when
// it answers HTTP 200 with {"status":"ok"}. A non-nil error explains why the
// URL is not a usable Decred Pulse bot without echoing upstream body text.
func CheckDecredPulseBotHealth(ctx context.Context, baseURL string) error {
	u, err := ValidateDecredPulseBotURL(baseURL, false)
	if err != nil {
		return err
	}
	base := u.String()

	ctx, cancel := context.WithTimeout(ctx, decredPulseBotHealthTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.JoinPath("healthz").String(), nil)
	if err != nil {
		return err
	}
	resp, err := botHTTPClient(false).Do(req)
	if err != nil {
		return fmt.Errorf("could not reach a Decred Pulse bot at %s: %v", base, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("could not reach a Decred Pulse bot at %s: HTTP %d", base, resp.StatusCode)
	}
	var h botHealth
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<10)).Decode(&h); err != nil || h.Status != "ok" {
		return fmt.Errorf("unexpected response from %s (not a Decred Pulse bot)", base)
	}
	return nil
}

func requestBotInvite(ctx context.Context, base, pubkeyHex, nonce, solution string) (DecredPulseInvite, error) {
	allowLocal := isEnvBotOverride(base)
	u, err := ValidateDecredPulseBotURL(base, allowLocal)
	if err != nil {
		return DecredPulseInvite{}, err
	}
	payload := map[string]string{
		"pubkey":      pubkeyHex,
		"powNonce":    nonce,
		"powSolution": solution,
	}
	buf, err := json.Marshal(payload)
	if err != nil {
		return DecredPulseInvite{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.JoinPath("invite").String(), bytes.NewReader(buf))
	if err != nil {
		return DecredPulseInvite{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := botHTTPClient(allowLocal).Do(req)
	if err != nil {
		return DecredPulseInvite{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 2048))
		return DecredPulseInvite{}, fmt.Errorf("invite bot: HTTP %d", resp.StatusCode)
	}
	var out DecredPulseInvite
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<10)).Decode(&out); err != nil {
		return DecredPulseInvite{}, fmt.Errorf("decode invite response: %w", err)
	}
	if out.InviteKey == "" {
		return DecredPulseInvite{}, fmt.Errorf("invite bot returned an empty invite key")
	}
	// A legacy bot may omit both IDs, but partially supplied/invalid metadata
	// must never establish an automatic join binding.
	if (out.BotUID != "" || out.GCID != "") && (!validCommunityID(out.BotUID) || !validCommunityID(out.GCID)) {
		return DecredPulseInvite{}, fmt.Errorf("invite bot returned invalid community identities")
	}
	return out, nil
}

// solvePoW finds a solution string such that sha256(nonce ":" solution) has at
// least bits leading zero bits. It mirrors the verification in the brulse bot,
// and stops at the caller's deadline rather than grinding the cap out.
func solvePoW(ctx context.Context, nonce string, bits uint) (string, error) {
	if bits > powMaxBits {
		return "", fmt.Errorf("the invite bot demands an unreasonable proof-of-work (%d bits)", bits)
	}
	prefix := nonce + ":"
	for i := 0; i < powSolveCap; i++ {
		if i&0xffff == 0 {
			if err := ctx.Err(); err != nil {
				return "", err
			}
		}
		sol := strconv.Itoa(i)
		sum := sha256.Sum256([]byte(prefix + sol))
		if leadingZeroBits(sum[:]) >= bits {
			return sol, nil
		}
	}
	return "", fmt.Errorf("could not solve proof-of-work (difficulty too high)")
}

func leadingZeroBits(b []byte) uint {
	var n uint
	for _, c := range b {
		if c == 0 {
			n += 8
			continue
		}
		for mask := byte(0x80); mask != 0; mask >>= 1 {
			if c&mask != 0 {
				return n
			}
			n++
		}
		break
	}
	return n
}
