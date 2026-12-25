// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package handlers

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

type trailingNullSwapSource struct {
	calls int
}

func (s *trailingNullSwapSource) Orders(_ context.Context, _ map[string]any) (json.RawMessage, error) {
	s.calls++
	if s.calls > 1 {
		return json.RawMessage(`[]`), nil
	}
	// Full page ending with JSON null must not panic on page[len(page)-1].ID.
	items := make([]string, dexSwapOrderPage)
	for i := 0; i < dexSwapOrderPage-1; i++ {
		items[i] = `{"id":"ord-1","status":4}`
	}
	items[dexSwapOrderPage-1] = `null`
	return json.RawMessage("[" + strings.Join(items, ",") + "]"), nil
}

func (s *trailingNullSwapSource) Order(_ context.Context, _ string) (json.RawMessage, error) {
	return json.RawMessage(`null`), nil
}

func (s *trailingNullSwapSource) TxHistory(_ context.Context, _ uint32, _ int, _ string, _ bool) (json.RawMessage, error) {
	return json.RawMessage(`[]`), nil
}

func TestFetchOrdersHandlesTrailingNullWithoutPanic(t *testing.T) {
	st := newDexSwapState("profile-1")
	if err := st.fetchOrders(context.Background(), &trailingNullSwapSource{}); err != nil {
		t.Fatalf("fetchOrders with trailing null returned error: %v", err)
	}
}
