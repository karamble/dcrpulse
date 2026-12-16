// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"context"
	"errors"
	"testing"

	pb "decred.org/dcrwallet/v5/rpc/walletrpc"
	"google.golang.org/grpc"

	"dcrpulse/internal/rpc"
	"dcrpulse/internal/types"
)

type fakePriceWallet struct {
	pb.WalletServiceClient // panic on anything unexpected
	price                  int64
	err                    error
}

func (f fakePriceWallet) TicketPrice(context.Context, *pb.TicketPriceRequest, ...grpc.CallOption) (*pb.TicketPriceResponse, error) {
	return &pb.TicketPriceResponse{TicketPrice: f.price}, f.err
}

func usePriceWallet(t *testing.T, w pb.WalletServiceClient) {
	t.Helper()
	prev := rpc.WalletGrpcClient
	rpc.WalletGrpcClient = w
	t.Cleanup(func() { rpc.WalletGrpcClient = prev })
}

func TestSPVTicketPriceComesFromTheWallet(t *testing.T) {
	usePriceWallet(t, fakePriceWallet{price: 2345000000})
	var info types.WalletStakingInfo
	spvTicketPrice(context.Background(), &info)
	if info.CurrentDifficulty != 23.45 {
		t.Errorf("ticket price %v DCR, want 23.45", info.CurrentDifficulty)
	}
}

func TestSPVTicketPriceLeavesTheFormEmptyOnAWalletError(t *testing.T) {
	usePriceWallet(t, fakePriceWallet{price: 2345000000, err: errors.New("not synced")})
	var info types.WalletStakingInfo
	spvTicketPrice(context.Background(), &info)
	if info.CurrentDifficulty != 0 {
		t.Errorf("ticket price %v DCR after a wallet error, want 0", info.CurrentDifficulty)
	}
}
