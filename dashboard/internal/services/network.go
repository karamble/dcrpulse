// Copyright (c) 2015-2025 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"dcrpulse/internal/config"
	"dcrpulse/internal/rpc"

	"github.com/decred/dcrd/chaincfg/v3"
)

var (
	networkMu  sync.Mutex
	networkVal string
)

// networkPath is where the resolved network is kept for SPV mode, where there
// is no dcrd to ask. A var so tests can point it at a temp file.
var networkPath = func() string { return filepath.Join(config.StackControlDir(), "network") }

// CurrentNetwork returns "mainnet" or "testnet", lazily resolved via
// dcrd's getblockchaininfo. Only a successful resolution is cached for
// the process lifetime, since the chain identity doesn't change at
// runtime; a failed lookup (e.g. dcrd not yet reachable at startup) is
// returned without caching so a later call retries. The answer is also kept
// on disk, which is where SPV mode, with dcrd off, reads it from.
func CurrentNetwork(ctx context.Context) (string, error) {
	networkMu.Lock()
	defer networkMu.Unlock()
	if networkVal != "" {
		return networkVal, nil
	}
	if DcrdOff() {
		data, err := os.ReadFile(networkPath())
		if err != nil {
			return "", fmt.Errorf("network unknown in SPV mode: %w", err)
		}
		networkVal = strings.TrimSpace(string(data))
		return networkVal, nil
	}
	if rpc.DcrdClient == nil {
		return "", fmt.Errorf("dcrd client not initialized")
	}
	info, err := rpc.DcrdClient.GetBlockChainInfo(ctx)
	if err != nil {
		return "", fmt.Errorf("get blockchain info: %w", err)
	}
	chain := strings.ToLower(strings.TrimSpace(info.Chain))
	switch {
	case strings.Contains(chain, "main"):
		networkVal = "mainnet"
	case strings.Contains(chain, "test"):
		networkVal = "testnet"
	case strings.Contains(chain, "sim"):
		networkVal = "simnet"
	default:
		networkVal = chain
	}
	if err := os.MkdirAll(filepath.Dir(networkPath()), 0o700); err != nil {
		settLog.Warnf("Keep network for SPV mode: %v", err)
	} else if err := os.WriteFile(networkPath(), []byte(networkVal), 0o644); err != nil {
		settLog.Warnf("Keep network for SPV mode: %v", err)
	}
	return networkVal, nil
}

// cachedNetworkName returns the resolved network name without blocking on an
// RPC: cached process value, then daemon selection pointer, then persisted
// SPV network file, falling back to "mainnet".
func cachedNetworkName() string {
	networkMu.Lock()
	val := networkVal
	networkMu.Unlock()
	if val != "" {
		return val
	}
	if _, net := DaemonWalletSelection(); net != "" {
		return strings.ToLower(strings.TrimSpace(net))
	}
	if data, err := os.ReadFile(networkPath()); err == nil {
		if net := strings.ToLower(strings.TrimSpace(string(data))); net != "" {
			return net
		}
	}
	return "mainnet"
}

// chainParams returns dcrd's consensus parameters for the connected network, so
// callers read protocol constants from chaincfg rather than hardcoding mainnet
// values.
func chainParams(ctx context.Context) (*chaincfg.Params, error) {
	net, err := CurrentNetwork(ctx)
	if err != nil {
		return nil, err
	}
	switch net {
	case "mainnet":
		return chaincfg.MainNetParams(), nil
	case "testnet":
		return chaincfg.TestNet3Params(), nil
	case "simnet":
		return chaincfg.SimNetParams(), nil
	case "regnet":
		return chaincfg.RegNetParams(), nil
	}
	return nil, fmt.Errorf("unknown network %q", net)
}
