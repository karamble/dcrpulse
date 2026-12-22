// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// forgetDexBondPost drops what the registry holds for host, now and after the
// test, so a run starts from an unknown host however often it repeats.
func forgetDexBondPost(t *testing.T, host string) {
	t.Helper()
	forget := func() {
		dexBondPosts.Lock()
		delete(dexBondPosts.m, host)
		dexBondPosts.Unlock()
	}
	forget()
	t.Cleanup(forget)
}

func TestDexBondPostRegistry(t *testing.T) {
	const host = "registry.test:7232"
	forgetDexBondPost(t, host)
	if got := DexBondPostState(host); got.Phase != "none" {
		t.Fatalf("unknown host reports %q, want none", got.Phase)
	}
	if !BeginDexBondPost(host) {
		t.Fatal("the first post was refused")
	}
	if BeginDexBondPost(host) {
		t.Fatal("a second post was allowed while the first is in flight")
	}
	if got := DexBondPostState(host); got.Phase != "submitting" {
		t.Fatalf("phase = %q while in flight, want submitting", got.Phase)
	}

	EndDexBondPost(host, errors.New("insufficient funds"))
	if got := DexBondPostState(host); got.Phase != "error" || got.Error != "insufficient funds" {
		t.Fatalf("after a failure: %+v", got)
	}
	if !BeginDexBondPost(host) {
		t.Fatal("a retry after a failure was refused")
	}

	EndDexBondPost(host, nil)
	if got := DexBondPostState(host); got.Phase != "broadcast" || got.Error != "" {
		t.Fatalf("after a broadcast: %+v", got)
	}
	if !BeginDexBondPost(host) {
		t.Fatal("a further post after a broadcast was refused; the guard is not a one-shot")
	}
	EndDexBondPost(host, nil)

	// The guard is per host.
	forgetDexBondPost(t, "a.test")
	forgetDexBondPost(t, "b.test")
	if !BeginDexBondPost("a.test") || !BeginDexBondPost("b.test") {
		t.Fatal("a post to one host blocked another")
	}
	EndDexBondPost("a.test", nil)
	EndDexBondPost("b.test", nil)

	// Case, whitespace, and default :7232 port variants must share one single-flight slot.
	if !BeginDexBondPost("dex.canonical.test:7232") {
		t.Fatal("initial canonical host post refused")
	}
	for _, variant := range []string{"DEX.canonical.test:7232", "dex.canonical.test", "  DEX.CANONICAL.TEST  "} {
		if BeginDexBondPost(variant) {
			t.Fatalf("uncanonicalized variant %q bypassed in-flight single-flight guard", variant)
		}
		if got := DexBondPostState(variant); got.Phase != "submitting" {
			t.Fatalf("DexBondPostState(%q).Phase = %q, want submitting", variant, got.Phase)
		}
	}
	EndDexBondPost("DEX.canonical.test", nil)
	if got := DexBondPostState("dex.canonical.test:7232"); got.Phase != "broadcast" {
		t.Fatalf("canonical state after EndDexBondPost = %+v, want broadcast", got)
	}

	// Empty or >255-byte hostnames must be rejected without allocating map entries.
	for _, bad := range []string{"", "   ", strings.Repeat("x", 256) + ".test:7232"} {
		if BeginDexBondPost(bad) {
			t.Fatalf("invalid/oversized host %q accepted by BeginDexBondPost", bad)
		}
	}

	// Completed terminal entries must be bounded so distinct hosts cannot grow unboundedly.
	for i := 0; i < 200; i++ {
		h := fmt.Sprintf("host-%03d.test:7232", i)
		if !BeginDexBondPost(h) {
			t.Fatalf("BeginDexBondPost(%s) refused", h)
		}
		EndDexBondPost(h, errors.New("failed"))
	}
	dexBondPosts.Lock()
	size := len(dexBondPosts.m)
	dexBondPosts.Unlock()
	if size > 64 {
		t.Fatalf("dexBondPosts retained %d entries after 200 completed posts, want <= 64", size)
	}
}

// Begin is a check-and-set under one lock: of N racing callers exactly one may
// proceed, or two bonds go out.
func TestDexBondPostBeginIsAtomic(t *testing.T) {
	const host = "atomic.test:7232"
	forgetDexBondPost(t, host)
	var wins atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if BeginDexBondPost(host) {
				wins.Add(1)
			}
		}()
	}
	wg.Wait()
	if got := wins.Load(); got != 1 {
		t.Fatalf("%d callers won the in-flight slot, want exactly 1", got)
	}
}
