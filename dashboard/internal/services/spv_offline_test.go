// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	pb "decred.org/dcrwallet/v5/rpc/walletrpc"
	"github.com/decred/dcrd/chaincfg/v3"
	"google.golang.org/grpc"

	"dcrpulse/internal/rpc"
	"dcrpulse/internal/types"
)

func useSPV(t *testing.T) {
	t.Helper()
	useChainModeFile(t, false)
	if err := writeChainMode(types.ChainMode{Mode: ChainModeSPV, Rev: 1}); err != nil {
		t.Fatal(err)
	}
}

func TestDcrdIsOffOnlyInSPVMode(t *testing.T) {
	useChainModeFile(t, true)
	for _, c := range []struct {
		mode types.ChainMode
		want bool
	}{
		{types.ChainMode{Mode: ChainModeSPV}, true},
		{types.ChainMode{Mode: ChainModeFull, Handover: true}, false},
		{types.ChainMode{Mode: ChainModeFull}, false},
	} {
		if err := writeChainMode(c.mode); err != nil {
			t.Fatal(err)
		}
		if got := DcrdOff(); got != c.want {
			t.Errorf("%+v: DcrdOff %v, want %v", c.mode, got, c.want)
		}
	}
}

func TestNodeSyncSaysSPVInsteadOfAskingDcrd(t *testing.T) {
	useSPV(t)
	withDcrdClient(t, disconnectedRPC(t))
	t.Cleanup(SetNodeSyncSnapshotForTest(NodeSyncSnapshot{Status: "running"}))
	RefreshNodeSync()
	if got := GetNodeSyncSnapshot().Status; got != "spv" {
		t.Errorf("node status %q in SPV mode, want spv", got)
	}
}

func TestMixpoolViewPausesInSPVMode(t *testing.T) {
	useSPV(t)
	if wait := mixpoolTick(context.Background()); wait != mixpoolPollUnreachable {
		t.Errorf("next poll in %v, want the slow %v", wait, mixpoolPollUnreachable)
	}
	if got := MixpoolLatest().Reason; got != MixpoolSPV {
		t.Errorf("mixpool reason %q, want %q", got, MixpoolSPV)
	}
}

type fakeTipWallet struct {
	pb.WalletServiceClient
	height uint32
}

func (f fakeTipWallet) BestBlock(context.Context, *pb.BestBlockRequest, ...grpc.CallOption) (*pb.BestBlockResponse, error) {
	return &pb.BestBlockResponse{Height: f.height}, nil
}

func useWalletClient(t *testing.T, w pb.WalletServiceClient) {
	t.Helper()
	prev := rpc.WalletGrpcClient
	rpc.WalletGrpcClient = w
	t.Cleanup(func() { rpc.WalletGrpcClient = prev })
}

func TestChainTipComesFromTheWalletOverSPV(t *testing.T) {
	useSPV(t)
	useWalletClient(t, fakeTipWallet{height: 1234})
	if got, err := chainTip(context.Background()); err != nil || got != 1234 {
		t.Errorf("tip %d (%v), want the wallet's 1234", got, err)
	}
}

func TestChainTipComesFromTheWalletDuringAHandover(t *testing.T) {
	useChainModeFile(t, false)
	if err := writeChainMode(types.ChainMode{Mode: ChainModeFull, Handover: true}); err != nil {
		t.Fatal(err)
	}
	useWalletClient(t, fakeTipWallet{height: 777})
	if got, _ := chainTip(context.Background()); got != 777 {
		t.Errorf("tip %d during a handover, want the wallet's 777 over a node still behind", got)
	}
}

func TestChainTipAsksDcrdOnAFullNode(t *testing.T) {
	useChainModeFile(t, true)
	useWalletClient(t, fakeTipWallet{height: 1234})
	withDcrdClient(t, nil)
	if _, err := chainTip(context.Background()); err == nil {
		t.Error("a full node answered from the wallet instead of dcrd")
	}
}

type fakeTicketWallet struct {
	pb.WalletServiceClient
	raw   []byte
	asked []byte
}

func (f *fakeTicketWallet) GetTransaction(_ context.Context, in *pb.GetTransactionRequest, _ ...grpc.CallOption) (*pb.GetTransactionResponse, error) {
	f.asked = in.TransactionHash
	return &pb.GetTransactionResponse{Transaction: &pb.TransactionDetails{Transaction: f.raw}}, nil
}

func TestBallotAddressComesFromTheWalletOverSPV(t *testing.T) {
	useSPV(t)
	tx, addrs := ticketTx(t, 3e8, 5e8)
	var buf bytes.Buffer
	if err := tx.Serialize(&buf); err != nil {
		t.Fatal(err)
	}
	w := &fakeTicketWallet{raw: buf.Bytes()}
	useWalletClient(t, w)
	withDcrdClient(t, nil)
	hash := tx.TxHash()
	got, err := ticketCommitmentAddr(context.Background(), hash.String(), chaincfg.MainNetParams())
	if err != nil || got != addrs[1] {
		t.Fatalf("address %q (%v), want the larger commitment %q", got, err, addrs[1])
	}
	if !bytes.Equal(w.asked, hash[:]) {
		t.Errorf("asked the wallet for %x, want the ticket %x", w.asked, hash[:])
	}
}

type fakeVoting struct {
	pb.VotingServiceClient
	version uint32
	choices []*pb.VoteChoicesResponse_Choice
}

func (f fakeVoting) VoteChoices(context.Context, *pb.VoteChoicesRequest, ...grpc.CallOption) (*pb.VoteChoicesResponse, error) {
	return &pb.VoteChoicesResponse{Version: f.version, Choices: f.choices}, nil
}

func TestAgendasComeFromTheWalletOverSPV(t *testing.T) {
	useSPV(t)
	useNetwork(t, "mainnet", "")
	params := chaincfg.MainNetParams()
	var version uint32
	for v, d := range params.Deployments {
		if len(d) > 0 && v > version {
			version = v
		}
	}
	first := params.Deployments[version][0].Vote
	prev := rpc.VotingClient
	rpc.VotingClient = fakeVoting{version: version, choices: []*pb.VoteChoicesResponse_Choice{{AgendaId: first.Id, ChoiceId: "yes"}}}
	t.Cleanup(func() { rpc.VotingClient = prev })

	info, err := ListAgendas(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !info.ProgressUnavailable || info.CurrentVoteVersion != version {
		t.Errorf("info %+v, want version %d without progress", info, version)
	}
	if len(info.Agendas) != len(params.Deployments[version]) {
		t.Fatalf("%d agendas, want the %d of vote version %d", len(info.Agendas), len(params.Deployments[version]), version)
	}
	a := info.Agendas[0]
	if a.ID != first.Id || a.CurrentChoice != "yes" || len(a.Choices) != len(first.Choices) {
		t.Errorf("agenda %+v, want %s with its %d choices and yes chosen", a, first.Id, len(first.Choices))
	}
}

type refusingWallet struct{ pb.WalletServiceClient }

func (refusingWallet) Accounts(context.Context, *pb.AccountsRequest, ...grpc.CallOption) (*pb.AccountsResponse, error) {
	return &pb.AccountsResponse{}, nil
}

func (refusingWallet) UnlockAccount(context.Context, *pb.UnlockAccountRequest, ...grpc.CallOption) (*pb.UnlockAccountResponse, error) {
	return nil, errors.New("invalid passphrase")
}

// Over SPV there is no agenda status to check, so a choice goes straight to the
// passphrase check instead of failing on the missing node.
func TestAgendaChoiceSkipsTheNodeOverSPV(t *testing.T) {
	useSPV(t)
	useWalletClient(t, refusingWallet{})
	withDcrdClient(t, nil)
	_, err := SetAgendaChoice(context.Background(), "agenda", "yes", []byte("x"))
	if err == nil || !strings.Contains(err.Error(), "passphrase") {
		t.Errorf("err = %v, want the passphrase check reached", err)
	}
}

// A wallet moving onto dcrd keeps no peer count from its SPV time.
func TestOpeningASyncStreamClearsTheOldPeerCount(t *testing.T) {
	syncMu.Lock()
	prev := syncSnap
	syncSnap.PeerCount = 8
	syncMu.Unlock()
	t.Cleanup(func() {
		syncMu.Lock()
		syncSnap = prev
		syncMu.Unlock()
	})
	resetSyncPeers()
	if got := GetSyncSnapshot().PeerCount; got != 0 {
		t.Errorf("peer count %d after a new stream opened, want 0", got)
	}
}
