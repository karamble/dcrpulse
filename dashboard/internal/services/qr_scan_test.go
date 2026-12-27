// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"strings"
	"testing"
)

// The pictures under testdata/airgap/qr are screenshots of the device app in
// Foundation's simulator; two of them were rotated or dimmed afterwards.
func TestDecodeQRImageReadsDeviceScreens(t *testing.T) {
	text, err := DecodeQRImage(airgapFixture(t, "qr/account.png"))
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.TrimSpace(string(airgapFixture(t, "account.ur"))); text != want {
		t.Fatalf("account screen reads %q", text)
	}

	text, err = DecodeQRImage(airgapFixture(t, "qr/signature-dim.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.TrimSpace(string(airgapFixture(t, "message-signature.ur"))); text != want {
		t.Fatalf("signature screen reads %q", text)
	}

	// One frame of the signed transaction series of send.dcrtx.
	text, err = DecodeQRImage(airgapFixture(t, "qr/signed-rotated.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	frames := strings.Fields(string(airgapFixture(t, "send-signed-frames.txt")))
	found := false
	for _, f := range frames {
		found = found || f == text
	}
	if !found {
		t.Fatalf("signed screen reads %q, not a frame of the series", text)
	}
}

func TestDecodeQRImageWithoutACode(t *testing.T) {
	text, err := DecodeQRImage(airgapFixture(t, "qr/no-code.png"))
	if err != nil || text != "" {
		t.Fatalf("a screen without a code reads %q (%v)", text, err)
	}
}

func TestDecodeQRImageRefusals(t *testing.T) {
	var big bytes.Buffer
	if err := png.Encode(&big, image.NewGray(image.Rect(0, 0, maxQRImageSide+1, 8))); err != nil {
		t.Fatal(err)
	}
	// A readable picture with padding behind it: only the size limit refuses it.
	padded := append(airgapFixture(t, "qr/account.png"), make([]byte, MaxQRImageBytes)...)
	tests := map[string][]byte{
		"nothing":            nil,
		"text":               []byte("UR:DCR-ACCOUNT/ABCD"),
		"a truncated PNG":    airgapFixture(t, "qr/account.png")[:400],
		"a picture too wide": big.Bytes(),
		"a file too large":   padded,
	}
	for name, data := range tests {
		if _, err := DecodeQRImage(data); !errors.Is(err, ErrNotAnImage) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
