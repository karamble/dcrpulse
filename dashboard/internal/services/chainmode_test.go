// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	pb "decred.org/dcrwallet/v5/rpc/walletrpc"

	"dcrpulse/internal/types"
)

// useChainModeFile points the sync-mode pointer at a temp file and stands in
// for dcrd's sync state.
func useChainModeFile(t *testing.T, nodeSynced bool) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "chain.json")
	prevPath, prevSynced := chainModePath, dcrdSynced
	chainModePath = func() string { return path }
	dcrdSynced = func() bool { return nodeSynced }
	t.Cleanup(func() { chainModePath, dcrdSynced = prevPath, prevSynced })
	return path
}

// countSyncRestarts registers a sync attempt whose cancellation is counted.
func countSyncRestarts(t *testing.T) *int {
	t.Helper()
	n := 0
	RegisterSyncCancel(func() { n++ })
	t.Cleanup(func() { RegisterSyncCancel(nil) })
	return &n
}

func TestReadChainModeIsAFullNodeWithoutAPointer(t *testing.T) {
	useChainModeFile(t, true)
	if got := ReadChainMode(); got != (types.ChainMode{Mode: ChainModeFull}) {
		t.Errorf("no pointer read as %+v, want a full node", got)
	}
}

func TestReadChainModeTreatsADamagedPointerAsAFullNode(t *testing.T) {
	path := useChainModeFile(t, true)
	for _, body := range []string{"not json", `{"mode":"light","rev":4}`} {
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := ReadChainMode(); got.Mode != ChainModeFull {
			t.Errorf("%q read as mode %q, want full", body, got.Mode)
		}
	}
	if got := ReadChainMode(); got.Rev != 4 {
		t.Errorf("rev %d, want the damaged pointer's 4 kept so the next write moves past it", got.Rev)
	}
}

func TestSPVActiveDuringSPVAndHandover(t *testing.T) {
	useChainModeFile(t, true)
	for _, c := range []struct {
		mode types.ChainMode
		want bool
	}{
		{types.ChainMode{Mode: ChainModeSPV}, true},
		{types.ChainMode{Mode: ChainModeFull, Handover: true}, true},
		{types.ChainMode{Mode: ChainModeFull}, false},
	} {
		if err := writeChainMode(c.mode); err != nil {
			t.Fatal(err)
		}
		if got := SPVActive(); got != c.want {
			t.Errorf("%+v: SPVActive %v, want %v", c.mode, got, c.want)
		}
	}
}

func TestSwitchingToFullKeepsSPVWhileTheNodeCatchesUp(t *testing.T) {
	useChainModeFile(t, false)
	if err := writeChainMode(types.ChainMode{Mode: ChainModeSPV, Rev: 2}); err != nil {
		t.Fatal(err)
	}
	restarts := countSyncRestarts(t)
	if err := SetChainMode(context.Background(), ChainModeFull); err != nil {
		t.Fatal(err)
	}
	if got := ReadChainMode(); got != (types.ChainMode{Mode: ChainModeFull, Rev: 2, Handover: true}) {
		t.Errorf("mode %+v, want full with a pending handover and the rev unchanged", got)
	}
	if *restarts != 0 {
		t.Error("the SPV sync was restarted although the wallet stays on SPV")
	}
}

func TestSwitchingToFullMovesTheWalletAtOnceWhenTheNodeIsSynced(t *testing.T) {
	useChainModeFile(t, true)
	if err := writeChainMode(types.ChainMode{Mode: ChainModeSPV, Rev: 2}); err != nil {
		t.Fatal(err)
	}
	restarts := countSyncRestarts(t)
	if err := SetChainMode(context.Background(), ChainModeFull); err != nil {
		t.Fatal(err)
	}
	if got := ReadChainMode(); got != (types.ChainMode{Mode: ChainModeFull, Rev: 2}) {
		t.Errorf("mode %+v, want full without a handover", got)
	}
	if *restarts != 1 {
		t.Errorf("sync restarted %d times, want once to move onto dcrd", *restarts)
	}
}

func TestSwitchingToSPVBumpsTheRevSoTheDaemonsRestart(t *testing.T) {
	useChainModeFile(t, true)
	if err := writeChainMode(types.ChainMode{Mode: ChainModeFull, Rev: 5}); err != nil {
		t.Fatal(err)
	}
	// No wallet is loaded, so the pointer is all there is to change.
	if err := SetChainMode(context.Background(), ChainModeSPV); err != nil {
		t.Fatal(err)
	}
	if got := ReadChainMode(); got != (types.ChainMode{Mode: ChainModeSPV, Rev: 6}) {
		t.Errorf("mode %+v, want spv at rev 6", got)
	}
}

func TestSettingTheCurrentModeChangesNothing(t *testing.T) {
	useChainModeFile(t, true)
	if err := writeChainMode(types.ChainMode{Mode: ChainModeSPV, Rev: 3}); err != nil {
		t.Fatal(err)
	}
	if err := SetChainMode(context.Background(), ChainModeSPV); err != nil {
		t.Fatal(err)
	}
	if got := ReadChainMode(); got.Rev != 3 {
		t.Errorf("rev %d, want 3 untouched", got.Rev)
	}
}

func TestSetChainModeRefusesAnUnknownMode(t *testing.T) {
	useChainModeFile(t, true)
	if err := SetChainMode(context.Background(), "light"); !errors.Is(err, ErrUnknownChainMode) {
		t.Errorf("err = %v, want ErrUnknownChainMode", err)
	}
}

func TestSetChainModeWaitsForTheMixer(t *testing.T) {
	useChainModeFile(t, true)
	mixerMu.Lock()
	prev := mixerCancel
	mixerCancel = func() {}
	mixerMu.Unlock()
	t.Cleanup(func() {
		mixerMu.Lock()
		mixerCancel = prev
		mixerMu.Unlock()
	})
	if err := SetChainMode(context.Background(), ChainModeSPV); !errors.Is(err, ErrModeWhileMixing) {
		t.Fatalf("err = %v, want ErrModeWhileMixing", err)
	}
	if got := ReadChainMode(); got.Mode != ChainModeFull {
		t.Errorf("mode %q after a refusal, want full untouched", got.Mode)
	}
}

func TestANewWalletWaitsOnSPVForANodeThatIsBehind(t *testing.T) {
	useChainModeFile(t, false)
	MarkHandoverIfNodeBehind()
	if got := ReadChainMode(); !got.Handover {
		t.Errorf("mode %+v, want a pending handover while the node is behind", got)
	}
}

func TestANewWalletOnASyncedNodeUsesItDirectly(t *testing.T) {
	useChainModeFile(t, true)
	MarkHandoverIfNodeBehind()
	if got := ReadChainMode(); got.Handover {
		t.Error("a synced node got a handover")
	}
}

func TestAnSPVBoxNeverGetsAHandover(t *testing.T) {
	useChainModeFile(t, false)
	if err := writeChainMode(types.ChainMode{Mode: ChainModeSPV, Rev: 1}); err != nil {
		t.Fatal(err)
	}
	MarkHandoverIfNodeBehind()
	if got := ReadChainMode(); got.Handover {
		t.Error("SPV mode got a handover")
	}
}

func TestHandoverCompletesOnceTheNodeHasCaughtUp(t *testing.T) {
	path := useChainModeFile(t, false)
	if err := writeChainMode(types.ChainMode{Mode: ChainModeFull, Rev: 2, Handover: true}); err != nil {
		t.Fatal(err)
	}
	restarts := countSyncRestarts(t)
	if completeHandover() {
		t.Fatal("handed over while the node was still behind")
	}
	dcrdSynced = func() bool { return true }
	if !completeHandover() {
		t.Fatal("no handover once the node was synced")
	}
	if got := ReadChainMode(); got != (types.ChainMode{Mode: ChainModeFull, Rev: 2}) {
		t.Errorf("mode %+v, want full without a handover", got)
	}
	if *restarts != 1 {
		t.Errorf("sync restarted %d times, want once to move onto dcrd", *restarts)
	}
	if completeHandover() {
		t.Error("the handover fired a second time")
	}
	_ = path
}

func TestSPVNotificationsCarryEveryField(t *testing.T) {
	in := &pb.SpvSyncResponse{
		Synced:               true,
		NotificationType:     pb.SyncNotificationType_FETCHED_HEADERS_PROGRESS,
		FetchHeaders:         &pb.FetchHeadersNotification{FetchedHeadersCount: 7},
		FetchMissingCfilters: &pb.FetchMissingCFiltersNotification{FetchedCfiltersEndHeight: 9},
		RescanProgress:       &pb.RescanProgressNotification{RescannedThrough: 11},
		PeerInformation:      &pb.PeerNotification{PeerCount: 3},
	}
	out := spvAsRpcSync(in)
	if !out.Synced || out.NotificationType != in.NotificationType ||
		out.FetchHeaders.FetchedHeadersCount != 7 ||
		out.FetchMissingCfilters.FetchedCfiltersEndHeight != 9 ||
		out.RescanProgress.RescannedThrough != 11 ||
		out.PeerInformation.PeerCount != 3 {
		t.Errorf("mapped %+v, want every field of %+v", out, in)
	}
	if spvAsRpcSync(nil) != nil {
		t.Error("a nil notification did not stay nil")
	}
}

func TestTheWalletGateIgnoresDcrdOverSPV(t *testing.T) {
	useChainModeFile(t, false)
	withDcrdClient(t, disconnectedRPC(t))
	restore := SetNodeSyncSnapshotForTest(NodeSyncSnapshot{Status: "syncing"})
	t.Cleanup(restore)
	if gate, _ := NodeWalletGateState(); gate != GateIBD {
		t.Fatalf("full node gate = %v, want GateIBD while dcrd syncs", gate)
	}
	if err := writeChainMode(types.ChainMode{Mode: ChainModeSPV, Rev: 1}); err != nil {
		t.Fatal(err)
	}
	if gate, _ := NodeWalletGateState(); gate != GateOK {
		t.Errorf("SPV gate = %v, want GateOK", gate)
	}
}
