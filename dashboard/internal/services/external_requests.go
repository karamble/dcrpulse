// Copyright (c) 2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"os"
	"sync"
	"sync/atomic"
	"time"

	"dcrpulse/internal/config"
)

// externalCfgPath locates the global config; tests point it at a temp file.
var externalCfgPath = config.GlobalCfgPath

// externalGateDegraded is set while the settings cannot be read, so the refusal
// is logged once per episode rather than once per request.
var externalGateDegraded atomic.Bool

var externalGateCache struct {
	mu          sync.RWMutex
	valid       bool
	path        string
	mtime       time.Time
	size        int64
	allowed     map[string]bool
	cachedExist bool
}

// ExternalRequestAllowed reports whether the external-request toggle name is on.
// An absent config, list or entry means on; a config or list that cannot be read
// means off, so a damaged file never turns a service back on.
func ExternalRequestAllowed(name string) bool {
	path := externalCfgPath()
	fi, statErr := os.Stat(path)
	if statErr == nil {
		externalGateCache.mu.RLock()
		hit := externalGateCache.valid && externalGateCache.cachedExist &&
			externalGateCache.path == path &&
			externalGateCache.size == fi.Size() &&
			externalGateCache.mtime.Equal(fi.ModTime()) &&
			time.Since(fi.ModTime()) >= time.Second
		if hit {
			v, ok := externalGateCache.allowed[name]
			externalGateCache.mu.RUnlock()
			return !ok || v
		}
		externalGateCache.mu.RUnlock()
	}

	gc, err := config.LoadGlobalCfgAt(path)
	var allowed map[string]bool
	if err == nil {
		allowed, err = gc.AllowedExternalRequests()
	}
	if err != nil {
		externalGateCache.mu.Lock()
		externalGateCache.valid = false
		externalGateCache.mu.Unlock()
		if externalGateDegraded.CompareAndSwap(false, true) {
			settLog.Warnf("External request settings are unreadable (%v); outside services stay off until they can be read", err)
		}
		return false
	}
	if externalGateDegraded.CompareAndSwap(true, false) {
		settLog.Infof("External request settings are readable again")
	}
	externalGateCache.mu.Lock()
	externalGateCache.valid = true
	externalGateCache.path = path
	externalGateCache.allowed = allowed
	if statErr == nil {
		externalGateCache.cachedExist = true
		externalGateCache.mtime = fi.ModTime()
		externalGateCache.size = fi.Size()
	} else {
		externalGateCache.cachedExist = false
	}
	externalGateCache.mu.Unlock()

	v, ok := allowed[name]
	return !ok || v
}
