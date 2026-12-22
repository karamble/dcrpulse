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
	"github.com/decred/dcrd/chaincfg/chainhash"
	"github.com/decred/dcrd/chaincfg/v3"
	"github.com/decred/dcrd/dcrutil/v4"
	"github.com/decred/dcrd/hdkeychain/v3"
	"github.com/decred/dcrd/wire"
	"google.golang.org/grpc"

	"dcrpulse/internal/rpc"
	"dcrpulse/internal/types"
)

// testSignRequest is a fixed small request mirroring the shape the device's
// fp_compat fixtures exercise: one input, one output.
func testSignRequest() *signRequest {
	prevHash := make([]byte, 32)
	for i := range prevHash {
		prevHash[i] = byte(i)
	}
	return &signRequest{
		formatVersion: 1,
		txVersion:     1,
		account:       0,
		lockTime:      0,
		expiry:        0,
		inputs: []srInput{{
			prevHash:   prevHash,
			prevIndex:  0,
			tree:       0,
			sequence:   0xFFFFFFFF,
			valueIn:    100000,
			branch:     0,
			index:      3,
			prevScript: []byte{0x76, 0xA9, 0x14},
		}},
		outputs: []srOutput{{
			value:    94000,
			version:  0,
			pkScript: []byte{0x76, 0xA9},
			isChange: false,
		}},
	}
}

// The optional trailing account_fp follows the device's fp_compat fixture
// relationship exactly: without it the top-level array has 7 elements
// (header 0x87); with it the encoding is byte-identical except the header
// becomes 0x88 and a 4-integer CBOR array is appended.
func TestEncodeSignRequestAccountFp(t *testing.T) {
	without := encodeSignRequest(testSignRequest())
	if without[0] != 0x87 {
		t.Fatalf("header without fingerprint: %#x != 0x87", without[0])
	}

	withFp := testSignRequest()
	withFp.accountFp = []byte{1, 2, 3, 4}
	got := encodeSignRequest(withFp)
	if got[0] != 0x88 {
		t.Fatalf("header with fingerprint: %#x != 0x88", got[0])
	}
	if !bytes.Equal(got[1:len(without)], without[1:]) {
		t.Fatal("fingerprint variant altered the preceding elements")
	}
	tail := got[len(without):]
	want := []byte{0x84, 0x01, 0x02, 0x03, 0x04}
	if !bytes.Equal(tail, want) {
		t.Fatalf("fingerprint tail % x != % x", tail, want)
	}

	// Fingerprint bytes >= 24 take the 1+1 uint form; the tail is still a
	// 4-element array.
	withFp.accountFp = []byte{0x9C, 0x0D, 0x11, 0x39}
	got = encodeSignRequest(withFp)
	tail = got[len(without):]
	want = []byte{0x84, 0x18, 0x9C, 0x0D, 0x11, 0x18, 0x39}
	if !bytes.Equal(tail, want) {
		t.Fatalf("fingerprint tail % x != % x", tail, want)
	}
}

// The fingerprint is the account key's OWN hash160 snippet (Decred flavor
// via dcrutil.Hash160), not the parent fingerprint embedded in the dpub.
func TestAccountFingerprintDerivation(t *testing.T) {
	seed := make([]byte, 32)
	for i := range seed {
		seed[i] = byte(0x40 + i)
	}
	params := chaincfg.MainNetParams()
	master, err := hdkeychain.NewMaster(seed, params)
	if err != nil {
		t.Fatal(err)
	}
	acct, err := master.ChildBIP32Std(hdkeychain.HardenedKeyStart + 44)
	if err != nil {
		t.Fatal(err)
	}
	acct, err = acct.ChildBIP32Std(hdkeychain.HardenedKeyStart + 42)
	if err != nil {
		t.Fatal(err)
	}
	acct, err = acct.ChildBIP32Std(hdkeychain.HardenedKeyStart + 0)
	if err != nil {
		t.Fatal(err)
	}
	dpub := acct.Neuter().String()

	parsed, err := hdkeychain.NewKeyFromString(dpub, params)
	if err != nil {
		t.Fatal(err)
	}
	fp := dcrutil.Hash160(parsed.SerializedPubKey())[:4]
	wantFp := dcrutil.Hash160(acct.Neuter().SerializedPubKey())[:4]
	if !bytes.Equal(fp, wantFp) {
		t.Fatalf("fingerprint % x != % x", fp, wantFp)
	}
	if len(fp) != 4 {
		t.Fatalf("fingerprint length %d != 4", len(fp))
	}
	// The self-fingerprint must differ from the serialized parent
	// fingerprint (the wrong bytes to use).
	if pf := parsed.ParentFingerprint(); pf == uint32(fp[0])<<24|uint32(fp[1])<<16|uint32(fp[2])<<8|uint32(fp[3]) {
		t.Fatal("self fingerprint unexpectedly equals the parent fingerprint")
	}
}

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

func TestBuildSignRequestIsChangeRules(t *testing.T) {
	prevHash := chainhash.Hash{0xaa, 0xbb}
	prevScript := []byte{0x76, 0xa9, 0x14}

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

	prevTx := &pb.GetTransactionResponse{
		Transaction: &pb.TransactionDetails{
			Credits: []*pb.TransactionDetails_Output{{
				Index: 0, Amount: 1_000_000, Address: "DsIn0", OutputScript: prevScript,
			}},
		},
	}

	cases := []struct {
		name        string
		sendAll     bool
		changeIndex int32
		outVals     []int64
		outAddrs    [][]string
		validate    map[string]*pb.ValidateAddressResponse
		wantChange  int64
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
				"DsChange0": {IsValid: true, IsMine: true, AccountNumber: 0, IsInternal: true, IsScript: false},
			},
			wantChange: 590_000,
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
				"DsChange0":   {IsValid: true, IsMine: true, AccountNumber: 0, IsInternal: true},
			},
			wantChange: 590_000,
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
			changeIndex: -1,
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
			res, err := BuildSignRequest(context.Background(), 0,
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
			cborBytes, err := base64.StdEncoding.DecodeString(res.SignRequestB64)
			if err != nil {
				t.Fatalf("decode SignRequestB64: %v", err)
			}
			if tc.wantChange == 0 && len(tc.outVals) == 1 && cborBytes[len(cborBytes)-1] != 0xf4 {
				t.Fatalf("CBOR output isChange byte = %#x, want 0xf4 (false)", cborBytes[len(cborBytes)-1])
			}
		})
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
		preview, err := PreviewSignedTransaction(context.Background(), raw)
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
		preview, err := PreviewSignedTransaction(context.Background(), raw)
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
			if _, err := PreviewSignedTransaction(context.Background(), raw); err == nil {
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
		preview, err := PreviewSignedTransaction(context.Background(), raw)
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
		preview, err := PreviewSignedTransaction(context.Background(), raw)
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
