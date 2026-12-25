// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"dcrpulse/internal/rpc"
	"dcrpulse/internal/types"

	pb "decred.org/dcrwallet/v5/rpc/walletrpc"
	"google.golang.org/grpc"
)

func TestRegisterSyncCancelImmediatelyCancelsWhenPaused(t *testing.T) {
	for SyncPaused() {
		ResumeSync()
	}
	t.Cleanup(func() {
		RegisterSyncCancel(nil)
		for SyncPaused() {
			ResumeSync()
		}
	})

	PauseSync()
	cancelled := false
	RegisterSyncCancel(func() { cancelled = true })
	if !cancelled {
		t.Fatal("RegisterSyncCancel did not immediately cancel while PauseSync was active")
	}
}

func TestWalletSwitchGuardBlocksUnlockedOpsAndRestoreDiscovery(t *testing.T) {
	beginUnlockedOp()
	err := walletSwitchGuard()
	endUnlockedOp()
	if !errors.Is(err, ErrSwitchWhileBusy) {
		t.Fatalf("walletSwitchGuard with unlockedOps>0 = %v, want ErrSwitchWhileBusy", err)
	}

	restoreDiscoveryActive.Store(true)
	err = walletSwitchGuard()
	restoreDiscoveryActive.Store(false)
	if !errors.Is(err, ErrSwitchWhileRescanning) {
		t.Fatalf("walletSwitchGuard with RestoreDiscoveryActive = %v, want ErrSwitchWhileRescanning", err)
	}
}

type errAccountsWallet struct {
	pb.WalletServiceClient
}

func (errAccountsWallet) Accounts(context.Context, *pb.AccountsRequest, ...grpc.CallOption) (*pb.AccountsResponse, error) {
	return nil, errors.New("transient gRPC error")
}

func TestStartAutobuyerFailsClosedOnPrivacyLookupError(t *testing.T) {
	prevW, prevTB := rpc.WalletGrpcClient, rpc.TicketBuyerClient
	rpc.WalletGrpcClient = errAccountsWallet{}
	rpc.TicketBuyerClient = struct{ pb.TicketBuyerServiceClient }{}
	t.Cleanup(func() {
		rpc.WalletGrpcClient, rpc.TicketBuyerClient = prevW, prevTB
	})

	err := StartAutobuyer(&types.AutobuyerSettings{
		Account:           0,
		VspHost:           "https://vsp.example",
		VspPubkey:         "pk",
		BalanceToMaintain: 1,
	}, []byte("pass"))
	if err == nil || !strings.Contains(err.Error(), "resolve ticket accounts") {
		t.Fatalf("StartAutobuyer err = %v, want fail-closed resolve ticket accounts error", err)
	}
	if IsAutobuyerRunning() {
		StopAutobuyer()
		t.Fatal("autobuyer remained running after failed privacy lookup")
	}
}

func TestCurrentWalletLogPathUsesActiveNetwork(t *testing.T) {
	useNetwork(t, "testnet", "")
	got := currentWalletLogPath()
	if !strings.Contains(got, filepath.Join("logs", "testnet", "dcrwallet.log")) {
		t.Fatalf("currentWalletLogPath() = %q, want testnet path", got)
	}
}
