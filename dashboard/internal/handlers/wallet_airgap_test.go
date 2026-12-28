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

func urProgress(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	AirgapURProgressHandler(rec, httptest.NewRequest(http.MethodPost, "/api/wallet/airgap/ur-progress", strings.NewReader(body)))
	return rec
}

func TestURProgressAnswersForScannedFrames(t *testing.T) {
	stream, err := os.ReadFile(filepath.Join("testdata", "airgap", "net-signed-stream.txt"))
	if err != nil {
		t.Fatal(err)
	}
	frames := strings.Fields(string(stream))
	ask := func(parts []string) types.URProgressResponse {
		body, _ := json.Marshal(types.URProgressRequest{Parts: parts})
		rec := urProgress(t, string(body))
		var got types.URProgressResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("got %d %q", rec.Code, rec.Body.String())
		}
		return got
	}
	if got := ask(frames[:1]); got.Complete || got.Fraction <= 0 || got.Fraction >= 1 {
		t.Fatalf("one frame: %+v", got)
	}
	if got := ask(frames); !got.Complete || got.Fraction != 1 {
		t.Fatalf("all frames: %+v", got)
	}
	for name, body := range map[string]string{
		"no codes":      `{"parts":[]}`,
		"not a UR code": `{"parts":["hello"]}`,
		"not JSON":      `parts`,
	} {
		if rec := urProgress(t, body); rec.Code != http.StatusBadRequest {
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
