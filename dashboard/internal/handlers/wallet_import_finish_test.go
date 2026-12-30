// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package handlers

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"dcrpulse/internal/services"
)

// finishRun records what the finish step of an import did.
type finishRun struct {
	steps  []string
	phases []services.SyncPhase
	// walletSynced is what the wallet answers while no sync was reported.
	walletSynced bool
}

// withFinishHooks runs the finish step against a wallet whose sync goes
// through phases, one per look, staying on the last.
func withFinishHooks(t *testing.T, discoverErr error, phases ...services.SyncPhase) *finishRun {
	t.Helper()
	run := &finishRun{phases: phases}
	prevPhase, prevDiscover, prevRescan := importSyncPhase, importDiscover, importRescan
	prevSettle, prevPoll, prevWait := importSettle, importSyncPoll, importSyncWait
	prevSynced := importWalletSynced
	importWalletSynced = func() bool { return run.walletSynced }
	importSyncPhase = func() services.SyncPhase {
		p := run.phases[0]
		if len(run.phases) > 1 {
			run.phases = run.phases[1:]
		}
		return p
	}
	importDiscover = func(context.Context) error {
		run.steps = append(run.steps, "discover")
		return discoverErr
	}
	importRescan = func(_ uint64, from int32) {
		if from != 0 {
			t.Errorf("rescan from block %d", from)
		}
		run.steps = append(run.steps, "rescan")
	}
	importSettle, importSyncPoll, importSyncWait = 0, time.Millisecond, time.Minute
	t.Cleanup(func() {
		importSyncPhase, importDiscover, importRescan = prevPhase, prevDiscover, prevRescan
		importSettle, importSyncPoll, importSyncWait = prevSettle, prevPoll, prevWait
		importWalletSynced = prevSynced
	})
	return run
}

func TestFinishXpubImportsLeavesAStartingSyncAlone(t *testing.T) {
	for _, phase := range []services.SyncPhase{
		services.SyncPhaseUnsynced, services.SyncPhaseFetchingCfilters, services.SyncPhaseFetchingHeaders,
	} {
		// The sync would go on to synced; the finish step must not wait for it.
		run := withFinishHooks(t, nil, phase, services.SyncPhaseSynced)
		finishXpubImports(services.WalletGeneration())
		if len(run.steps) != 0 || len(run.phases) != 1 {
			t.Errorf("%s: steps %v, looked at the sync %d times", phase, run.steps, 3-len(run.phases))
		}
	}
}

func TestFinishXpubImportsScansASyncedWalletOnce(t *testing.T) {
	run := withFinishHooks(t, nil, services.SyncPhaseSynced)
	finishXpubImports(services.WalletGeneration())
	if got := strings.Join(run.steps, ","); got != "discover,rescan" {
		t.Errorf("synced: %s", got)
	}
	// No sync was reported, as after a restart of the dashboard, and the
	// wallet says it is synced.
	run = withFinishHooks(t, nil, services.SyncPhaseUnknown)
	run.walletSynced = true
	finishXpubImports(services.WalletGeneration())
	if got := strings.Join(run.steps, ","); got != "discover,rescan" {
		t.Errorf("unreported and synced: %s", got)
	}
}

func TestFinishXpubImportsWatchesAWalletJustCreated(t *testing.T) {
	// No sync reported yet and the wallet is not synced: its sync then starts
	// with the headers and covers the accounts.
	run := withFinishHooks(t, nil,
		services.SyncPhaseUnknown, services.SyncPhaseUnknown, services.SyncPhaseFetchingHeaders, services.SyncPhaseSynced)
	finishXpubImports(services.WalletGeneration())
	if len(run.steps) != 0 || len(run.phases) != 1 {
		t.Errorf("steps %v, %d phases left", run.steps, len(run.phases))
	}
	// Or it shows up past discovery: waited for, then scanned once.
	run = withFinishHooks(t, nil,
		services.SyncPhaseUnknown, services.SyncPhaseRescanning, services.SyncPhaseSynced)
	finishXpubImports(services.WalletGeneration())
	if got := strings.Join(run.steps, ","); got != "discover,rescan" {
		t.Errorf("past discovery: %s", got)
	}
}

func TestFinishXpubImportsWaitsForASyncPastDiscovery(t *testing.T) {
	run := withFinishHooks(t, nil,
		services.SyncPhaseDiscoverAddresses, services.SyncPhaseDiscoverAddresses,
		services.SyncPhaseRescanning, services.SyncPhaseRescanning, services.SyncPhaseSynced)
	finishXpubImports(services.WalletGeneration())
	if got := strings.Join(run.steps, ","); got != "discover,rescan" {
		t.Errorf("steps %s", got)
	}
	if len(run.phases) != 1 || run.phases[0] != services.SyncPhaseSynced {
		t.Errorf("stopped waiting at %v", run.phases)
	}
}

func TestFinishXpubImportsGivesUp(t *testing.T) {
	// Discovery fails: no rescan.
	run := withFinishHooks(t, errors.New("disconnected from network"), services.SyncPhaseSynced)
	finishXpubImports(services.WalletGeneration())
	if got := strings.Join(run.steps, ","); got != "discover" {
		t.Errorf("after a failed discovery: %s", got)
	}
	// Another wallet became active: nothing is asked of it.
	run = withFinishHooks(t, nil, services.SyncPhaseSynced)
	finishXpubImports(services.WalletGeneration() + 1)
	if len(run.steps) != 0 {
		t.Errorf("for another wallet: %v", run.steps)
	}
	// The wallet never finishes syncing.
	run = withFinishHooks(t, nil, services.SyncPhaseRescanning)
	importSyncWait = 5 * time.Millisecond
	finishXpubImports(services.WalletGeneration())
	if len(run.steps) != 0 {
		t.Errorf("for a wallet that stays syncing: %v", run.steps)
	}
}
