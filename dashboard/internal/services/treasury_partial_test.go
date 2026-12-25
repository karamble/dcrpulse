// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"context"
	"errors"
	"testing"

	"dcrpulse/internal/types"
)

func TestExtendMonthStartsPartialPreservesProgressOnError(t *testing.T) {
	calls := 0
	partial, err := extendMonthStartsPartial(
		context.Background(),
		nil,
		TreasuryActivationHeight+200,
		func(_ context.Context, h int64) (*types.BalanceSample, error) {
			calls++
			if calls == 2 {
				return nil, errors.New("rpc timeout")
			}
			return &types.BalanceSample{Height: h, Time: 1620000000}, nil
		},
		func(_ context.Context, h int64) (int64, error) {
			return 1620000000 + (h-TreasuryActivationHeight)*40000, nil
		},
	)
	if err == nil {
		t.Fatal("expected error from failing second sample")
	}
	if len(partial) != 1 || partial[0].Height != TreasuryActivationHeight {
		t.Fatalf("expected partial progress with activation sample retained, got %+v", partial)
	}
}
