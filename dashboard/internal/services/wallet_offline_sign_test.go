// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"reflect"
	"strings"
	"testing"

	pb "decred.org/dcrwallet/v5/rpc/walletrpc"
	"github.com/decred/dcrd/chaincfg/chainhash"
	"github.com/decred/dcrd/chaincfg/v3"
	"github.com/decred/dcrd/dcrutil/v4"
	"github.com/decred/dcrd/wire"
	"google.golang.org/grpc"

	"github.com/karamble/dcrairgap"
	"github.com/karamble/dcrairgap/ur"

	"dcrpulse/internal/rpc"
	"dcrpulse/internal/types"
)

type fakeOfflineWallet struct {
	pb.WalletServiceClient
	cResp    *pb.ConstructTransactionResponse
	prevTx   *pb.GetTransactionResponse
	validate map[string]*pb.ValidateAddressResponse
}

func (f *fakeOfflineWallet) Accounts(_ context.Context, _ *pb.AccountsRequest, _ ...grpc.CallOption) (*pb.AccountsResponse, error) {
	return &pb.AccountsResponse{}, nil
}

func (f *fakeOfflineWallet) ConstructTransaction(_ context.Context, _ *pb.ConstructTransactionRequest, _ ...grpc.CallOption) (*pb.ConstructTransactionResponse, error) {
	return f.cResp, nil
}

func (f *fakeOfflineWallet) GetAccountExtendedPubKey(_ context.Context, _ *pb.GetAccountExtendedPubKeyRequest, _ ...grpc.CallOption) (*pb.GetAccountExtendedPubKeyResponse, error) {
	return nil, errors.New("no xpub in test")
}

func (f *fakeOfflineWallet) GetTransaction(_ context.Context, _ *pb.GetTransactionRequest, _ ...grpc.CallOption) (*pb.GetTransactionResponse, error) {
	return f.prevTx, nil
}

func (f *fakeOfflineWallet) ValidateAddress(_ context.Context, in *pb.ValidateAddressRequest, _ ...grpc.CallOption) (*pb.ValidateAddressResponse, error) {
	if r, ok := f.validate[in.Address]; ok {
		return r, nil
	}
	return &pb.ValidateAddressResponse{IsValid: true, IsMine: false}, nil
}

type fakeDecodeClient struct {
	pb.DecodeMessageServiceClient
	decoded *pb.DecodedTransaction
}

func (f *fakeDecodeClient) DecodeRawTransaction(_ context.Context, _ *pb.DecodeRawTransactionRequest, _ ...grpc.CallOption) (*pb.DecodeRawTransactionResponse, error) {
	return &pb.DecodeRawTransactionResponse{Transaction: f.decoded}, nil
}

// offlineFunding returns a transaction paying amount to a P2PKH script at
// output 0, as the wallet reports it for a coin it owns.
func offlineFunding(t *testing.T, amount int64) (*wire.MsgTx, *pb.GetTransactionResponse) {
	t.Helper()
	script := append([]byte{0x76, 0xa9, 0x14}, bytes.Repeat([]byte{0x07}, 20)...)
	script = append(script, 0x88, 0xac)
	funding := wire.NewMsgTx()
	funding.AddTxIn(wire.NewTxIn(wire.NewOutPoint(&chainhash.Hash{0xaa, 0xbb}, 0, 0), amount+1000, []byte{0x51}))
	funding.AddTxOut(wire.NewTxOut(amount, script))
	raw, err := funding.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	return funding, &pb.GetTransactionResponse{
		Transaction: &pb.TransactionDetails{
			Transaction: raw,
			Credits: []*pb.TransactionDetails_Output{{
				Index: 0, Amount: amount, Address: "DsIn0", OutputScript: script,
			}},
		},
	}
}

func TestBuildSignRequestIsChangeRules(t *testing.T) {
	funding, prevTx := offlineFunding(t, 1_000_000)
	prevHash := funding.TxHash()

	makeTx := func(outValues ...int64) []byte {
		tx := wire.NewMsgTx()
		tx.AddTxIn(wire.NewTxIn(wire.NewOutPoint(&prevHash, 0, 0), 1_000_000, nil))
		for _, v := range outValues {
			tx.AddTxOut(wire.NewTxOut(v, []byte{0x76, 0xa9, 0x01}))
		}
		b, err := tx.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		return b
	}

	cases := []struct {
		name        string
		sendAll     bool
		changeIndex int32
		outVals     []int64
		outAddrs    [][]string
		validate    map[string]*pb.ValidateAddressResponse
		wantChange  int64
		wantPath    *dcrairgap.Path
	}{
		{
			name:        "true internal change on sourceAccount",
			sendAll:     false,
			changeIndex: 1,
			outVals:     []int64{400_000, 590_000},
			outAddrs:    [][]string{{"DsExt"}, {"DsChange0"}},
			validate: map[string]*pb.ValidateAddressResponse{
				"DsIn0":     {IsValid: true, IsMine: true, AccountNumber: 0, IsInternal: false, Index: 1},
				"DsExt":     {IsValid: true, IsMine: false},
				"DsChange0": {IsValid: true, IsMine: true, AccountNumber: 0, IsInternal: true, IsScript: false, Index: 7},
			},
			wantChange: 590_000,
			wantPath:   &dcrairgap.Path{Branch: 1, Index: 7},
		},
		{
			name:        "send to another own account is never hidden as change",
			sendAll:     false,
			changeIndex: 1,
			outVals:     []int64{400_000, 590_000},
			outAddrs:    [][]string{{"DsOtherAcct"}, {"DsChange0"}},
			validate: map[string]*pb.ValidateAddressResponse{
				"DsIn0":       {IsValid: true, IsMine: true, AccountNumber: 0, Index: 1},
				"DsOtherAcct": {IsValid: true, IsMine: true, AccountNumber: 1, IsInternal: false},
				"DsChange0":   {IsValid: true, IsMine: true, AccountNumber: 0, IsInternal: true, Index: 2},
			},
			wantChange: 590_000,
			wantPath:   &dcrairgap.Path{Branch: 1, Index: 2},
		},
		{
			name:        "changeIndex pointing to different account fails safe to isChange=false",
			sendAll:     false,
			changeIndex: 1,
			outVals:     []int64{400_000, 590_000},
			outAddrs:    [][]string{{"DsExt"}, {"DsOtherAcctInt"}},
			validate: map[string]*pb.ValidateAddressResponse{
				"DsIn0":          {IsValid: true, IsMine: true, AccountNumber: 0, Index: 1},
				"DsExt":          {IsValid: true, IsMine: false},
				"DsOtherAcctInt": {IsValid: true, IsMine: true, AccountNumber: 1, IsInternal: true},
			},
			wantChange: 0,
		},
		{
			name:        "imported P2SH script output is never hidden as change",
			sendAll:     false,
			changeIndex: 0,
			outVals:     []int64{990_000},
			outAddrs:    [][]string{{"DcMsigP2SH"}},
			validate: map[string]*pb.ValidateAddressResponse{
				"DsIn0":      {IsValid: true, IsMine: true, AccountNumber: 0, Index: 1},
				"DcMsigP2SH": {IsValid: true, IsMine: true, IsScript: true, AccountNumber: 0, IsInternal: true},
			},
			wantChange: 0,
		},
		{
			name:        "sendAll to own address is never hidden as change",
			sendAll:     true,
			changeIndex: 0,
			outVals:     []int64{990_000},
			outAddrs:    [][]string{{"DsOwnRecv"}},
			validate: map[string]*pb.ValidateAddressResponse{
				"DsIn0":     {IsValid: true, IsMine: true, AccountNumber: 0, Index: 1},
				"DsOwnRecv": {IsValid: true, IsMine: true, AccountNumber: 0, IsInternal: true},
			},
			wantChange: 0,
		},
		{
			name:        "multi-address output fails safe to isChange=false",
			sendAll:     false,
			changeIndex: 0,
			outVals:     []int64{990_000},
			outAddrs:    [][]string{{"DsChange0", "DsOther"}},
			validate: map[string]*pb.ValidateAddressResponse{
				"DsIn0":     {IsValid: true, IsMine: true, AccountNumber: 0, Index: 1},
				"DsChange0": {IsValid: true, IsMine: true, AccountNumber: 0, IsInternal: true},
			},
			wantChange: 0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			origW, origD := rpc.WalletGrpcClient, rpc.DecodeMessageClient
			t.Cleanup(func() {
				rpc.WalletGrpcClient = origW
				rpc.DecodeMessageClient = origD
			})
			decOuts := make([]*pb.DecodedTransaction_Output, len(tc.outVals))
			for i, v := range tc.outVals {
				decOuts[i] = &pb.DecodedTransaction_Output{Value: v, Addresses: tc.outAddrs[i]}
			}
			rpc.WalletGrpcClient = &fakeOfflineWallet{
				cResp: &pb.ConstructTransactionResponse{
					UnsignedTransaction: makeTx(tc.outVals...),
					ChangeIndex:         tc.changeIndex,
				},
				prevTx:   prevTx,
				validate: tc.validate,
			}
			rpc.DecodeMessageClient = &fakeDecodeClient{
				decoded: &pb.DecodedTransaction{Outputs: decOuts},
			}
			res, err := buildSignRequest(context.Background(), chaincfg.MainNetParams(), 0,
				[]types.TxRecipient{{Address: tc.outAddrs[0][0], AmountAtoms: tc.outVals[0]}},
				tc.sendAll)
			if err != nil {
				t.Fatalf("BuildSignRequest: %v", err)
			}
			if res.ChangeAtoms != tc.wantChange {
				t.Fatalf("ChangeAtoms = %d, want %d (TotalDebitedAtoms = %d)",
					res.ChangeAtoms, tc.wantChange, res.TotalDebitedAtoms)
			}
			if res.TotalDebitedAtoms != 1_000_000-tc.wantChange {
				t.Fatalf("TotalDebitedAtoms = %d, want %d", res.TotalDebitedAtoms, 1_000_000-tc.wantChange)
			}
			encoded, err := base64.StdEncoding.DecodeString(res.SignRequestB64)
			if err != nil {
				t.Fatalf("decode SignRequestB64: %v", err)
			}
			req, err := dcrairgap.DecodeSignRequest(encoded)
			if err != nil {
				t.Fatalf("decode sign request: %v", err)
			}
			// Only the change output carries a path; every other output is
			// shown on the device as a recipient.
			for i, out := range req.Outputs {
				want := (*dcrairgap.Path)(nil)
				if tc.wantPath != nil && int32(i) == tc.changeIndex {
					want = tc.wantPath
				}
				if !reflect.DeepEqual(out.Change, want) {
					t.Fatalf("output %d path = %+v, want %+v", i, out.Change, want)
				}
			}
			in := req.Inputs[0]
			wantPrefix, _ := funding.BytesPrefix()
			if in.PrevHash != prevHash || in.ValueIn != 1_000_000 || in.Branch != 0 || in.Index != 1 ||
				!bytes.Equal(in.PrevTxPrefix, wantPrefix) {
				t.Fatalf("input = %+v", in)
			}
			if _, payload, err := ur.Decode(res.SignRequestParts...); err != nil || !bytes.Equal(payload, encoded) {
				t.Fatalf("parts do not carry the request: %v", err)
			}
		})
	}
}

// A coin from the stake tree and a fee out of proportion are refused by the
// device, so no request is built for them.
func TestBuildSignRequestRefusesWhatTheDeviceRefuses(t *testing.T) {
	origW, origD := rpc.WalletGrpcClient, rpc.DecodeMessageClient
	t.Cleanup(func() {
		rpc.WalletGrpcClient = origW
		rpc.DecodeMessageClient = origD
	})
	funding, prevTx := offlineFunding(t, 100_000_000)
	prevHash := funding.TxHash()
	build := func(tree int8, outValue int64) error {
		tx := wire.NewMsgTx()
		tx.AddTxIn(wire.NewTxIn(wire.NewOutPoint(&prevHash, 0, tree), 100_000_000, nil))
		tx.AddTxOut(wire.NewTxOut(outValue, []byte{0x76, 0xa9, 0x01}))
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
			decoded: &pb.DecodedTransaction{Outputs: []*pb.DecodedTransaction_Output{{Value: outValue, Addresses: []string{"DsExt"}}}},
		}
		_, err = buildSignRequest(context.Background(), chaincfg.MainNetParams(), 0, []types.TxRecipient{{Address: "DsExt", AmountAtoms: outValue}}, false)
		return err
	}
	if err := build(wire.TxTreeRegular, 99_990_000); err != nil {
		t.Fatalf("an ordinary spend was refused: %v", err)
	}
	if err := build(wire.TxTreeStake, 99_990_000); !errors.Is(err, ErrSignRequestRefused) {
		t.Fatalf("stake-tree coin: %v", err)
	}
	if err := build(wire.TxTreeRegular, 90_000_000); !errors.Is(err, ErrSignRequestRefused) {
		t.Fatalf("10%% fee: %v", err)
	}
}

// The request names the wallet's network, and a transaction of more coins
// than the device signs is refused before anything is fetched for it.
func TestBuildSignRequestNamesNetworkAndLimitsCoins(t *testing.T) {
	origW, origD := rpc.WalletGrpcClient, rpc.DecodeMessageClient
	t.Cleanup(func() {
		rpc.WalletGrpcClient = origW
		rpc.DecodeMessageClient = origD
	})
	funding, prevTx := offlineFunding(t, 100_000_000)
	prevHash := funding.TxHash()
	build := func(params *chaincfg.Params, coins int) (*types.SignRequestExport, error) {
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
		return buildSignRequest(context.Background(), params, 0, []types.TxRecipient{{Address: "DsExt", AmountAtoms: 99_990_000}}, false)
	}
	for want, params := range map[dcrairgap.WireNetwork]*chaincfg.Params{
		dcrairgap.WireMainnet:  chaincfg.MainNetParams(),
		dcrairgap.WireTestnet3: chaincfg.TestNet3Params(),
	} {
		res, err := build(params, 1)
		if err != nil {
			t.Fatalf("%s: %v", params.Name, err)
		}
		encoded, _ := base64.StdEncoding.DecodeString(res.SignRequestB64)
		req, err := dcrairgap.DecodeSignRequest(encoded)
		if err != nil || req.Network == nil || *req.Network != want {
			t.Fatalf("%s: request names network %v (%v)", params.Name, req.Network, err)
		}
	}
	if _, err := build(chaincfg.SimNetParams(), 1); !errors.Is(err, ErrSignRequestRefused) {
		t.Fatalf("simnet: %v", err)
	}

	_, err := build(chaincfg.MainNetParams(), dcrairgap.DeviceMaxInputs+1)
	if !errors.Is(err, ErrSignRequestRefused) || !strings.Contains(err.Error(), "takes 65 coins") {
		t.Fatalf("65 coins: %v", err)
	}
	// 64 coins pass the count; this transaction is then refused for spending
	// one coin 64 times.
	_, err = build(chaincfg.MainNetParams(), dcrairgap.DeviceMaxInputs)
	if !errors.Is(err, ErrSignRequestRefused) || strings.Contains(err.Error(), "coins of the account") {
		t.Fatalf("64 coins: %v", err)
	}
}

func TestPreviewSignedTransactionRejectsOverflowAndForgedValueIn(t *testing.T) {
	origW, origD := rpc.WalletGrpcClient, rpc.DecodeMessageClient
	t.Cleanup(func() {
		rpc.WalletGrpcClient = origW
		rpc.DecodeMessageClient = origD
	})

	prevHash := chainhash.Hash{0x11, 0x22, 0x33}
	serializeTx := func(t *testing.T, inVals []int64, outVals []int64) []byte {
		t.Helper()
		tx := wire.NewMsgTx()
		for i, v := range inVals {
			h := prevHash
			h[31] = byte(i)
			tx.AddTxIn(wire.NewTxIn(wire.NewOutPoint(&h, 0, 0), v, []byte{0x51}))
		}
		for _, v := range outVals {
			tx.AddTxOut(wire.NewTxOut(v, []byte{0x76, 0xa9, 0x01}))
		}
		b, err := tx.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		return b
	}

	t.Run("int64 wraparound across witness ValueIn fields cannot spoof FeeKnown", func(t *testing.T) {
		inVals := []int64{
			6_148_914_691_236_517_300,
			6_148_914_691_236_517_300,
			6_148_914_691_236_617_116, // wraps mod 2^64 to +100_100
		}
		raw := serializeTx(t, inVals, []int64{100_000})
		rpc.WalletGrpcClient = nil
		rpc.DecodeMessageClient = &fakeDecodeClient{
			decoded: &pb.DecodedTransaction{
				Inputs: []*pb.DecodedTransaction_Input{
					{AmountIn: inVals[0]},
					{AmountIn: inVals[1]},
					{AmountIn: inVals[2]},
				},
				Outputs: []*pb.DecodedTransaction_Output{
					{Index: 0, Value: 100_000, Addresses: []string{"DsDest"}},
				},
			},
		}
		preview, err := PreviewSignedTransaction(context.Background(), raw, nil)
		if err != nil {
			t.Fatalf("PreviewSignedTransaction: %v", err)
		}
		if preview.FeeKnown {
			t.Fatalf("wrapped int64 inputs reported FeeKnown=true with InputsTotalAtoms=%d FeeAtoms=%d",
				preview.InputsTotalAtoms, preview.FeeAtoms)
		}
	})

	t.Run("forged witness ValueIn disagreeing with wallet prevout clears FeeKnown", func(t *testing.T) {
		h0 := prevHash
		h0[31] = 0
		tx := wire.NewMsgTx()
		tx.AddTxIn(wire.NewTxIn(wire.NewOutPoint(&h0, 0, 0), 100_500, []byte{0x51}))
		tx.AddTxOut(wire.NewTxOut(100_000, []byte{0x76, 0xa9, 0x01}))
		raw, err := tx.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		rpc.WalletGrpcClient = &fakeOfflineWallet{
			prevTx: &pb.GetTransactionResponse{
				Transaction: &pb.TransactionDetails{
					Credits: []*pb.TransactionDetails_Output{{
						Index: 0, Amount: 500_000_000, Address: "DsIn0", OutputScript: []byte{0x76, 0xa9, 0x01},
					}},
				},
			},
		}
		rpc.DecodeMessageClient = &fakeDecodeClient{
			decoded: &pb.DecodedTransaction{
				Inputs:  []*pb.DecodedTransaction_Input{{AmountIn: 100_500}},
				Outputs: []*pb.DecodedTransaction_Output{{Index: 0, Value: 100_000, Addresses: []string{"DsDest"}}},
			},
		}
		preview, err := PreviewSignedTransaction(context.Background(), raw, nil)
		if err != nil {
			t.Fatalf("PreviewSignedTransaction: %v", err)
		}
		if preview.FeeKnown || preview.InputsTotalAtoms != 500_000_000 {
			t.Fatalf("forged ValueIn accepted: FeeKnown=%v InputsTotalAtoms=%d FeeAtoms=%d",
				preview.FeeKnown, preview.InputsTotalAtoms, preview.FeeAtoms)
		}
	})

	t.Run("out-of-range output values are rejected", func(t *testing.T) {
		for _, badOut := range []int64{-1, int64(dcrutil.MaxAmount) + 1} {
			raw := serializeTx(t, []int64{100_000}, []int64{badOut})
			rpc.WalletGrpcClient = nil
			rpc.DecodeMessageClient = &fakeDecodeClient{
				decoded: &pb.DecodedTransaction{
					Inputs:  []*pb.DecodedTransaction_Input{{AmountIn: 100_000}},
					Outputs: []*pb.DecodedTransaction_Output{{Index: 0, Value: badOut}},
				},
			}
			if _, err := PreviewSignedTransaction(context.Background(), raw, nil); err == nil {
				t.Fatalf("PreviewSignedTransaction accepted out-of-range output value %d", badOut)
			}
		}
	})

	t.Run("wallet-verified prevout matching ValueIn preserves FeeKnown", func(t *testing.T) {
		raw := serializeTx(t, []int64{1_000_000}, []int64{990_000})
		rpc.WalletGrpcClient = &fakeOfflineWallet{
			prevTx: &pb.GetTransactionResponse{
				Transaction: &pb.TransactionDetails{
					Credits: []*pb.TransactionDetails_Output{{
						Index: 0, Amount: 1_000_000, Address: "DsIn0", OutputScript: []byte{0x76, 0xa9, 0x01},
					}},
				},
			},
		}
		rpc.DecodeMessageClient = &fakeDecodeClient{
			decoded: &pb.DecodedTransaction{
				Inputs:  []*pb.DecodedTransaction_Input{{AmountIn: 1_000_000}},
				Outputs: []*pb.DecodedTransaction_Output{{Index: 0, Value: 990_000, Addresses: []string{"DsDest"}}},
			},
		}
		preview, err := PreviewSignedTransaction(context.Background(), raw, nil)
		if err != nil {
			t.Fatalf("PreviewSignedTransaction: %v", err)
		}
		if !preview.FeeKnown || preview.FeeAtoms != 10_000 || preview.InputsTotalAtoms != 1_000_000 {
			t.Fatalf("valid preview = %+v, want FeeKnown=true FeeAtoms=10000", preview)
		}
	})

	t.Run("change classification rejects multi-address, script, external, and uninvolved-account outputs", func(t *testing.T) {
		raw := serializeTx(t, []int64{1_000_000}, []int64{200_000, 200_000, 200_000, 200_000, 190_000})
		rpc.WalletGrpcClient = &fakeOfflineWallet{
			prevTx: &pb.GetTransactionResponse{
				Transaction: &pb.TransactionDetails{
					Credits: []*pb.TransactionDetails_Output{{
						Index: 0, Amount: 1_000_000, Address: "DsIn0", OutputScript: []byte{0x76, 0xa9, 0x01},
					}},
				},
			},
			validate: map[string]*pb.ValidateAddressResponse{
				"DsIn0":        {IsValid: true, IsMine: true, AccountNumber: 0},
				"DsMineInt0":   {IsValid: true, IsMine: true, AccountNumber: 0, IsInternal: true, IsScript: false},
				"DsMineExt0":   {IsValid: true, IsMine: true, AccountNumber: 0, IsInternal: false, IsScript: false},
				"DcMineScript": {IsValid: true, IsMine: true, AccountNumber: 0, IsInternal: true, IsScript: true},
				"DsOtherInt1":  {IsValid: true, IsMine: true, AccountNumber: 1, IsInternal: true, IsScript: false},
			},
		}
		rpc.DecodeMessageClient = &fakeDecodeClient{
			decoded: &pb.DecodedTransaction{
				Inputs: []*pb.DecodedTransaction_Input{{AmountIn: 1_000_000}},
				Outputs: []*pb.DecodedTransaction_Output{
					{Index: 0, Value: 200_000, Addresses: []string{"DsMineInt0", "DsAttacker"}},
					{Index: 1, Value: 200_000, Addresses: []string{"DcMineScript"}},
					{Index: 2, Value: 200_000, Addresses: []string{"DsMineExt0"}},
					{Index: 3, Value: 200_000, Addresses: []string{"DsOtherInt1"}},
					{Index: 4, Value: 190_000, Addresses: []string{"DsMineInt0"}},
				},
			},
		}
		preview, err := PreviewSignedTransaction(context.Background(), raw, nil)
		if err != nil {
			t.Fatalf("PreviewSignedTransaction: %v", err)
		}
		if len(preview.Outputs[0].Addresses) != 2 || preview.Outputs[0].IsChange || preview.Outputs[0].IsMine {
			t.Fatalf("multi-address output classified as own/change: %+v", preview.Outputs[0])
		}
		for idx := 1; idx <= 3; idx++ {
			if preview.Outputs[idx].IsChange {
				t.Fatalf("output %d unexpectedly marked IsChange=true: %+v", idx, preview.Outputs[idx])
			}
		}
		if !preview.Outputs[4].IsChange {
			t.Fatalf("true internal source-account change output not marked IsChange=true: %+v", preview.Outputs[4])
		}
	})
}
