// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"math"
	"net"
	"strings"
	"sync"
)

const (
	defaultDexPort        = "7232"
	maxDexHostBytes       = 255
	maxDexBondPostHistory = 64
	maxDexBondErrorBytes  = 512
)

// DexBondPost is the state of the most recent bond post to a DEX host. bisonw's
// postbond returns only after broadcast, so the dashboard runs it in the
// background; both spenders (the HTTP handler and the MCP tool) record here
// that a post is in flight, so neither can start a second one for the host.
type DexBondPost struct {
	Phase string `json:"phase"` // submitting | broadcast | error | none
	Error string `json:"error,omitempty"`
}

type dexBondPostEntry struct {
	DexBondPost
	seq uint64
}

var dexBondPosts = struct {
	sync.Mutex
	seq uint64
	m   map[string]dexBondPostEntry
}{m: map[string]dexBondPostEntry{}}

// CanonicalDexHost trims whitespace, enforces the 255-byte hostname ceiling,
// lowercases the host portion, and fills in the default 7232 DEX port when
// omitted so cross-surface callers share a single bond-post slot.
func CanonicalDexHost(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > maxDexHostBytes || strings.ContainsAny(s, " \t\r\n/") {
		return "", false
	}
	if host, port, err := net.SplitHostPort(s); err == nil {
		host = strings.ToLower(strings.TrimSuffix(host, "."))
		if host == "" || port == "" {
			return "", false
		}
		return net.JoinHostPort(host, port), true
	}
	h := s
	if strings.HasPrefix(h, "[") && strings.HasSuffix(h, "]") {
		h = h[1 : len(h)-1]
	} else if strings.Contains(h, ":") && net.ParseIP(h) == nil {
		return "", false
	}
	h = strings.ToLower(strings.TrimSuffix(h, "."))
	if h == "" {
		return "", false
	}
	return net.JoinHostPort(h, defaultDexPort), true
}

func evictCompletedBondPostsLocked() {
	for len(dexBondPosts.m) > maxDexBondPostHistory {
		oldestKey := ""
		var oldestSeq uint64 = math.MaxUint64
		for k, e := range dexBondPosts.m {
			if e.Phase != "submitting" && e.seq < oldestSeq {
				oldestKey = k
				oldestSeq = e.seq
			}
		}
		if oldestKey == "" {
			return
		}
		delete(dexBondPosts.m, oldestKey)
	}
}

// BeginDexBondPost marks a post to host as in flight. It reports false, and
// changes nothing, when host is invalid or one is already in flight.
func BeginDexBondPost(host string) bool {
	key, ok := CanonicalDexHost(host)
	if !ok {
		return false
	}
	dexBondPosts.Lock()
	defer dexBondPosts.Unlock()
	if dexBondPosts.m[key].Phase == "submitting" {
		return false
	}
	dexBondPosts.seq++
	dexBondPosts.m[key] = dexBondPostEntry{
		DexBondPost: DexBondPost{Phase: "submitting"},
		seq:         dexBondPosts.seq,
	}
	evictCompletedBondPostsLocked()
	return true
}

// EndDexBondPost records how the in-flight post to host finished.
func EndDexBondPost(host string, err error) {
	key, ok := CanonicalDexHost(host)
	if !ok {
		return
	}
	s := DexBondPost{Phase: "broadcast"}
	if err != nil {
		msg := err.Error()
		if len(msg) > maxDexBondErrorBytes {
			msg = strings.ToValidUTF8(msg[:maxDexBondErrorBytes], "")
		}
		s = DexBondPost{Phase: "error", Error: msg}
	}
	dexBondPosts.Lock()
	dexBondPosts.seq++
	dexBondPosts.m[key] = dexBondPostEntry{
		DexBondPost: s,
		seq:         dexBondPosts.seq,
	}
	evictCompletedBondPostsLocked()
	dexBondPosts.Unlock()
}

// DexBondPostState reports the most recent post to host; Phase is "none" when
// there has never been one.
func DexBondPostState(host string) DexBondPost {
	key, ok := CanonicalDexHost(host)
	if !ok {
		return DexBondPost{Phase: "none"}
	}
	dexBondPosts.Lock()
	defer dexBondPosts.Unlock()
	if s, ok := dexBondPosts.m[key]; ok {
		return s.DexBondPost
	}
	return DexBondPost{Phase: "none"}
}
