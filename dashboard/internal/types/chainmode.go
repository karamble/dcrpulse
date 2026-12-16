// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package types

// ChainMode is the stack's sync mode as written to the shared pointer. Rev is
// bumped whenever the wallet daemons must restart; Handover marks a full node
// that has not caught up yet, during which the wallet keeps syncing over SPV.
type ChainMode struct {
	Mode     string `json:"mode"`
	Rev      int    `json:"rev"`
	Handover bool   `json:"handover"`
}

// ChainModeStatus is what the dashboard reports about the sync mode.
type ChainModeStatus struct {
	Mode       string `json:"mode"`
	Handover   bool   `json:"handover"`
	DcrdSynced bool   `json:"dcrdSynced"`
	WalletSync string `json:"walletSync"`
}

// SetChainModeRequest switches the stack to "full" or "spv".
type SetChainModeRequest struct {
	Mode string `json:"mode"`
}
