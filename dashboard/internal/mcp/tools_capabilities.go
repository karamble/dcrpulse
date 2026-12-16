// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package mcp

import (
	"context"
	"time"

	"github.com/decred/dcrd/dcrutil/v4"

	"dcrpulse/internal/services"
)

// spendCapability is the agent-facing view of its spend grant (no passphrase).
// Amounts are DCR. Caps are literal hard limits: there is no unlimited, and a
// 0 cap permits nothing.
type spendCapability struct {
	Granted           bool     `json:"granted"`
	Accounts          []uint32 `json:"accounts,omitempty"`
	PerTxDCR          float64  `json:"perTxDcr"`
	DailyDCR          float64  `json:"dailyDcr"`
	SpentTodayDCR     float64  `json:"spentTodayDcr"`
	RemainingTodayDCR float64  `json:"remainingTodayDcr"`
	Allowlist         []string `json:"allowlist,omitempty"`
	Expiry            string   `json:"expiry,omitempty"`
	WriteScopes       []string `json:"writeScopes"`
	Note              string   `json:"note,omitempty"`
}

// capabilityReport tells an agent what it is allowed to do.
type capabilityReport struct {
	Agent     string          `json:"agent"`
	Domains   []string        `json:"domains"`
	Resources []string        `json:"resources,omitempty"`
	Spend     spendCapability `json:"spend"`
	Note      string          `json:"note"`
	// SyncMode is "full" or "spv"; in SPV mode the node, explorer and treasury
	// tools answer that they need the full node.
	SyncMode string `json:"syncMode"`
}

func dcr(atoms int64) float64 { return dcrutil.Amount(atoms).ToCoin() }

// capabilityTools is always registered (node domain is always granted) so every
// agent can introspect its own permissions and remaining spend allowance.
var capabilityTools = []toolDef{
	agentReadTool("node", "capabilities",
		"Report what this agent may do: its granted capability domains and current spend grant (account scope, caps, remaining daily allowance). Call this to discover your own permissions before attempting actions.",
		func(_ context.Context, a *agent, _ emptyInput) (any, error) {
			rep := capabilityReport{
				SyncMode:  services.ReadChainMode().Mode,
				Agent:     a.name,
				Domains:   sortedDomains(a.domainMap()),
				Resources: agentResourceURIs(a),
				Note:      "Tools outside your granted domains are not visible. A write/spend tool also needs the matching write scope in your grant (see spend.writeScopes); fund moves are additionally bounded by per-tx/daily DCR caps and you never receive the wallet passphrase.",
			}
			info, ok := grants.info(a.id)
			if !ok {
				rep.Spend = spendCapability{
					Granted: false,
					Note:    "No spend grant. Ask the user to grant spend access (account and caps) in the dashboard under Settings -> AI Agents.",
				}
				return rep, nil
			}
			spent := info.SpentAtoms
			if time.Since(info.WindowStart) >= grantWindow {
				spent = 0 // the rolling daily window has elapsed
			}
			sc := spendCapability{
				Granted:       true,
				Accounts:      info.Accounts,
				PerTxDCR:      dcr(info.PerTxAtoms),
				DailyDCR:      dcr(info.DailyAtoms),
				SpentTodayDCR: dcr(spent),
				Allowlist:     info.Allowlist,
				WriteScopes:   info.WriteScopes,
			}
			rem := info.DailyAtoms - spent
			if rem < 0 {
				rem = 0
			}
			sc.RemainingTodayDCR = dcr(rem)
			if !info.Expiry.IsZero() {
				sc.Expiry = info.Expiry.Format(time.RFC3339)
			}
			rep.Spend = sc
			return rep, nil
		}),
}
