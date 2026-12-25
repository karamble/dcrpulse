// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func TestRequestDisableBRMCPBridgePreservesPendingFlagAcrossGen(t *testing.T) {
	prevGet, prevApply := brmcpGetSettings, brmcpApplySettings
	t.Cleanup(func() {
		brmcpGetSettings, brmcpApplySettings = prevGet, prevApply
		brMCPDisablePending.Store(false)
	})

	brmcpGetSettings = func(context.Context) (json.RawMessage, error) {
		return nil, errors.New("brclientd restarting")
	}
	brmcpApplySettings = func(context.Context, any) (json.RawMessage, error) {
		return nil, errors.New("unused")
	}
	if err := RequestDisableBRMCPBridge(context.Background()); err == nil {
		t.Fatal("expected error when brclientd is unreachable")
	}
	if !brMCPDisablePending.Load() {
		t.Fatal("expected brMCPDisablePending to remain true after failed RequestDisableBRMCPBridge")
	}
}
