// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	pb "decred.org/dcrwallet/v5/rpc/walletrpc"
	"github.com/karamble/dcrairgap/ur"
	"google.golang.org/grpc"

	"dcrpulse/internal/rpc"
)

// The device signed this message with address 0/3 of its account 0.
const (
	deviceMessage     = "dcrairgap simulator check"
	deviceMessageAddr = "DsWVD9Ra5bV5aoBF4LB7uQCBAg3GYs1jS69"
)

// pairedWallet is a watch-only wallet of the device's account.
type pairedWallet struct {
	pb.WalletServiceClient
	validate map[string]*pb.ValidateAddressResponse
}

func (w pairedWallet) ValidateAddress(_ context.Context, in *pb.ValidateAddressRequest, _ ...grpc.CallOption) (*pb.ValidateAddressResponse, error) {
	if r, ok := w.validate[in.Address]; ok {
		return r, nil
	}
	return &pb.ValidateAddressResponse{IsValid: false}, nil
}

func (pairedWallet) GetAccountExtendedPubKey(context.Context, *pb.GetAccountExtendedPubKeyRequest, ...grpc.CallOption) (*pb.GetAccountExtendedPubKeyResponse, error) {
	return &pb.GetAccountExtendedPubKeyResponse{AccExtendedPubKey: deviceDpub}, nil
}

func usePairedWallet(t *testing.T) {
	t.Helper()
	onMainnet(t)
	prev := rpc.WalletGrpcClient
	rpc.WalletGrpcClient = pairedWallet{validate: map[string]*pb.ValidateAddressResponse{
		deviceMessageAddr: {IsValid: true, IsMine: true, AccountNumber: 0, Index: 3},
		"DsScript":        {IsValid: true, IsMine: true, IsScript: true},
		"DsOther":         {IsValid: true},
	}}
	t.Cleanup(func() { rpc.WalletGrpcClient = prev })
}

// The request built for the device's address is, apart from the expected
// address it adds, the one the device signed in the simulator.
func TestBuildMessageSignRequest(t *testing.T) {
	usePairedWallet(t)
	out, err := BuildMessageSignRequest(context.Background(), deviceMessageAddr, deviceMessage)
	if err != nil {
		t.Fatal(err)
	}
	got, err := base64.StdEncoding.DecodeString(out.RequestB64)
	if err != nil {
		t.Fatal(err)
	}
	// The fixture is array(7); ours is array(8) with the address appended.
	signed := airgapFixture(t, "message.dcrmsg")
	want := append([]byte{0x88}, signed[1:]...)
	want = append(want, 0x78, byte(len(deviceMessageAddr)))
	want = append(want, deviceMessageAddr...)
	if !bytes.Equal(got, want) {
		t.Fatalf("request\n got %x\nwant %x", got, want)
	}
	if out.FileName != "message.dcrmsg" || out.AccountFp != deviceFp {
		t.Fatalf("file %q, fingerprint %q", out.FileName, out.AccountFp)
	}
	if urType, payload, err := ur.Decode(out.RequestParts...); err != nil || urType != "dcr-sign-message" || !bytes.Equal(payload, got) {
		t.Fatalf("parts carry %q (%v)", urType, err)
	}
}

func TestBuildMessageSignRequestRefusals(t *testing.T) {
	usePairedWallet(t)
	ctx := context.Background()
	tests := []struct {
		name, address, message string
		want                   error
	}{
		{"an unknown address", "nonsense", "m", ErrInvalidAddress},
		{"another wallet's address", "DsOther", "m", ErrAddressNotOwned},
		{"a script address", "DsScript", "m", ErrAddressNotOwned},
		{"an empty message", deviceMessageAddr, "", ErrMessageNotSignable},
		{"a huge message", deviceMessageAddr, strings.Repeat("m", 1<<20), ErrMessageNotSignable},
	}
	for _, tc := range tests {
		if _, err := BuildMessageSignRequest(ctx, tc.address, tc.message); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
}

func TestReadMessageSignatureFromDevice(t *testing.T) {
	for _, name := range []string{"message-signed.dcrmsg", "message-signature.ur"} {
		sig, err := readMessageSignature(airgapFixture(t, name), deviceMessageAddr, deviceMessage, "mainnet")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if sig.Address != deviceMessageAddr || sig.AccountFp != deviceFp || len(sig.Signature) != 88 {
			t.Fatalf("%s: got %+v", name, sig)
		}
	}
}

func TestReadMessageSignatureRefusals(t *testing.T) {
	file := airgapFixture(t, "message-signed.dcrmsg")
	tests := []struct {
		name                      string
		data                      []byte
		address, message, network string
	}{
		{"another message", file, deviceMessageAddr, deviceMessage + ".", "mainnet"},
		{"another address", file, "DsUWgKzqpXH9n2MtjJDo8GpaytcyYuWEa2k", deviceMessage, "mainnet"},
		{"another network", file, deviceMessageAddr, deviceMessage, "testnet3"},
		{"an account code", airgapFixture(t, "account.ur"), deviceMessageAddr, deviceMessage, "mainnet"},
		{"other bytes", []byte("signature"), deviceMessageAddr, deviceMessage, "mainnet"},
	}
	for _, tc := range tests {
		if _, err := readMessageSignature(tc.data, tc.address, tc.message, tc.network); !errors.Is(err, ErrMessageSignatureRefused) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
}
