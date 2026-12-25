// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package rpc

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
)

func TestIsBRNotRunning(t *testing.T) {
	notRunning := &BRStatusError{Path: "/content/get", StatusCode: http.StatusServiceUnavailable, Body: "BR client not yet running"}
	if !IsBRNotRunning(notRunning) {
		t.Fatal("HTTP 503 must count as not running")
	}
	if !IsBRNotRunning(fmt.Errorf("wrapped: %w", notRunning)) {
		t.Fatal("a wrapped HTTP 503 must count as not running")
	}
	for _, code := range []int{http.StatusBadRequest, http.StatusInternalServerError, http.StatusBadGateway, http.StatusGatewayTimeout} {
		if IsBRNotRunning(&BRStatusError{Path: "/content/get", StatusCode: code}) {
			t.Fatalf("HTTP %d must not count as not running", code)
		}
	}
	if IsBRNotRunning(context.DeadlineExceeded) || IsBRNotRunning(errors.New("eof")) {
		t.Fatal("a timeout or EOF must not count as not running")
	}
}
