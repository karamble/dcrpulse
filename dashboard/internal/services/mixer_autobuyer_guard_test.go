// Copyright (c) 2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"context"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"dcrpulse/internal/rpc"

	pb "decred.org/dcrwallet/v5/rpc/walletrpc"
	"google.golang.org/grpc"
)

type fakeMixerEOFStream struct {
	grpc.ServerStreamingClient[pb.RunAccountMixerResponse]
}

func (s *fakeMixerEOFStream) Recv() (*pb.RunAccountMixerResponse, error) {
	return nil, io.EOF
}

type fakeAccountMixer struct {
	pb.AccountMixerServiceClient
}

func (f *fakeAccountMixer) RunAccountMixer(ctx context.Context, req *pb.RunAccountMixerRequest, _ ...grpc.CallOption) (grpc.ServerStreamingClient[pb.RunAccountMixerResponse], error) {
	return &fakeMixerEOFStream{}, nil
}

type fakeMixerUnlockWallet struct {
	pb.WalletServiceClient
	mu          sync.Mutex
	preUnlocked bool
	locked      []uint32
}

func (f *fakeMixerUnlockWallet) Accounts(ctx context.Context, req *pb.AccountsRequest, _ ...grpc.CallOption) (*pb.AccountsResponse, error) {
	return &pb.AccountsResponse{
		Accounts: []*pb.AccountsResponse_Account{
			{AccountNumber: 2, AccountUnlocked: f.preUnlocked},
		},
	}, nil
}

func (f *fakeMixerUnlockWallet) UnlockAccount(ctx context.Context, req *pb.UnlockAccountRequest, _ ...grpc.CallOption) (*pb.UnlockAccountResponse, error) {
	return &pb.UnlockAccountResponse{}, nil
}

func (f *fakeMixerUnlockWallet) LockAccount(ctx context.Context, req *pb.LockAccountRequest, _ ...grpc.CallOption) (*pb.LockAccountResponse, error) {
	f.mu.Lock()
	f.locked = append(f.locked, req.AccountNumber)
	f.mu.Unlock()
	return &pb.LockAccountResponse{}, nil
}

func (f *fakeMixerUnlockWallet) PurchaseTickets(ctx context.Context, req *pb.PurchaseTicketsRequest, _ ...grpc.CallOption) (*pb.PurchaseTicketsResponse, error) {
	return &pb.PurchaseTicketsResponse{}, nil
}

func TestTicketPurchasesRefusedWhileAutobuyerRuns(t *testing.T) {
	restore := setAutobuyerRunning(true)
	t.Cleanup(restore)

	wallet := &fakeMixerUnlockWallet{preUnlocked: true}
	prevWallet := rpc.WalletGrpcClient
	rpc.WalletGrpcClient = wallet
	t.Cleanup(func() { rpc.WalletGrpcClient = prevWallet })

	_, err := PurchaseTickets(context.Background(), TicketAccounts{Source: 2, Change: 2}, 1, "vsp.example.org", "pk", []byte("pass"))
	if err == nil || !strings.Contains(err.Error(), "autobuyer") {
		t.Fatalf("PurchaseTickets while autobuyer running = %v, want autobuyer refusal", err)
	}

	err = StartPurchaseWorker(TicketAccounts{Source: 2, Change: 2, Mixed: true}, 1, "vsp.example.org", "pk", []byte("pass"))
	if err == nil || !strings.Contains(err.Error(), "autobuyer") {
		t.Fatalf("StartPurchaseWorker while autobuyer running = %v, want autobuyer refusal", err)
	}
}

func TestMixerRelocksChangeAccountOnlyWhenItUnlockedIt(t *testing.T) {
	prevMixer := rpc.AccountMixerClient
	rpc.AccountMixerClient = &fakeAccountMixer{}
	t.Cleanup(func() { rpc.AccountMixerClient = prevMixer })

	// Case 1: changeAccount already unlocked before StartMixer -> must NOT relock on stop.
	preOpenWallet := &fakeMixerUnlockWallet{preUnlocked: true}
	prevWallet := rpc.WalletGrpcClient
	rpc.WalletGrpcClient = preOpenWallet
	t.Cleanup(func() { rpc.WalletGrpcClient = prevWallet })

	if err := StartMixer([]byte("pass"), 1, 0, 2); err != nil {
		t.Fatalf("StartMixer (pre-unlocked): %v", err)
	}
	WaitForMixerStop(3 * time.Second)
	if IsMixerRunning() {
		t.Fatal("mixer still running after EOF")
	}
	preOpenWallet.mu.Lock()
	gotPreLocked := append([]uint32(nil), preOpenWallet.locked...)
	preOpenWallet.mu.Unlock()
	if len(gotPreLocked) != 0 {
		t.Fatalf("mixer relocked pre-unlocked change account: locked=%v, want []", gotPreLocked)
	}

	// Case 2: changeAccount locked before StartMixer -> MUST relock on stop.
	closedWallet := &fakeMixerUnlockWallet{preUnlocked: false}
	rpc.WalletGrpcClient = closedWallet
	if err := StartMixer([]byte("pass"), 1, 0, 2); err != nil {
		t.Fatalf("StartMixer (locked): %v", err)
	}
	WaitForMixerStop(3 * time.Second)
	closedWallet.mu.Lock()
	gotClosedLocked := append([]uint32(nil), closedWallet.locked...)
	closedWallet.mu.Unlock()
	if len(gotClosedLocked) != 1 || gotClosedLocked[0] != 2 {
		t.Fatalf("mixer did not relock change account it unlocked: locked=%v, want [2]", gotClosedLocked)
	}
}
