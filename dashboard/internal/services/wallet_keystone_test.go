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

	"dcrpulse/internal/rpc"
	"dcrpulse/internal/types"

	pb "decred.org/dcrwallet/v5/rpc/walletrpc"
	"github.com/decred/dcrd/chaincfg/v3"
	"github.com/decred/dcrd/wire"
	fxcbor "github.com/fxamacker/cbor/v2"
	"github.com/karamble/dcrairgap"
	"github.com/karamble/dcrairgap/ur"
)

// The simulator's Keystone signed this message with address 0/0 of account 0.
const (
	keystoneFp      = "34038f53"
	keystoneAddr    = "DsWFQxDjiMVEanqnZgsg4P4KSbEQ7qSfXM8"
	keystoneMessage = "dcrpulse keystone check"
)

// withSigningDevice makes d the device of the wallet under test.
func withSigningDevice(t *testing.T, d dcrairgap.Device) {
	t.Helper()
	prev := walletSigningDevice
	walletSigningDevice = func(context.Context) dcrairgap.Device { return d }
	t.Cleanup(func() { walletSigningDevice = prev })
}

// unwrapKeystone returns the bytes a Keystone code carries under key 1.
func unwrapKeystone(t *testing.T, parts []string, wantType string) []byte {
	t.Helper()
	urType, payload, err := ur.Decode(parts...)
	if err != nil || urType != wantType {
		t.Fatalf("code is %q: %v", urType, err)
	}
	var m map[uint64][]byte
	if err := fxcbor.Unmarshal(payload, &m); err != nil || len(m) != 1 || len(m[1]) == 0 {
		t.Fatalf("payload is not one byte string under key 1: %v", err)
	}
	return m[1]
}

func TestParseAccountExportFromKeystone(t *testing.T) {
	code := airgapFixture(t, "keystone-accounts.ur")
	entries, device, err := parseAccountExport(code, chaincfg.MainNetParams())
	if err != nil {
		t.Fatal(err)
	}
	if device != dcrairgap.DeviceKeystone {
		t.Errorf("device %v", device)
	}
	if len(entries) != 5 {
		t.Fatalf("%d mainnet accounts, want 5", len(entries))
	}
	for i, e := range entries {
		if e.Account != uint32(i) || !strings.HasPrefix(e.Dpub, "dpub") || e.Device != "Keystone 3 Pro" {
			t.Errorf("entry %d: %+v", i, e)
		}
	}
	if entries[0].Fp != keystoneFp {
		t.Errorf("account 0 fingerprint %s", entries[0].Fp)
	}

	entries, _, err = parseAccountExport(code, chaincfg.TestNet3Params())
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 5 || !strings.HasPrefix(entries[0].Dpub, "tpub") {
		t.Errorf("testnet wallet: %d accounts, first %.4s", len(entries), entries[0].Dpub)
	}
	if _, _, err := parseAccountExport(code, chaincfg.SimNetParams()); err == nil {
		t.Error("a simnet wallet took accounts of the code")
	}

	for _, name := range []string{"account.dcracct", "account.ur"} {
		if _, device, err := parseAccountExport(airgapFixture(t, name), chaincfg.MainNetParams()); err != nil || device != dcrairgap.DevicePassport {
			t.Errorf("%s: device %v, %v", name, device, err)
		}
	}
	if _, device, err := parseAccountExport([]byte(deviceDpub), chaincfg.MainNetParams()); err != nil || device != 0 {
		t.Errorf("bare key: device %v, %v", device, err)
	}
}

func TestStoredSigningDeviceDefaultsToThePassport(t *testing.T) {
	for name, want := range map[string]dcrairgap.Device{
		"":         dcrairgap.DevicePassport,
		"ledger":   dcrairgap.DevicePassport,
		"passport": dcrairgap.DevicePassport,
		"keystone": dcrairgap.DeviceKeystone,
	} {
		if got := signingDeviceOf(name); got != want {
			t.Errorf("%q: %v, want %v", name, got, want)
		}
	}
}

func TestBuildMessageSignRequestForKeystone(t *testing.T) {
	usePairedWallet(t)
	withSigningDevice(t, dcrairgap.DeviceKeystone)
	out, err := BuildMessageSignRequest(context.Background(), deviceMessageAddr, deviceMessage)
	if err != nil {
		t.Fatal(err)
	}
	if out.Device != "keystone" || out.RequestB64 != "" || out.FileName != "" {
		t.Errorf("device %q, file %q, %d file bytes", out.Device, out.FileName, len(out.RequestB64))
	}
	var fields []any
	if err := fxcbor.Unmarshal(unwrapKeystone(t, out.RequestParts, dcrairgap.URSignMessage), &fields); err != nil || len(fields) != 7 {
		t.Fatalf("%d fields: %v", len(fields), err)
	}
	// Version, mainnet, account 0, branch 0, index 3, then the message bytes.
	for i, want := range []uint64{1, 0, 0, 0, 3} {
		if fields[i] != want {
			t.Errorf("field %d is %v, want %d", i, fields[i], want)
		}
	}
	if got, ok := fields[5].([]byte); !ok || string(got) != deviceMessage {
		t.Errorf("message field %v", fields[5])
	}

	ctx := context.Background()
	if _, err := BuildMessageSignRequest(ctx, deviceMessageAddr, strings.Repeat("m", 2048)); err != nil {
		t.Errorf("message at the Keystone's limit: %v", err)
	}
	if _, err := BuildMessageSignRequest(ctx, deviceMessageAddr, strings.Repeat("m", 2049)); !errors.Is(err, ErrMessageNotSignable) {
		t.Errorf("message above the Keystone's limit: %v", err)
	}
	withSigningDevice(t, dcrairgap.DevicePassport)
	out, err = BuildMessageSignRequest(ctx, deviceMessageAddr, strings.Repeat("m", 2049))
	if err != nil || out.Device != "passport" || out.RequestB64 == "" || out.FileName == "" {
		t.Errorf("the Passport request lost its file: %v", err)
	}
}

func TestReadMessageSignatureFromKeystone(t *testing.T) {
	code := airgapFixture(t, "keystone-signature.ur")
	sig, err := readMessageSignature(code, keystoneAddr, keystoneMessage, "mainnet")
	if err != nil {
		t.Fatal(err)
	}
	if sig.Address != keystoneAddr || sig.Signature == "" || sig.AccountFp != "" {
		t.Errorf("signature %+v", sig)
	}
	for name, tc := range map[string][3]string{
		"another address": {deviceMessageAddr, keystoneMessage, "mainnet"},
		"another message": {keystoneAddr, keystoneMessage + ".", "mainnet"},
		"another network": {keystoneAddr, keystoneMessage, "testnet3"},
	} {
		if _, err := readMessageSignature(code, tc[0], tc[1], tc[2]); !errors.Is(err, ErrMessageSignatureRefused) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestParseSignedTransactionFromKeystone(t *testing.T) {
	txBytes, tx, err := ParseSignedTransaction(airgapFixture(t, "keystone-signed.ur"))
	if err != nil {
		t.Fatal(err)
	}
	req, err := dcrairgap.DecodeSignRequest(airgapFixture(t, "keystone-request.dcrtx"))
	if err != nil {
		t.Fatal(err)
	}
	if err := req.VerifySignatures(tx); err != nil {
		t.Errorf("the transaction read is not the one the device signed: %v", err)
	}
	var back wire.MsgTx
	if err := back.Deserialize(bytes.NewReader(txBytes)); err != nil || back.TxHash() != tx.TxHash() {
		t.Errorf("bytes and transaction differ: %v", err)
	}
}

func TestBuildSignRequestForKeystone(t *testing.T) {
	origW, origD := rpc.WalletGrpcClient, rpc.DecodeMessageClient
	t.Cleanup(func() {
		rpc.WalletGrpcClient = origW
		rpc.DecodeMessageClient = origD
	})
	funding, prevTx := offlineFunding(t, 100_000_000)
	prevHash := funding.TxHash()
	build := func(coins int) (*types.SignRequestExport, error) {
		tx := wire.NewMsgTx()
		for range coins {
			tx.AddTxIn(wire.NewTxIn(wire.NewOutPoint(&prevHash, 0, wire.TxTreeRegular), 100_000_000, nil))
		}
		tx.AddTxOut(wire.NewTxOut(99_990_000, []byte{0x76, 0xa9, 0x01}))
		raw, err := tx.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		rpc.WalletGrpcClient = &fakeOfflineWallet{
			cResp:  &pb.ConstructTransactionResponse{UnsignedTransaction: raw, ChangeIndex: -1},
			prevTx: prevTx,
			validate: map[string]*pb.ValidateAddressResponse{
				"DsIn0": {IsValid: true, IsMine: true, AccountNumber: 0, Index: 1},
			},
		}
		rpc.DecodeMessageClient = &fakeDecodeClient{
			decoded: &pb.DecodedTransaction{Outputs: []*pb.DecodedTransaction_Output{{Value: 99_990_000, Addresses: []string{"DsExt"}}}},
		}
		return buildSignRequest(context.Background(), chaincfg.MainNetParams(), 0, []types.TxRecipient{{Address: "DsExt", AmountAtoms: 99_990_000}}, false)
	}

	withSigningDevice(t, dcrairgap.DeviceKeystone)
	res, err := build(1)
	if err != nil {
		t.Fatal(err)
	}
	if res.Device != "keystone" {
		t.Errorf("device %q", res.Device)
	}
	inner := unwrapKeystone(t, res.SignRequestParts, dcrairgap.URSignRequest)
	req, err := dcrairgap.DecodeSignRequest(inner)
	if err != nil || len(req.Inputs) != 1 || req.Inputs[0].PrevHash != prevHash {
		t.Fatalf("the code does not carry the request: %v", err)
	}
	// The request a signed transaction is checked against is the one sent.
	if bare, _ := base64.StdEncoding.DecodeString(res.SignRequestB64); !bytes.Equal(bare, inner) {
		t.Error("the request kept for the check differs from the one in the code")
	}
	if _, err := build(33); !errors.Is(err, ErrSignRequestRefused) || !strings.Contains(err.Error(), "takes 33 coins") {
		t.Errorf("33 coins for the Keystone: %v", err)
	}

	withSigningDevice(t, dcrairgap.DevicePassport)
	res, err = build(1)
	if err != nil || res.Device != "passport" || res.SignRequestB64 == "" {
		t.Fatalf("the Passport request lost its file: %v", err)
	}
	urType, payload, err := ur.Decode(res.SignRequestParts...)
	if err != nil || urType != dcrairgap.URSignRequest {
		t.Fatal(err)
	}
	if _, err := dcrairgap.DecodeSignRequest(payload); err != nil {
		t.Errorf("the Passport code is not the bare request: %v", err)
	}
}

func TestDeviceBalanceIsRefusedForKeystone(t *testing.T) {
	withSigningDevice(t, dcrairgap.DeviceKeystone)
	if _, err := BuildDeviceBalance(context.Background()); !errors.Is(err, ErrDeviceShowsNoBalance) {
		t.Fatalf("balance for the Keystone: %v", err)
	}
}

func TestCheckExportDeviceNamesBothDevices(t *testing.T) {
	if got := deviceLabel(dcrairgap.DevicePassport) + "/" + deviceLabel(dcrairgap.DeviceKeystone); got != "Passport Prime/Keystone" {
		t.Errorf("labels %q", got)
	}
}
