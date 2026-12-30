// Copyright (c) 2015-2025 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package config

// Keys mirror Decrediton's cfgConstants.* string values
// (decrediton/app/constants/config.js). Only the keys dcrpulse actively
// reads or writes are defined here; round-trip preservation of unknown
// keys is handled by the WalletCfg raw-JSON layer.
const (
	KeyAutobuyerSettings = "autobuyer_settings"
	KeyRememberedVSPHost = "remembered_vsp_host"
	KeyUsedVSPs          = "used_vsps"
	KeyEnablePrivacy     = "enable_privacy"
	KeyLastAccess        = "last_access"
	KeyIsWatchOnly       = "is_watch_only"
	// KeyXpubAccountIndexes maps an imported xpub account's dcrwallet account
	// number (>= 2^31, stringified) to its real BIP44 account index. dcrpulse-only
	// (not a Decrediton key); needed because the device derives keys by BIP44 index.
	KeyXpubAccountIndexes = "xpub_account_indexes"
	KeyGapLimit           = "gap_limit"
	// KeySigningDevice names the air-gapped device a watch-only wallet signs
	// with ("passport", "keystone"). Absent means the Passport. dcrpulse-only.
	KeySigningDevice = "signing_device"

	// Global config keys (live in /dashboard-data/config.json).
	KeyAllowedExternalRequests = "allowed_external_requests"

	// KeyDecredPulseBotURL is the operator-set base URL of the Decred Pulse
	// invite bot (brulse). Empty or absent falls back to the https default.
	KeyDecredPulseBotURL = "decred_pulse_bot_url"

	// KeyThemeStore holds the active theme selection plus any user-created
	// themes ({"schema":1,"activeThemeId":...,"customThemes":[...]}). Shipped
	// themes live in the frontend bundle, so only the active selection and
	// custom themes are persisted here.
	KeyThemeStore = "theme_store"

	// KeyAlertsSettings holds the alerts-center per-category opt-outs
	// ({"schema":1,"disabled":[...]}). Absent or empty means every category
	// is enabled.
	KeyAlertsSettings = "alerts_settings"

	// KeySelectedWallet records the active wallet's name across restarts.
	// Empty or absent means no wallet is selected (the UI shows the wallet
	// list). dcrwallet serves one wallet per process, so the active wallet is
	// process-global state, not per-request.
	KeySelectedWallet = "selected_wallet"

	// KeyDcrdexInitialized records that the dcrdex (bisonw) client has been
	// initialized through the dashboard. Not a secret (the app password is
	// never stored); it only distinguishes first-time setup from unlock.
	KeyDcrdexInitialized = "dcrdex_initialized"

	// KeyDcrdexSeedBackedUp records that the user has backed up the dcrdex app
	// seed (or restored from one). dcrdex itself keeps no such flag; set false on
	// a fresh init, true on restore or completed backup, so the unlock nag knows
	// whether to prompt.
	KeyDcrdexSeedBackedUp = "dcrdex_seed_backed_up"

	// KeyDcrdexRateSources maps a dcrdex fiat rate source to whether this
	// wallet's dcrdex may ask it. An absent source is on.
	KeyDcrdexRateSources = "dcrdex_rate_sources"

	// Dashboard app-password gate (optional, off by default). Lives in the
	// global config so it protects the whole dashboard regardless of the active
	// wallet. KeyAuthPasswordHash is a bcrypt hash; KeyAuthSessionSecret is the
	// HMAC key for signed session cookies; KeyAuthSetupDismissed records that
	// the user declined the first-run setup prompt.
	KeyAuthPasswordHash   = "auth_password_hash"
	KeyAuthSessionSecret  = "auth_session_secret"
	KeyAuthSetupDismissed = "auth_setup_dismissed"

	// KeyMCPAgents persists the MCP agent roster: named bearer-token identities
	// (token SHA-256 hash only, never the plaintext) plus the capability domains
	// the user has granted each one. Lives in the global config so it is shared
	// across wallets, like the dashboard auth gate.
	KeyMCPAgents = "mcp_agents"

	// KeyMCPEnabled is the persisted on/off state of the MCP listener, toggled
	// from Settings -> MCP. When set it overrides the MCP_ENABLE env var,
	// which only seeds the first run.
	KeyMCPEnabled = "mcp_enabled"

	// KeyMCPTLSEnabled / KeyMCPTLSHosts are the MCP listener's TLS switch and
	// the DNS names or IP addresses its certificate must cover besides
	// localhost.
	KeyMCPTLSEnabled = "mcp_tls_enabled"
	KeyMCPTLSHosts   = "mcp_tls_hosts"

	// KeyMCPNotifyEnabled / KeyMCPNotifyContact configure the Bison Relay
	// oversight loop: when enabled, every fund-moving agent action requires the
	// user's approval over a BR DM to the selected contact, and successful spends
	// (and tripwire blocks) are reported there. The contact is a hex peer UID.
	KeyMCPNotifyEnabled = "mcp_notify_enabled"
	KeyMCPNotifyContact = "mcp_notify_contact"

	// KeyMCPLogEnabled is the persisted on/off state of agent-activity logging
	// to the dashboard log file (MCPS subsystem). The always-on MCP lifecycle
	// lines are unaffected by it.
	KeyMCPLogEnabled = "mcp_log_enabled"

	// Per-wallet record of Politeia vote choices we cast through this
	// dashboard. Map keyed by proposal token, value = "yes"|"no"|"abstain".
	// Mirrors Decrediton's savePiVote local cache so the UI can show
	// "you voted X" without a round-trip to proposals.decred.org for the
	// vote-results endpoint after each cast.
	KeyPoliteiaVotes = "politeia_votes"
	// Per-wallet record of how many tickets each Politeia vote used, keyed by
	// proposal token, so the UI can show "you voted X with N tickets".
	KeyPoliteiaVoteCounts = "politeia_vote_counts"
)

// External-request identifiers used as keys inside the
// allowed_external_requests map. Names match Decrediton's constants.
// Other Decrediton keys (e.g. "dcrdata", "update_check", "politeia",
// "network_status") survive round-trip via the raw-JSON layer; add a
// constant here when we wire a feature that calls the matching endpoint.
const (
	ExternalRequestVSPListing     = "stakepool_listing"
	ExternalRequestPoliteia       = "politeia"
	ExternalRequestBrseeder       = "brseeder"
	ExternalRequestDecredPulseBot = "decred_pulse_bot"
	ExternalRequestDcrtime        = "dcrtime"
	// ExternalRequestExchangeRates has no Decrediton counterpart.
	ExternalRequestExchangeRates = "exchange_rates"
)
