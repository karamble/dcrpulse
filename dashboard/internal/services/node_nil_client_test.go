// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"context"
	"testing"

	"dcrpulse/internal/rpc"
)

func TestNodeFetchersReturnErrorWhenDcrdClientIsNil(t *testing.T) {
	orig := rpc.DcrdClient
	rpc.DcrdClient = nil
	t.Cleanup(func() { rpc.DcrdClient = orig })

	ctx := context.Background()

	if _, err := FetchDashboardData(); err == nil {
		t.Fatal("FetchDashboardData with nil DcrdClient returned nil error")
	}
	if _, err := FetchNodeStatus(ctx); err == nil {
		t.Fatal("FetchNodeStatus with nil DcrdClient returned nil error")
	}
	if _, err := FetchBlockchainInfo(ctx); err == nil {
		t.Fatal("FetchBlockchainInfo with nil DcrdClient returned nil error")
	}
	if _, err := FetchNetworkInfo(ctx); err == nil {
		t.Fatal("FetchNetworkInfo with nil DcrdClient returned nil error")
	}
	if _, err := FetchPeers(ctx); err == nil {
		t.Fatal("FetchPeers with nil DcrdClient returned nil error")
	}
	if _, err := FetchSupplyInfo(ctx); err == nil {
		t.Fatal("FetchSupplyInfo with nil DcrdClient returned nil error")
	}
	if _, err := FetchStakingInfo(ctx); err == nil {
		t.Fatal("FetchStakingInfo with nil DcrdClient returned nil error")
	}
	if _, err := FetchMempoolInfo(ctx); err == nil {
		t.Fatal("FetchMempoolInfo with nil DcrdClient returned nil error")
	}
}
