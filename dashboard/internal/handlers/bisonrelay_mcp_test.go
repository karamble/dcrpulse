// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package handlers

import (
	"encoding/json"
	"testing"

	"dcrpulse/internal/types"
)

// A save must not erase settings fields the daemon knows and this build does
// not: unknown keys survive, every owned key is overwritten, and the
// reply-only last_denied and cert never ride back.
func TestMergeOwnedMCPSettingsPreservesUnknownFields(t *testing.T) {
	current := json.RawMessage(`{
		"enabled": true,
		"token": "old-token",
		"mode": "auto",
		"per_call_cap_atoms": 1,
		"per_day_cap_atoms": 2,
		"allowed_bots": ["a"],
		"allowed_ips": ["1.2.3.4"],
		"approval_timeout_secs": 5,
		"tip_wait_secs": 6,
		"per_week_cap_atoms": 777,
		"future_flag": {"nested": true},
		"last_denied": {"ip": "9.9.9.9", "at": "then"},
		"tls": false,
		"cert": {"pem": "-----BEGIN CERTIFICATE-----", "fingerprint": "AA:BB"}
	}`)
	wire := brMCPSettingsWire{
		Enabled:             false,
		Token:               "new-token",
		Mode:                "manual",
		PerCallCapAtoms:     10,
		PerDayCapAtoms:      20,
		AllowedBots:         []string{"b"},
		AllowedIPs:          []string{},
		ApprovalTimeoutSecs: 50,
		TipWaitSecs:         60,
		TLS:                 true,
		TLSHosts:            []string{"pulse.example"},
		RenewCert:           true,
	}

	merged, err := mergeOwnedMCPSettings(current, wire)
	if err != nil {
		t.Fatalf("merge: %v", err)
	}

	if _, ok := merged["last_denied"]; ok {
		t.Error("reply-only last_denied was posted back")
	}
	if _, ok := merged["cert"]; ok {
		t.Error("reply-only cert was posted back")
	}
	for key, want := range map[string]string{
		"per_week_cap_atoms":    `777`,
		"future_flag":           `{"nested": true}`,
		"enabled":               `false`,
		"token":                 `"new-token"`,
		"mode":                  `"manual"`,
		"per_call_cap_atoms":    `10`,
		"per_day_cap_atoms":     `20`,
		"allowed_bots":          `["b"]`,
		"allowed_ips":           `[]`,
		"approval_timeout_secs": `50`,
		"tip_wait_secs":         `60`,
		"tls":                   `true`,
		"tls_hosts":             `["pulse.example"]`,
		"renew_cert":            `true`,
	} {
		got, ok := merged[key]
		if !ok {
			t.Errorf("%s missing from merge", key)
			continue
		}
		if string(got) != want {
			t.Errorf("%s = %s, want %s", key, got, want)
		}
	}
}

func TestMergeOwnedMCPSettingsRejectsMalformedCurrent(t *testing.T) {
	if _, err := mergeOwnedMCPSettings(json.RawMessage(`not json`), brMCPSettingsWire{}); err == nil {
		t.Fatal("malformed current settings did not error")
	}
}

// The bridge bearer token is a durable credential, so it follows the same rule
// as an agent token: shown once by the call that mints it, never at rest.
// brclientd keeps only a hash and decides minting from an explicit recycle
// flag, so this layer only has to avoid handing the plaintext back out.

func TestRedactBridgeTokenBlanksIt(t *testing.T) {
	got := redactBridgeToken(types.BRMCPSettings{Enabled: true, Token: "s3cret", Mode: "ask"})
	if got.Token != "" {
		t.Errorf("token = %q, want it blanked", got.Token)
	}
	if !got.TokenSet {
		t.Error("TokenSet is false, so the UI cannot tell a token exists")
	}
	if got.Enabled != true || got.Mode != "ask" {
		t.Errorf("redaction disturbed the other fields: %+v", got)
	}
}

// The daemon reports token_set with no token, so the flag has to survive the
// redaction rather than be re-derived from a value that is deliberately absent.
func TestRedactBridgeTokenKeepsTheDaemonsTokenSet(t *testing.T) {
	got := redactBridgeToken(types.BRMCPSettings{Enabled: true, TokenSet: true})
	if !got.TokenSet {
		t.Error("a token the daemon reported was redacted away into 'no token'")
	}
}

func TestRedactBridgeTokenReportsNoTokenSet(t *testing.T) {
	if got := redactBridgeToken(types.BRMCPSettings{Enabled: true}); got.TokenSet {
		t.Error("TokenSet is true with no token configured")
	}
}

// RenewCert is a request flag like RecycleToken: a reply never carries it, so
// a later save of the same view cannot renew the certificate again.
func TestRedactBridgeTokenClearsRenewCert(t *testing.T) {
	got := redactBridgeToken(types.BRMCPSettings{TLS: true, RenewCert: true, TLSHosts: []string{"pulse.example"}})
	if got.RenewCert {
		t.Error("RenewCert survived into the reply")
	}
	if !got.TLS || len(got.TLSHosts) != 1 {
		t.Errorf("redaction disturbed the TLS fields: %+v", got)
	}
}
