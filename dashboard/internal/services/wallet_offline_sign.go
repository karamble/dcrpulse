// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"

	"dcrpulse/internal/rpc"
	"dcrpulse/internal/types"

	pb "decred.org/dcrwallet/v5/rpc/walletrpc"
	"github.com/decred/dcrd/chaincfg/chainhash"
	"github.com/decred/dcrd/chaincfg/v3"
	"github.com/decred/dcrd/hdkeychain/v3"
	"github.com/decred/dcrd/wire"
	"github.com/karamble/dcrairgap"
	"github.com/karamble/dcrairgap/ur"
)

// A hardware signer cannot sign a bare Decred transaction: for every input it
// needs the script and amount being spent, the funding transaction that proves
// them, and the path of the key, and for the change output the path that
// proves it pays the device's own keys. Decred has no PSBT, so the device app
// defines a sign request that carries this. As a watch-only wallet of the
// device's account, dcrpulse knows all of it and only assembles it.

// ErrSignRequestRefused marks a transaction the device would refuse to sign.
var ErrSignRequestRefused = errors.New("the device would refuse this transaction")

// accountFingerprint returns the fingerprint the device shows for the
// account: it refuses a request or ignores a balance made for another one.
func accountFingerprint(ctx context.Context, sourceAccount uint32) ([4]byte, error) {
	dpub, err := GetAccountExtendedPubKey(ctx, sourceAccount)
	if err != nil {
		return [4]byte{}, err
	}
	params, err := chainParams(ctx)
	if err != nil {
		return [4]byte{}, err
	}
	key, err := hdkeychain.NewKeyFromString(dpub, params)
	if err != nil {
		return [4]byte{}, fmt.Errorf("parse account xpub: %w", err)
	}
	return dcrairgap.Fingerprint(key), nil
}

// prevoutInfo returns the script, owning address and amount of an output the
// wallet owns, and the serialized transaction that created it, read from the
// wallet's own record of that transaction.
func prevoutInfo(ctx context.Context, prevHash chainhash.Hash, prevIndex uint32) (script []byte, address string, amount int64, rawTx []byte, err error) {
	resp, err := rpc.WalletGrpcClient.GetTransaction(ctx, &pb.GetTransactionRequest{TransactionHash: prevHash[:]})
	if err != nil {
		return nil, "", 0, nil, fmt.Errorf("get prevout tx %s: %w", prevHash, err)
	}
	if resp.Transaction == nil {
		return nil, "", 0, nil, fmt.Errorf("prevout tx %s not found in wallet", prevHash)
	}
	for _, c := range resp.Transaction.Credits {
		if c.Index == prevIndex {
			return c.OutputScript, c.Address, c.Amount, resp.Transaction.Transaction, nil
		}
	}
	return nil, "", 0, nil, fmt.Errorf("prevout %s:%d is not owned by this wallet", prevHash, prevIndex)
}

// fundingPrefix returns a serialized transaction without its witness data,
// the form the device hashes to check the coin it is asked to spend.
func fundingPrefix(rawTx []byte) ([]byte, error) {
	var tx wire.MsgTx
	if err := tx.Deserialize(bytes.NewReader(rawTx)); err != nil {
		return nil, err
	}
	return tx.BytesPrefix()
}

// addressBranch returns the branch of a validated wallet address.
func addressBranch(va *pb.ValidateAddressResponse) uint32 {
	if va.IsInternal {
		return 1
	}
	return 0
}

// BuildSignRequest constructs an unsigned transaction and packages it as a
// sign request for an air-gapped hardware wallet. It uses no private keys
// (works for watch-only wallets): dcrwallet selects coins and derives change,
// and every input is completed with its script, path and funding transaction.
func BuildSignRequest(ctx context.Context, sourceAccount uint32, outputs []types.TxRecipient, sendAll bool) (*types.SignRequestExport, error) {
	params, err := chainParams(ctx)
	if err != nil {
		return nil, err
	}
	return buildSignRequest(ctx, params, sourceAccount, outputs, sendAll)
}

func buildSignRequest(ctx context.Context, params *chaincfg.Params, sourceAccount uint32, outputs []types.TxRecipient, sendAll bool) (*types.SignRequestExport, error) {
	if rpc.WalletGrpcClient == nil {
		return nil, fmt.Errorf("wallet gRPC client not initialized")
	}
	cResp, err := ConstructTransaction(ctx, sourceAccount, outputs, sendAll)
	if err != nil {
		return nil, err
	}
	var tx wire.MsgTx
	if err := tx.Deserialize(bytes.NewReader(cResp.UnsignedTransaction)); err != nil {
		return nil, fmt.Errorf("decode unsigned tx: %w", err)
	}
	device := walletSigningDevice(ctx)
	// Told before any funding transaction is fetched, with what to do.
	if n, most := len(tx.TxIn), device.Limits().Inputs; n > most {
		return nil, fmt.Errorf("%w: this amount takes %d coins of the account and the device signs at most %d in one transaction; send a smaller amount, or combine coins first with smaller sends to your own address",
			ErrSignRequestRefused, n, most)
	}

	// The device derives keys by BIP44 account index (m/44'/coin'/account'/...).
	// For an imported xpub account dcrwallet's number is >= 2^31, not the real
	// index, so resolve the index the xpub was imported under.
	bip44Account, err := Bip44AccountIndex(ctx, sourceAccount)
	if err != nil {
		return nil, err
	}

	req := &dcrairgap.SignRequest{
		TxVersion: tx.Version,
		Account:   bip44Account,
		LockTime:  tx.LockTime,
		Expiry:    tx.Expiry,
	}
	// The fingerprint is optional in the format: a request without it still
	// signs, so a lookup failure only costs the wrong-wallet pre-check.
	if fp, err := accountFingerprint(ctx, sourceAccount); err == nil {
		req.AccountFP = &fp
	} else {
		wlltLog.Warnf("Sign request without account fingerprint: %v", err)
	}

	// Naming the network has the device refuse the request while it is
	// switched to another one.
	network, err := dcrairgap.WireNetworkOf(params)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSignRequestRefused, err)
	}
	req.Network = &network

	for i := range tx.TxIn {
		in := tx.TxIn[i]
		prevHash := in.PreviousOutPoint.Hash
		prevIndex := in.PreviousOutPoint.Index

		prevScript, address, amount, rawTx, perr := prevoutInfo(ctx, prevHash, prevIndex)
		if perr != nil {
			return nil, perr
		}
		funding, ferr := fundingPrefix(rawTx)
		if ferr != nil {
			return nil, fmt.Errorf("funding transaction %s: %w", prevHash, ferr)
		}
		va, verr := ValidateAddress(ctx, address)
		if verr != nil {
			return nil, fmt.Errorf("validate input address %s: %w", address, verr)
		}
		req.Inputs = append(req.Inputs, dcrairgap.Input{
			PrevHash:     prevHash,
			PrevIndex:    prevIndex,
			Tree:         in.PreviousOutPoint.Tree,
			Sequence:     in.Sequence,
			ValueIn:      amount,
			Branch:       addressBranch(va),
			Index:        va.Index,
			PrevScript:   prevScript,
			PrevTxPrefix: funding,
		})
	}

	decoded, err := DecodeRawTransaction(ctx, cResp.UnsignedTransaction)
	if err != nil {
		return nil, fmt.Errorf("decode outputs: %w", err)
	}

	var change int64
	for i := range tx.TxOut {
		out := tx.TxOut[i]
		// Only the real change output returning to an internal non-script
		// address of sourceAccount carries a path: the device shows every
		// output without one as a recipient, so another account of the
		// wallet, an imported script, an external receive address or a
		// send-all destination must stay a recipient. Fail safe to recipient
		// when ownership or role is uncertain.
		var path *dcrairgap.Path
		if !sendAll && cResp.ChangeIndex >= 0 && int32(i) == cResp.ChangeIndex &&
			i < len(decoded.Outputs) && len(decoded.Outputs[i].Addresses) == 1 {
			if va, verr := ValidateAddress(ctx, decoded.Outputs[i].Addresses[0]); verr == nil &&
				va.IsMine && !va.IsScript && va.AccountNumber == sourceAccount && va.IsInternal {
				path = &dcrairgap.Path{Branch: addressBranch(va), Index: va.Index}
				change += out.Value
			}
		}
		req.Outputs = append(req.Outputs, dcrairgap.Output{
			Value:    out.Value,
			Version:  out.Version,
			PkScript: out.PkScript,
			Change:   path,
		})
	}

	payload, err := req.Payload(device)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSignRequestRefused, err)
	}

	export := &types.SignRequestExport{
		Device:              device.String(),
		SignRequestParts:    ur.EncodeParts(dcrairgap.URSignRequest, payload, ur.MaxFragment),
		InputsTotalAtoms:    req.InputTotal(),
		OutputsTotalAtoms:   req.OutputTotal(),
		ChangeAtoms:         change,
		FeeAtoms:            req.InputTotal() - req.OutputTotal(),
		TotalDebitedAtoms:   req.InputTotal() - change,
		EstimatedSignedSize: cResp.EstimatedSignedSize,
	}
	if device.HasFiles() {
		export.SignRequestB64 = base64.StdEncoding.EncodeToString(req.Encode())
	}
	if req.AccountFP != nil {
		export.AccountFp = hex.EncodeToString(req.AccountFP[:])
	}
	return export, nil
}
