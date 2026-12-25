// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/decred/dcrd/dcrutil/v4"

	"dcrpulse/internal/rpc"
	"dcrpulse/internal/types"
	"dcrpulse/internal/utils"
)

// Readers for brclientd's BR-MCP client engine (bot tool payments). brclientd
// speaks atoms; the dashboard and the agent MCP resource speak DCR, converted
// here via dcrutil. The decoders are pure so the REST proxy and the resource
// share one reading of the wire, and so they can be tested without a daemon.

// BRMCPSettingsWire mirrors brclientd's mcpclient.json shape. The listener
// address is not here - it is brclientd startup config (mcplisten), not a
// runtime setting.
type BRMCPSettingsWire struct {
	Enabled bool `json:"enabled"`
	// Token is set only on the reply to a save that minted one - brclientd
	// keeps a hash, so that is the single moment the plaintext exists.
	// TokenSet reports that one exists; RecycleToken asks for a fresh one and
	// is the only way to change it.
	Token               string             `json:"token,omitempty"`
	TokenSet            bool               `json:"token_set"`
	RecycleToken        bool               `json:"recycle_token,omitempty"`
	Mode                string             `json:"mode"`
	PerCallCapAtoms     int64              `json:"per_call_cap_atoms"`
	PerDayCapAtoms      int64              `json:"per_day_cap_atoms"`
	AllowedBots         []string           `json:"allowed_bots"`
	AllowedIPs          []string           `json:"allowed_ips"`
	ApprovalTimeoutSecs int                `json:"approval_timeout_secs"`
	TipWaitSecs         int                `json:"tip_wait_secs"`
	LastDenied          *types.BRMCPDenied `json:"last_denied,omitempty"`
	TLS                 bool               `json:"tls"`
	TLSHosts            []string           `json:"tls_hosts"`
	RenewCert           bool               `json:"renew_cert,omitempty"`
	// Cert is reply-only: the listener's public certificate while TLS is on.
	Cert *struct {
		PEM         string   `json:"pem"`
		Fingerprint string   `json:"fingerprint"`
		NotAfter    string   `json:"not_after"`
		DNSNames    []string `json:"dns_names"`
		IPs         []string `json:"ips"`
	} `json:"cert,omitempty"`
}

// BRMCPBridgePort is the port brclientd's bridge listens on, set for both
// containers by MCP_BRIDGE_PORT.
func BRMCPBridgePort() string {
	return utils.EnvOr("MCP_BRIDGE_PORT", "8891")
}

// BRMCPSettingsToView converts the daemon's settings to the DCR-denominated
// frontend shape. The list fields are never nil so they marshal as [].
func BRMCPSettingsToView(w BRMCPSettingsWire) types.BRMCPSettings {
	if w.AllowedBots == nil {
		w.AllowedBots = []string{}
	}
	if w.AllowedIPs == nil {
		w.AllowedIPs = []string{}
	}
	if w.TLSHosts == nil {
		w.TLSHosts = []string{}
	}
	var cert *types.BRMCPCert
	if c := w.Cert; c != nil {
		cert = &types.BRMCPCert{PEM: c.PEM, Fingerprint: c.Fingerprint, NotAfter: c.NotAfter, DNSNames: c.DNSNames, IPs: c.IPs}
	}
	return types.BRMCPSettings{
		Enabled:             w.Enabled,
		Port:                BRMCPBridgePort(),
		Token:               w.Token,
		TokenSet:            w.TokenSet,
		Mode:                w.Mode,
		PerCallCapDcr:       dcrutil.Amount(w.PerCallCapAtoms).ToCoin(),
		PerDayCapDcr:        dcrutil.Amount(w.PerDayCapAtoms).ToCoin(),
		AllowedBots:         w.AllowedBots,
		AllowedIPs:          w.AllowedIPs,
		ApprovalTimeoutSecs: w.ApprovalTimeoutSecs,
		TipWaitSecs:         w.TipWaitSecs,
		LastDenied:          w.LastDenied,
		TLS:                 w.TLS,
		TLSHosts:            w.TLSHosts,
		Cert:                cert,
	}
}

// DecodeBRMCPSettings parses a /settings/mcpclient reply.
func DecodeBRMCPSettings(raw json.RawMessage) (types.BRMCPSettings, error) {
	var wire BRMCPSettingsWire
	if err := json.Unmarshal(raw, &wire); err != nil {
		return types.BRMCPSettings{}, fmt.Errorf("parse settings: %w", err)
	}
	return BRMCPSettingsToView(wire), nil
}

// DecodeBRMCPPending parses a /mcp/pending reply, oldest first as brclientd
// lists it. The result is never nil.
func DecodeBRMCPPending(raw json.RawMessage) ([]types.BRMCPPending, error) {
	var wire struct {
		Pending []struct {
			ID      string `json:"id"`
			Bot     string `json:"bot"`
			Tool    string `json:"tool"`
			Atoms   int64  `json:"atoms"`
			Created int64  `json:"created"`
		} `json:"pending"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return nil, fmt.Errorf("parse pending: %w", err)
	}
	out := make([]types.BRMCPPending, 0, len(wire.Pending))
	for _, p := range wire.Pending {
		out = append(out, types.BRMCPPending{
			ID: p.ID, Bot: p.Bot, Tool: p.Tool,
			AmountDcr: dcrutil.Amount(p.Atoms).ToCoin(),
			Created:   p.Created,
		})
	}
	return out, nil
}

// DecodeBRMCPSpend parses a /mcp/spend reply. Entries is never nil.
func DecodeBRMCPSpend(raw json.RawMessage) (types.BRMCPSpend, error) {
	var wire struct {
		Entries []struct {
			TS     int64  `json:"ts"`
			Bot    string `json:"bot"`
			Tool   string `json:"tool"`
			Rail   string `json:"rail"`
			Atoms  int64  `json:"atoms"`
			Status string `json:"status"`
			Err    string `json:"err"`
		} `json:"entries"`
		TodayAtoms int64 `json:"today_atoms"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return types.BRMCPSpend{}, fmt.Errorf("parse spend: %w", err)
	}
	out := types.BRMCPSpend{
		Entries:  make([]types.BRMCPSpendEntry, 0, len(wire.Entries)),
		TodayDcr: dcrutil.Amount(wire.TodayAtoms).ToCoin(),
	}
	for _, e := range wire.Entries {
		out.Entries = append(out.Entries, types.BRMCPSpendEntry{
			TS: e.TS, Bot: e.Bot, Tool: e.Tool, Rail: e.Rail,
			AmountDcr: dcrutil.Amount(e.Atoms).ToCoin(),
			Status:    e.Status, Err: e.Err,
		})
	}
	return out, nil
}

// FetchBRMCPSettings reads the bridge settings from brclientd.
func FetchBRMCPSettings(ctx context.Context) (types.BRMCPSettings, error) {
	raw, err := rpc.BrclientdMCPSettings(ctx)
	if err != nil {
		return types.BRMCPSettings{}, err
	}
	return DecodeBRMCPSettings(raw)
}

// FetchBRMCPPending reads the payments awaiting the operator's approval.
func FetchBRMCPPending(ctx context.Context) ([]types.BRMCPPending, error) {
	raw, err := rpc.BrclientdMCPPending(ctx)
	if err != nil {
		return nil, err
	}
	return DecodeBRMCPPending(raw)
}

// FetchBRMCPSpend reads the bridge spend log and rolling-day total.
func FetchBRMCPSpend(ctx context.Context) (types.BRMCPSpend, error) {
	raw, err := rpc.BrclientdMCPSpend(ctx)
	if err != nil {
		return types.BRMCPSpend{}, err
	}
	return DecodeBRMCPSpend(raw)
}

var (
	brmcpGetSettings   = rpc.BrclientdMCPSettings
	brmcpApplySettings = rpc.BrclientdMCPApplySettings

	brMCPDisableMu       sync.Mutex
	brMCPDisableGen      atomic.Uint64
	brMCPDisablePending  atomic.Bool
	brmcpPasswordAllowed atomic.Pointer[func() bool]
)

// SetBRMCPPasswordAllowed registers the predicate reporting whether the
// dashboard app-password gate permits BR-MCP to remain active (true while an
// app password is enabled or the dashboard is locked on a failed config load).
func SetBRMCPPasswordAllowed(fn func() bool) {
	if fn == nil {
		brmcpPasswordAllowed.Store(nil)
		return
	}
	brmcpPasswordAllowed.Store(&fn)
}

// DisableBRMCPBridge turns brclientd's BR-MCP bridge off and rotates its bearer
// token (discarding the new plaintext token) while preserving all other daemon
// settings. When forceRotate is false and the bridge is already disabled, no
// write is made.
func DisableBRMCPBridge(ctx context.Context, forceRotate bool) error {
	brMCPDisableMu.Lock()
	defer brMCPDisableMu.Unlock()
	gen := brMCPDisableGen.Load()
	current, err := brmcpGetSettings(ctx)
	if err != nil {
		return err
	}
	var wire BRMCPSettingsWire
	if err := json.Unmarshal(current, &wire); err != nil {
		return fmt.Errorf("parse settings: %w", err)
	}
	if !wire.Enabled && (!forceRotate || (!wire.TokenSet && wire.Token == "")) {
		if brMCPDisableGen.Load() == gen {
			brMCPDisablePending.Store(false)
		}
		return nil
	}
	merged := make(map[string]json.RawMessage)
	if err := json.Unmarshal(current, &merged); err != nil {
		return fmt.Errorf("parse settings: %w", err)
	}
	delete(merged, "last_denied")
	delete(merged, "cert")
	delete(merged, "token")
	merged["enabled"] = json.RawMessage("false")
	merged["recycle_token"] = json.RawMessage("true")
	if _, err := brmcpApplySettings(ctx, merged); err != nil {
		return err
	}
	if brMCPDisableGen.Load() == gen {
		brMCPDisablePending.Store(false)
	}
	brelLog.Warnf("BR-MCP bridge: no app password is set, bridge switched off (was enabled: %t) and its token replaced", wire.Enabled)
	return nil
}

// RequestDisableBRMCPBridge marks a password-disable revocation owed and
// attempts to disable and rotate brclientd's BR-MCP bridge immediately. If
// brclientd is temporarily unreachable, the pending marker remains set so
// EnforceBRMCPPasswordGate completes the rotation on reconnect.
func RequestDisableBRMCPBridge(ctx context.Context) error {
	brMCPDisableGen.Add(1)
	brMCPDisablePending.Store(true)
	return DisableBRMCPBridge(ctx, true)
}

// EnforceBRMCPPasswordGate ensures brclientd's BR-MCP bridge cannot stay active
// while no dashboard app password is enabled.
func EnforceBRMCPPasswordGate(ctx context.Context) {
	fnPtr := brmcpPasswordAllowed.Load()
	if fnPtr == nil || (*fnPtr)() {
		return
	}
	if err := DisableBRMCPBridge(ctx, brMCPDisablePending.Load()); err != nil {
		brelLog.Warnf("enforce BR-MCP app-password gate: %v", err)
	}
}
