// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"testing"

	pb "decred.org/dcrwallet/v5/rpc/walletrpc"
	"google.golang.org/grpc"

	"dcrpulse/internal/rpc"
)

// fakeSignWallet answers just what signing a message touches.
type fakeSignWallet struct {
	pb.WalletServiceClient // panic on anything unexpected

	validate *pb.ValidateAddressResponse

	// passphrase is the caller's slice, watched to see when it is wiped.
	passphrase   []byte
	unlockedWith []byte
	unlocked     []uint32
	locked       []uint32
	signed       []*pb.SignMessagesRequest_Message
	zeroAtSign   bool
}

func (f *fakeSignWallet) ValidateAddress(_ context.Context, _ *pb.ValidateAddressRequest, _ ...grpc.CallOption) (*pb.ValidateAddressResponse, error) {
	return f.validate, nil
}

func (f *fakeSignWallet) Accounts(_ context.Context, _ *pb.AccountsRequest, _ ...grpc.CallOption) (*pb.AccountsResponse, error) {
	return &pb.AccountsResponse{}, nil
}

func (f *fakeSignWallet) UnlockAccount(_ context.Context, in *pb.UnlockAccountRequest, _ ...grpc.CallOption) (*pb.UnlockAccountResponse, error) {
	f.unlockedWith = append([]byte(nil), in.Passphrase...)
	f.unlocked = append(f.unlocked, in.AccountNumber)
	return &pb.UnlockAccountResponse{}, nil
}

func (f *fakeSignWallet) LockAccount(_ context.Context, in *pb.LockAccountRequest, _ ...grpc.CallOption) (*pb.LockAccountResponse, error) {
	f.locked = append(f.locked, in.AccountNumber)
	return &pb.LockAccountResponse{}, nil
}

func (f *fakeSignWallet) SignMessages(_ context.Context, in *pb.SignMessagesRequest, _ ...grpc.CallOption) (*pb.SignMessagesResponse, error) {
	f.signed = append(f.signed, in.Messages...)
	f.zeroAtSign = bytes.Equal(f.passphrase, make([]byte, len(f.passphrase)))
	return &pb.SignMessagesResponse{Replies: []*pb.SignMessagesResponse_SignReply{{Signature: []byte{0xde, 0xad, 0xbe, 0xef}}}}, nil
}

func useSignWallet(t *testing.T, validate *pb.ValidateAddressResponse) *fakeSignWallet {
	t.Helper()
	f := &fakeSignWallet{validate: validate}
	prev := rpc.WalletGrpcClient
	rpc.WalletGrpcClient = f
	t.Cleanup(func() { rpc.WalletGrpcClient = prev })
	return f
}

func TestSignAddressMessageUnlocksOnlyTheOwningAccount(t *testing.T) {
	f := useSignWallet(t, &pb.ValidateAddressResponse{IsValid: true, IsMine: true, AccountNumber: 3})
	pass := []byte("hunter2")
	f.passphrase = pass

	sig, err := SignAddressMessage(context.Background(), "DsOwn", " hello \n", pass)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if sig != base64.StdEncoding.EncodeToString([]byte{0xde, 0xad, 0xbe, 0xef}) {
		t.Errorf("signature %q is not the wallet's signature in base64", sig)
	}
	if len(f.unlocked) != 1 || f.unlocked[0] != 3 {
		t.Errorf("unlocked accounts %v, want only account 3", f.unlocked)
	}
	if string(f.unlockedWith) != "hunter2" {
		t.Errorf("the wallet was unlocked with %q", f.unlockedWith)
	}
	if len(f.locked) != 1 || f.locked[0] != 3 {
		t.Errorf("relocked accounts %v, want account 3 locked again", f.locked)
	}
	if len(f.signed) != 1 || f.signed[0].Address != "DsOwn" || f.signed[0].Message != " hello \n" {
		t.Errorf("signed %+v, want the exact message for DsOwn", f.signed)
	}
}

// The passphrase is wiped as soon as the wallet has it, before the signing.
func TestSignAddressMessageWipesThePassphraseOnceTheWalletHasIt(t *testing.T) {
	f := useSignWallet(t, &pb.ValidateAddressResponse{IsValid: true, IsMine: true, AccountNumber: 0})
	pass := []byte("hunter2")
	f.passphrase = pass

	if _, err := SignAddressMessage(context.Background(), "DsOwn", "hello", pass); err != nil {
		t.Fatalf("sign: %v", err)
	}
	if !f.zeroAtSign {
		t.Error("the passphrase was still in memory while the message was signed")
	}
	if !bytes.Equal(pass, make([]byte, len(pass))) {
		t.Errorf("passphrase left as %q after signing", pass)
	}
}

func TestSignAddressMessageRefusesAddressesItCannotSignFor(t *testing.T) {
	cases := []struct {
		name     string
		validate *pb.ValidateAddressResponse
		want     error
	}{
		{"invalid", &pb.ValidateAddressResponse{IsValid: false}, ErrInvalidAddress},
		{"someone else's", &pb.ValidateAddressResponse{IsValid: true, IsMine: false}, ErrAddressNotOwned},
		{"xpub account", &pb.ValidateAddressResponse{IsValid: true, IsMine: true, AccountNumber: importedXpubAccountBase + 1}, ErrAddressWatchOnly},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := useSignWallet(t, c.validate)
			pass := []byte("hunter2")
			_, err := SignAddressMessage(context.Background(), "DsAny", "hello", pass)
			if !errors.Is(err, c.want) {
				t.Fatalf("err = %v, want %v", err, c.want)
			}
			if len(f.unlocked) != 0 || len(f.signed) != 0 {
				t.Errorf("unlocked %v and signed %d messages for a refused address", f.unlocked, len(f.signed))
			}
			if !bytes.Equal(pass, make([]byte, len(pass))) {
				t.Errorf("a refused request left the passphrase as %q", pass)
			}
		})
	}
}

// fakeVerifier stands in for dcrwallet's MessageVerificationService.
type fakeVerifier struct {
	pb.MessageVerificationServiceClient
	got   *pb.VerifyMessageRequest
	valid bool
}

func (f *fakeVerifier) VerifyMessage(_ context.Context, in *pb.VerifyMessageRequest, _ ...grpc.CallOption) (*pb.VerifyMessageResponse, error) {
	f.got = in
	return &pb.VerifyMessageResponse{Valid: f.valid}, nil
}

func useVerifier(t *testing.T, valid bool) *fakeVerifier {
	t.Helper()
	f := &fakeVerifier{valid: valid}
	prev := rpc.MessageVerificationClient
	rpc.MessageVerificationClient = f
	t.Cleanup(func() { rpc.MessageVerificationClient = prev })
	return f
}

func TestVerifyMessageHandsTheDecodedSignatureToTheWallet(t *testing.T) {
	f := useVerifier(t, true)
	valid, err := VerifyMessage(context.Background(), "DsAny", " hello ", " 3q2+7w== ")
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if !valid {
		t.Error("a signature the wallet accepted came back invalid")
	}
	if !bytes.Equal(f.got.Signature, []byte{0xde, 0xad, 0xbe, 0xef}) {
		t.Errorf("wallet got signature %x, want the base64 decoded", f.got.Signature)
	}
	if f.got.Address != "DsAny" || f.got.Message != " hello " {
		t.Errorf("wallet got %q / %q, want the address and the exact message", f.got.Address, f.got.Message)
	}
}

func TestVerifyMessageReportsAnInvalidSignature(t *testing.T) {
	useVerifier(t, false)
	valid, err := VerifyMessage(context.Background(), "DsAny", "hello", "3q2+7w==")
	if err != nil || valid {
		t.Errorf("got valid=%v err=%v, want an invalid signature without error", valid, err)
	}
}

func TestVerifyMessageRefusesASignatureThatIsNotBase64(t *testing.T) {
	f := useVerifier(t, true)
	_, err := VerifyMessage(context.Background(), "DsAny", "hello", "not base64!")
	if !errors.Is(err, ErrBadSignatureEncoding) {
		t.Fatalf("err = %v, want ErrBadSignatureEncoding", err)
	}
	if f.got != nil {
		t.Error("a malformed signature still went to the wallet")
	}
}
