// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	pb "decred.org/dcrwallet/v5/rpc/walletrpc"

	"dcrpulse/internal/rpc"
	"dcrpulse/internal/utils"
)

var (
	ErrInvalidAddress       = errors.New("not a valid address")
	ErrAddressNotOwned      = errors.New("this address is not in this wallet")
	ErrAddressWatchOnly     = errors.New("this address belongs to a watch-only account, which has no key to sign with")
	ErrBadSignatureEncoding = errors.New("the signature is not valid base64")
)

// SignAddressMessage signs message with the key behind one of the wallet's own
// addresses and returns the signature in base64, as Decrediton and dcrctl do.
// Only the account that owns the address is unlocked, and only for the call.
func SignAddressMessage(ctx context.Context, address, message string, passphrase []byte) (string, error) {
	// A refused address never reaches the wallet; its passphrase is wiped too.
	defer utils.Zero(passphrase)
	va, err := ValidateAddress(ctx, address)
	if err != nil {
		return "", err
	}
	if !va.IsValid {
		return "", ErrInvalidAddress
	}
	if !va.IsMine {
		return "", ErrAddressNotOwned
	}
	if va.AccountNumber >= importedXpubAccountBase {
		return "", ErrAddressWatchOnly
	}
	return SignMsigMessage(ctx, va.AccountNumber, address, message, passphrase)
}

// VerifyMessage reports whether signature (base64) is a valid signature of
// message by address. It needs no keys, so it works on a locked or watch-only
// wallet.
func VerifyMessage(ctx context.Context, address, message, signature string) (bool, error) {
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(signature))
	if err != nil {
		return false, ErrBadSignatureEncoding
	}
	if rpc.MessageVerificationClient == nil {
		return false, fmt.Errorf("wallet gRPC client not initialized")
	}
	resp, err := rpc.MessageVerificationClient.VerifyMessage(ctx, &pb.VerifyMessageRequest{
		Address:   address,
		Message:   message,
		Signature: sig,
	})
	if err != nil {
		return false, err
	}
	return resp.GetValid(), nil
}
