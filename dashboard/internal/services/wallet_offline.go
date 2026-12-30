// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"dcrpulse/internal/rpc"
	"dcrpulse/internal/types"

	pb "decred.org/dcrwallet/v5/rpc/walletrpc"
	"github.com/decred/dcrd/chaincfg/chainhash"
	"github.com/decred/dcrd/dcrutil/v4"
	"github.com/decred/dcrd/wire"
	"github.com/karamble/dcrairgap"
	"github.com/karamble/dcrairgap/ur"
)

// MaxSignedTxBytes caps the size of a parsed transaction. It equals dcrd's
// standard transaction size, the largest a node relays by default.
const MaxSignedTxBytes = 100_000

// sectionHeaderRe matches a hardware-wallet export section line such as
// "=== signed tx hex ===".
var sectionHeaderRe = regexp.MustCompile(`(?i)^\s*===.*===\s*$`)

// ParseSignedTransaction extracts and validates a signed Decred transaction from
// hardware-wallet input. The Foundation Passport ".dcrtx" file is exactly the raw
// serialized transaction bytes, so that is tried first; failing that, the input is
// interpreted as text: the scanned parts of a UR:DCR-SIGNED-TX series, a bare hex
// string, or an export with "=== ... ===" sections (a hex body under the "signed
// tx hex" section). It returns the serialized bytes
// and the deserialized transaction so callers can reject malformed input before
// contacting a daemon.
func ParseSignedTransaction(data []byte) ([]byte, *wire.MsgTx, error) {
	// Binary: the input is the raw serialized transaction.
	if txBytes, tx, ok := deserializeTx(data); ok {
		return txBytes, tx, nil
	}

	// Scanned codes: the parts of the device's UR:DCR-SIGNED-TX series.
	if text := strings.TrimSpace(string(data)); len(text) > 3 && strings.EqualFold(text[:3], "ur:") {
		urType, _, err := ur.Decode(strings.Fields(text)...)
		if err != nil {
			return nil, nil, err
		}
		if urType != dcrairgap.URSignedTx {
			return nil, nil, fmt.Errorf("the code is %q, not a signed transaction", urType)
		}
		// The module reads the code of either device.
		if signed, err := dcrairgap.ParseSignedTx([]byte(text)); err == nil {
			if raw, err := signed.Bytes(); err == nil {
				if txBytes, tx, ok := deserializeTx(raw); ok {
					return txBytes, tx, nil
				}
			}
		}
		return nil, nil, fmt.Errorf("the code holds no valid Decred transaction")
	}

	// Text: a "=== ... ===" line starts a new section. Bodies under a header
	// containing "signed tx hex" are tried first; any other block (including the
	// whole input when there are no headers, i.e. a bare hex paste) is tried after.
	normalized := strings.ReplaceAll(string(data), "\r\n", "\n")
	var preferred, candidates []string
	var cur strings.Builder
	headerSigned := false
	flush := func() {
		if cur.Len() == 0 {
			return
		}
		if headerSigned {
			preferred = append(preferred, cur.String())
		} else {
			candidates = append(candidates, cur.String())
		}
		cur.Reset()
	}
	for _, line := range strings.Split(normalized, "\n") {
		if sectionHeaderRe.MatchString(line) {
			flush()
			headerSigned = strings.Contains(strings.ToLower(line), "signed tx hex")
			continue
		}
		cur.WriteString(line)
		cur.WriteByte('\n')
	}
	flush()

	for _, block := range append(preferred, candidates...) {
		if txBytes, tx, ok := decodeHexTxCandidate(block); ok {
			return txBytes, tx, nil
		}
	}
	return nil, nil, fmt.Errorf("no valid Decred transaction found in input")
}

// deserializeTx validates raw serialized transaction bytes: within the size cap,
// deserializing cleanly with no trailing data, and having at least one input and
// one output.
func deserializeTx(b []byte) ([]byte, *wire.MsgTx, bool) {
	if len(b) == 0 || len(b) > MaxSignedTxBytes || TxCountsFit(b) != nil {
		return nil, nil, false
	}
	rdr := bytes.NewReader(b)
	var tx wire.MsgTx
	if err := tx.Deserialize(rdr); err != nil || rdr.Len() != 0 {
		return nil, nil, false
	}
	if len(tx.TxIn) == 0 || len(tx.TxOut) == 0 {
		return nil, nil, false
	}
	return b, &tx, true
}

// decodeHexTxCandidate reads one text block as hex-encoded transaction bytes,
// stripping whitespace and an optional 0x prefix before decoding.
func decodeHexTxCandidate(block string) ([]byte, *wire.MsgTx, bool) {
	s := strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\t', '\n', '\r':
			return -1
		}
		return r
	}, block)
	s = strings.TrimPrefix(s, "0x")
	s = strings.TrimPrefix(s, "0X")
	if len(s) == 0 || len(s)%2 != 0 {
		return nil, nil, false
	}
	b, err := hex.DecodeString(s)
	if err != nil {
		return nil, nil, false
	}
	return deserializeTx(b)
}

// ErrSignedTxMismatch marks a signed transaction that is not the one its sign
// request asked for, or whose signatures do not verify.
var ErrSignedTxMismatch = errors.New("signed transaction does not match its request")

// CheckSignedAgainstRequest requires tx to be the transaction a sign request
// asked for, byte for byte, with a valid signature on every input.
func CheckSignedAgainstRequest(request []byte, tx *wire.MsgTx) error {
	req, err := dcrairgap.DecodeSignRequest(request)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrSignedTxMismatch, err)
	}
	if err := req.VerifySignatures(tx); err != nil {
		return fmt.Errorf("%w: %v", ErrSignedTxMismatch, err)
	}
	return nil
}

// PreviewSignedTransaction parses and decodes a signed transaction into a summary
// the user can verify before broadcasting. Fee is derived from the committed input
// amounts; if any input lacks one, FeeKnown is false and the fee is omitted rather
// than reported as a bogus value. A sign request, when given, must be the one the
// transaction answers.
func PreviewSignedTransaction(ctx context.Context, data, request []byte) (*types.SignedTxPreview, error) {
	txBytes, tx, err := ParseSignedTransaction(data)
	if err != nil {
		return nil, err
	}
	if len(request) > 0 {
		if err := CheckSignedAgainstRequest(request, tx); err != nil {
			return nil, err
		}
	}
	decoded, err := DecodeRawTransaction(ctx, txBytes)
	if err != nil {
		return nil, err
	}

	const maxAtoms = int64(dcrutil.MaxAmount)
	if len(decoded.Outputs) != len(tx.TxOut) {
		return nil, fmt.Errorf("decoded output count (%d) does not match transaction (%d)", len(decoded.Outputs), len(tx.TxOut))
	}

	var inputsTotal, outputsTotal int64
	feeKnown := len(tx.TxIn) > 0 && len(decoded.Inputs) == len(tx.TxIn)
	inputOverflow := false
	inputAccounts := make(map[uint32]bool)
	for i, txIn := range tx.TxIn {
		wireAmt := txIn.ValueIn
		if i < len(decoded.Inputs) && decoded.Inputs[i].AmountIn != wireAmt {
			feeKnown = false
		}
		if rpc.WalletGrpcClient != nil {
			_, inAddr, verifiedAmt, _, perr := prevoutInfo(ctx, txIn.PreviousOutPoint.Hash, txIn.PreviousOutPoint.Index)
			if perr != nil || verifiedAmt <= 0 || verifiedAmt > maxAtoms {
				feeKnown = false
			} else {
				if inAddr != "" {
					if va, verr := ValidateAddress(ctx, inAddr); verr == nil && va.IsMine {
						inputAccounts[va.AccountNumber] = true
					}
				}
				if wireAmt != verifiedAmt {
					feeKnown = false
				}
				if !inputOverflow && inputsTotal <= maxAtoms-verifiedAmt {
					inputsTotal += verifiedAmt
				} else {
					inputOverflow = true
					feeKnown = false
				}
				continue
			}
		} else {
			feeKnown = false
		}
		if wireAmt <= 0 || wireAmt > maxAtoms || inputOverflow || inputsTotal > maxAtoms-wireAmt {
			inputOverflow = true
			feeKnown = false
		} else {
			inputsTotal += wireAmt
		}
	}
	if inputOverflow {
		inputsTotal = 0
	}

	outputs := make([]types.SignedTxPreviewOutput, 0, len(decoded.Outputs))
	for i, out := range decoded.Outputs {
		if out.Value < 0 || out.Value > maxAtoms || tx.TxOut[i].Value != out.Value {
			return nil, fmt.Errorf("output %d amount %d out of range", i, out.Value)
		}
		if outputsTotal > maxAtoms-out.Value {
			return nil, fmt.Errorf("total output amount exceeds maximum Decred supply")
		}
		outputsTotal += out.Value
		addrs := append([]string(nil), out.Addresses...)
		addr := ""
		mine := false
		isChange := false
		if len(addrs) == 1 && addrs[0] != "" {
			addr = addrs[0]
			if v, verr := ValidateAddress(ctx, addr); verr == nil {
				mine = v.IsMine
				const importedSingleKeyAcct = uint32(1<<31 - 1)
				isChange = v.IsMine && !v.IsScript && v.IsInternal &&
					v.AccountNumber != importedSingleKeyAcct &&
					(len(inputAccounts) == 0 || inputAccounts[v.AccountNumber])
			}
		}
		outputs = append(outputs, types.SignedTxPreviewOutput{
			Index:       out.Index,
			Address:     addr,
			Addresses:   addrs,
			AmountAtoms: out.Value,
			ScriptClass: out.ScriptClass.String(),
			IsMine:      mine,
			IsChange:    isChange,
		})
	}

	var fee int64
	if feeKnown {
		fee = inputsTotal - outputsTotal
		if fee < 0 {
			feeKnown = false
			fee = 0
		}
	}

	return &types.SignedTxPreview{
		Txid:              tx.TxHash().String(),
		SizeBytes:         len(txBytes),
		InputsTotalAtoms:  inputsTotal,
		OutputsTotalAtoms: outputsTotal,
		FeeAtoms:          fee,
		FeeKnown:          feeKnown,
		RequestChecked:    len(request) > 0,
		Outputs:           outputs,
		TxHex:             hex.EncodeToString(txBytes),
	}, nil
}

// BroadcastSignedTransaction publishes an already-signed transaction through
// dcrwallet. PublishTransaction records the tx in the wallet's unmined set (so a
// watch-only wallet immediately tracks the spend and its change) and relays it via
// the wallet's network backend. It uses no private keys.
func BroadcastSignedTransaction(ctx context.Context, signedTxBytes []byte) (string, error) {
	if rpc.WalletGrpcClient == nil {
		return "", fmt.Errorf("wallet gRPC client not initialized")
	}
	resp, err := rpc.WalletGrpcClient.PublishTransaction(ctx, &pb.PublishTransactionRequest{
		SignedTransaction: signedTxBytes,
	})
	if err != nil {
		return "", err
	}
	if h, herr := chainhash.NewHash(resp.TransactionHash); herr == nil {
		return h.String(), nil
	}
	return hex.EncodeToString(resp.TransactionHash), nil
}
