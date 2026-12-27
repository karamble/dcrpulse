// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package handlers

import (
	"encoding/base64"
	"testing"
)

func TestFileOrText(t *testing.T) {
	file := base64.StdEncoding.EncodeToString([]byte{0x87, 0x03})
	tests := []struct {
		name, fileB64, text string
		want                string
		refused             bool
	}{
		{"a file", file, "", "\x87\x03", false},
		{"a file wins over text", " " + file + " ", "UR:DCR-ACCOUNT/AB", "\x87\x03", false},
		{"a pasted code", "", "  UR:DCR-ACCOUNT/AB\n", "UR:DCR-ACCOUNT/AB", false},
		{"nothing", " ", " ", "", true},
		{"a file that is not base64", "***", "UR:DCR-ACCOUNT/AB", "", true},
	}
	for _, tc := range tests {
		got, err := fileOrText(tc.fileB64, tc.text)
		if (err != nil) != tc.refused || string(got) != tc.want {
			t.Errorf("%s: got %q, %v", tc.name, got, err)
		}
	}
}
