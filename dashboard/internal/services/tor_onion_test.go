// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"errors"
	"testing"

	chainjson "github.com/decred/dcrd/rpc/jsonrpc/types/v4"
)

func TestOnionSupport(t *testing.T) {
	yes, no := true, false
	tests := []struct {
		name string
		info *chainjson.GetNetworkInfoResult
		err  error
		want *bool
	}{
		{"dcrd not reachable", nil, errors.New("connection refused"), nil},
		{"no answer", nil, nil, nil},
		{"dcrd 2.1", &chainjson.GetNetworkInfoResult{ProtocolVersion: 11}, nil, &no},
		{"dcrd 2.2", &chainjson.GetNetworkInfoResult{ProtocolVersion: 12}, nil, &yes},
		{"later dcrd", &chainjson.GetNetworkInfoResult{ProtocolVersion: 13}, nil, &yes},
		{"negative version", &chainjson.GetNetworkInfoResult{ProtocolVersion: -1}, nil, &no},
	}
	for _, tc := range tests {
		got := onionSupport(tc.info, tc.err)
		switch {
		case tc.want == nil && got != nil:
			t.Errorf("%s: got %v, want unknown", tc.name, *got)
		case tc.want != nil && got == nil:
			t.Errorf("%s: got unknown, want %v", tc.name, *tc.want)
		case tc.want != nil && *got != *tc.want:
			t.Errorf("%s: got %v, want %v", tc.name, *got, *tc.want)
		}
	}
}
