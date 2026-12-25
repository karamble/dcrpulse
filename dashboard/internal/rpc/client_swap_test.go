// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package rpc

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
)

func TestSwappableGrpcConnConcurrentSwapAndInvoke(t *testing.T) {
	var s swappableGrpcConn
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				_ = s.Invoke(context.Background(), "/test/Method", nil, nil)
				_, _ = s.NewStream(context.Background(), nil, "/test/Stream")
			}
		}()
	}
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				_ = s.swap(nil)
			}
		}()
	}
	wg.Wait()
}

func TestIsBRClientError(t *testing.T) {
	if !IsBRClientError(&BRStatusError{Path: "/content/get", StatusCode: 400, Body: "bad fid"}) {
		t.Fatal("expected HTTP 400 BRStatusError to be classified as client error")
	}
	if !IsBRClientError(fmt.Errorf("wrapped: %w", &BRStatusError{Path: "/content/get", StatusCode: 404})) {
		t.Fatal("expected wrapped HTTP 404 BRStatusError to be classified as client error")
	}
	if IsBRClientError(&BRStatusError{Path: "/content/get", StatusCode: 500, Body: "boom"}) {
		t.Fatal("HTTP 500 must not be classified as pre-start client error")
	}
	if IsBRClientError(context.DeadlineExceeded) || IsBRClientError(errors.New("eof")) {
		t.Fatal("timeout/EOF must not be classified as pre-start client error")
	}
}
