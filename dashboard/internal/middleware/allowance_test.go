// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package middleware

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// allowanceRun numbers the allowance names a test takes: a bucket lives by name
// for the whole process, so a repeated run needs a name of its own.
var allowanceRun atomic.Int64

// An Allowance is one bucket seen from two sides: the token an MCP tool spends
// through Limiter is the token the browser route no longer has.
func TestAllowanceIsOneBucketForRouteAndTool(t *testing.T) {
	// The bucket is kept by name for the life of the process, so each run
	// takes a name of its own.
	a := Allowance{fmt.Sprintf("%s-%d", t.Name(), allowanceRun.Add(1)), time.Hour, 1}
	route := a.Middleware()(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	if !a.Limiter().Allow() {
		t.Fatal("a fresh bucket refused its first token")
	}
	w := httptest.NewRecorder()
	route.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/job", nil))
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("route answered %d after the tool spent the shared token, want 429", w.Code)
	}
}
