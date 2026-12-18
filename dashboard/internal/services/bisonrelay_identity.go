// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"dcrpulse/internal/rpc"
)

// LocalBRUID returns the active wallet's Bison Relay identity as hex.
func LocalBRUID(ctx context.Context) (string, error) {
	raw, err := rpc.BrclientdUserPublicIdentity(ctx)
	if err != nil {
		return "", err
	}
	return decodeLocalIdentity(raw)
}

// decodeLocalIdentity reads the 32-byte identity out of brclientd's
// public-identity answer.
func decodeLocalIdentity(raw json.RawMessage) (string, error) {
	var id struct {
		Identity string `json:"identity"`
	}
	if err := json.Unmarshal(raw, &id); err != nil {
		return "", err
	}
	b, err := base64.StdEncoding.DecodeString(id.Identity)
	if err != nil || len(b) != 32 {
		return "", fmt.Errorf("malformed local BR identity")
	}
	return hex.EncodeToString(b), nil
}
