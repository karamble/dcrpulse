// Copyright (c) 2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"errors"
	"io/fs"
	"os"
	"sync"
	"sync/atomic"

	"dcrpulse/internal/config"
)

// externalCfgPath locates the global config and loadExternalCfg reads it;
// tests override them to point at a temp file and count disk loads.
var (
	externalCfgPath = config.GlobalCfgPath
	loadExternalCfg = config.LoadGlobalCfgAt
)

// externalGateDegraded is set while the settings cannot be read, so the refusal
// is logged once per episode rather than once per request.
var externalGateDegraded atomic.Bool

type externalGateSnapshot struct {
	valid   bool
	path    string
	info    fs.FileInfo
	allowed map[string]bool
}

var (
	externalGateMu    sync.Mutex
	externalGateCache externalGateSnapshot
)

// InvalidateExternalRequestsCache drops the cached external-request allowlist.
// SaveSettingsHandler calls it after persisting global settings; external edits
// are also detected via file identity, size and modification time.
func InvalidateExternalRequestsCache() {
	externalGateMu.Lock()
	externalGateCache = externalGateSnapshot{}
	externalGateMu.Unlock()
}

// loadExternalRequests reads the allowlist for path, reusing the cached map
// while the file identity, size and mtime are unchanged. Unreadable files are
// never cached so recovery is observed on the next check.
func loadExternalRequests(path string) (map[string]bool, error) {
	externalGateMu.Lock()
	defer externalGateMu.Unlock()

	fi, err := os.Stat(path)
	if err != nil {
		externalGateCache = externalGateSnapshot{}
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	if externalGateCache.valid &&
		externalGateCache.path == path &&
		os.SameFile(externalGateCache.info, fi) &&
		externalGateCache.info.Size() == fi.Size() &&
		externalGateCache.info.ModTime().Equal(fi.ModTime()) {
		return externalGateCache.allowed, nil
	}

	gc, err := loadExternalCfg(path)
	var allowed map[string]bool
	if err == nil {
		allowed, err = gc.AllowedExternalRequests()
	}
	if err != nil {
		externalGateCache = externalGateSnapshot{}
		return nil, err
	}
	externalGateCache = externalGateSnapshot{
		valid:   true,
		path:    path,
		info:    fi,
		allowed: allowed,
	}
	return allowed, nil
}

// ExternalRequestAllowed reports whether the external-request toggle name is on.
// An absent config, list or entry means on; a config or list that cannot be read
// means off, so a damaged file never turns a service back on.
func ExternalRequestAllowed(name string) bool {
	allowed, err := loadExternalRequests(externalCfgPath())
	if err != nil {
		if externalGateDegraded.CompareAndSwap(false, true) {
			settLog.Warnf("External request settings are unreadable (%v); outside services stay off until they can be read", err)
		}
		return false
	}
	if externalGateDegraded.CompareAndSwap(true, false) {
		settLog.Infof("External request settings are readable again")
	}
	v, ok := allowed[name]
	return !ok || v
}
