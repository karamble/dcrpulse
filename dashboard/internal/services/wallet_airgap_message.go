// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"

	"dcrpulse/internal/types"

	"github.com/karamble/dcrairgap"
	"github.com/karamble/dcrairgap/ur"
)

// A watch-only wallet of a hardware wallet's account holds no key to sign a
// message with. It asks the device instead: the request names the address by
// its path below the account, the device shows address and message, signs,
// and returns the signature as a file or a QR code.

// airgapMessageFile is the name the request is downloaded under; the device
// writes its answer beside it as message-signed.dcrmsg.
const airgapMessageFile = "message" + dcrairgap.ExtMessage

// ErrMessageNotSignable marks a message the device cannot be asked to sign.
var ErrMessageNotSignable = errors.New("the message is empty or too long for the device")

// ErrMessageSignatureRefused marks a device answer that is not a valid
// signature of the message by the expected address.
var ErrMessageSignatureRefused = errors.New("the signature was refused")

// BuildMessageSignRequest asks an air-gapped device to sign message with the
// key of one of the wallet's addresses. It uses no private keys.
func BuildMessageSignRequest(ctx context.Context, address, message string) (*types.AirgapMessageRequest, error) {
	device := walletSigningDevice(ctx)
	if message == "" || len(message) > device.Limits().MessageSize {
		return nil, ErrMessageNotSignable
	}
	va, err := ValidateAddress(ctx, address)
	if err != nil {
		return nil, err
	}
	if !va.IsValid {
		return nil, ErrInvalidAddress
	}
	if !va.IsMine || va.IsScript {
		return nil, ErrAddressNotOwned
	}
	params, err := chainParams(ctx)
	if err != nil {
		return nil, err
	}
	network, err := dcrairgap.NetworkName(params)
	if err != nil {
		return nil, err
	}
	account, err := Bip44AccountIndex(ctx, va.AccountNumber)
	if err != nil {
		return nil, err
	}
	fp, err := accountFingerprint(ctx, va.AccountNumber)
	if err != nil {
		return nil, err
	}
	req := dcrairgap.MessageRequest{
		Network:   network,
		Account:   account,
		Branch:    addressBranch(va),
		Index:     va.Index,
		AccountFP: &fp,
		Message:   message,
	}
	// A device that reads files is told the address it must sign with. The
	// other one returns the signature alone, checked here against the address.
	if device.HasFiles() {
		req.ExpectedAddress = address
	}
	payload, err := req.Payload(device)
	if err != nil {
		return nil, err
	}
	out := &types.AirgapMessageRequest{
		Device:       device.String(),
		RequestParts: ur.EncodeParts(dcrairgap.URSignMessage, payload, ur.MaxFragment),
		AccountFp:    hex.EncodeToString(fp[:]),
	}
	if device.HasFiles() {
		out.RequestB64 = base64.StdEncoding.EncodeToString(payload)
		out.FileName = airgapMessageFile
	}
	return out, nil
}

// ReadMessageSignature reads the device's answer to a message request (the
// bytes of its file or its scanned code) and requires a valid signature of
// message by address on the wallet's network.
func ReadMessageSignature(ctx context.Context, data []byte, address, message string) (*types.AirgapMessageSignature, error) {
	params, err := chainParams(ctx)
	if err != nil {
		return nil, err
	}
	return readMessageSignature(data, address, message, params.Name)
}

func readMessageSignature(data []byte, address, message, walletNetwork string) (*types.AirgapMessageSignature, error) {
	refuse := func(err error) (*types.AirgapMessageSignature, error) {
		return nil, fmt.Errorf("%w: %v", ErrMessageSignatureRefused, err)
	}
	sig, err := dcrairgap.ParseMessageSignature(data)
	if err != nil {
		return refuse(err)
	}
	// A signature that names no address is checked against the one asked for.
	bare := sig.Address == ""
	sig.Bind(walletNetwork, address)
	signed, err := dcrairgap.Params(sig.Network)
	if err != nil {
		return refuse(err)
	}
	if signed.Name != walletNetwork {
		return refuse(fmt.Errorf("signed for %s, this wallet runs on %s", sig.Network, walletNetwork))
	}
	if sig.Address != address {
		return refuse(fmt.Errorf("signed by %s, not by the address asked for", sig.Address))
	}
	if err := sig.Verify(message); err != nil {
		return refuse(err)
	}
	out := &types.AirgapMessageSignature{Address: sig.Address, Signature: sig.Base64()}
	if !bare {
		out.AccountFp = hex.EncodeToString(sig.AccountFP[:])
	}
	return out, nil
}
