// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"path/filepath"
	"testing"

	"dcrpulse/internal/types"
)

func TestUpdateTorSettingsSkipsWriteWhenClampedUnchanged(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tor.json")
	prevPath := torSettingsPath
	torSettingsPath = func() string { return path }
	t.Cleanup(func() { torSettingsPath = prevPath })

	prev, out, changed, err := UpdateTorSettings(func(cur types.TorSettings) types.TorSettings {
		cur.CircuitLimit = 99999 // clamps to default 32, matching current default
		return cur
	})
	if err != nil {
		t.Fatalf("UpdateTorSettings: %v", err)
	}
	if changed || prev.Rev != out.Rev {
		t.Fatalf("expected no-op on clamped unchanged value, got changed=%v prev=%+v out=%+v", changed, prev, out)
	}
}
