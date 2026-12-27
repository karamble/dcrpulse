// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package handlers

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dcrpulse/internal/services"
	"dcrpulse/internal/types"
)

func scanFrame(t *testing.T, imageB64 string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(types.ScanFrameRequest{ImageB64: imageB64})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	AirgapScanFrameHandler(rec, httptest.NewRequest(http.MethodPost, "/api/wallet/airgap/scan-frame", strings.NewReader(string(body))))
	return rec
}

func TestScanFrameReturnsTheCodeOnAPicture(t *testing.T) {
	picture, err := os.ReadFile(filepath.Join("testdata", "airgap", "account-qr.png"))
	if err != nil {
		t.Fatal(err)
	}
	rec := scanFrame(t, base64.StdEncoding.EncodeToString(picture))
	var got types.ScanFrameResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("got %d %q", rec.Code, rec.Body.String())
	}
	if !strings.HasPrefix(got.Text, "UR:DCR-ACCOUNT/") {
		t.Fatalf("read %q", got.Text)
	}
}

func TestScanFrameRefusals(t *testing.T) {
	tests := map[string]string{
		"no picture":          "",
		"not base64":          "***",
		"text":                base64.StdEncoding.EncodeToString([]byte("UR:DCR-ACCOUNT/ABCD")),
		"a picture too large": strings.Repeat("A", base64.StdEncoding.EncodedLen(services.MaxQRImageBytes)+4),
	}
	for name, input := range tests {
		if rec := scanFrame(t, input); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: got %d %q", name, rec.Code, rec.Body.String())
		}
	}
}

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
