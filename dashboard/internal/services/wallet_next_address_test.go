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
)

type fakeAddressWallet struct {
	pb.WalletServiceClient
	address     string
	nextErr     error
	validate    *pb.ValidateAddressResponse
	validateErr error
	asked       *pb.NextAddressRequest
}

func (f *fakeAddressWallet) NextAddress(_ context.Context, in *pb.NextAddressRequest, _ ...grpc.CallOption) (*pb.NextAddressResponse, error) {
	f.asked = in
	if f.nextErr != nil {
		return nil, f.nextErr
	}
	return &pb.NextAddressResponse{Address: f.address}, nil
}

func (f *fakeAddressWallet) ValidateAddress(_ context.Context, _ *pb.ValidateAddressRequest, _ ...grpc.CallOption) (*pb.ValidateAddressResponse, error) {
	return f.validate, f.validateErr
}

func TestNextReceiveAddressCarriesItsIndex(t *testing.T) {
	orig := rpc.WalletGrpcClient
	t.Cleanup(func() { rpc.WalletGrpcClient = orig })

	own := func(index uint32) *pb.ValidateAddressResponse {
		return &pb.ValidateAddressResponse{IsValid: true, IsMine: true, AccountNumber: 2, Index: index}
	}
	tests := []struct {
		name        string
		validate    *pb.ValidateAddressResponse
		validateErr error
		want        *uint32
	}{
		{"own receive address", own(5), nil, ptr(uint32(5))},
		{"the first address", own(0), nil, ptr(uint32(0))},
		{"lookup failed", nil, errors.New("down"), nil},
		{"not valid", &pb.ValidateAddressResponse{IsMine: true, AccountNumber: 2, Index: 5}, nil, nil},
		{"not the wallet's", &pb.ValidateAddressResponse{IsValid: true, AccountNumber: 2, Index: 5}, nil, nil},
		{"a script", &pb.ValidateAddressResponse{IsValid: true, IsMine: true, IsScript: true, AccountNumber: 2, Index: 5}, nil, nil},
		{"a change address", &pb.ValidateAddressResponse{IsValid: true, IsMine: true, IsInternal: true, AccountNumber: 2, Index: 5}, nil, nil},
		{"another account", &pb.ValidateAddressResponse{IsValid: true, IsMine: true, AccountNumber: 3, Index: 5}, nil, nil},
	}
	for _, tc := range tests {
		fake := &fakeAddressWallet{address: "DsNext", validate: tc.validate, validateErr: tc.validateErr}
		rpc.WalletGrpcClient = fake
		addr, index, err := NextReceiveAddress(context.Background(), 2)
		if err != nil || addr != "DsNext" {
			t.Fatalf("%s: address %q, err %v", tc.name, addr, err)
		}
		if (index == nil) != (tc.want == nil) || (index != nil && *index != *tc.want) {
			t.Errorf("%s: index %v, want %v", tc.name, index, tc.want)
		}
		if fake.asked.Account != 2 || fake.asked.Kind != pb.NextAddressRequest_BIP0044_EXTERNAL {
			t.Errorf("%s: asked for %+v", tc.name, fake.asked)
		}
	}

	rpc.WalletGrpcClient = &fakeAddressWallet{nextErr: errors.New("locked"), validate: own(5)}
	if addr, index, err := NextReceiveAddress(context.Background(), 2); err == nil || addr != "" || index != nil {
		t.Fatalf("a failed address request gave %q %v %v", addr, index, err)
	}
}

func ptr[T any](v T) *T { return &v }
