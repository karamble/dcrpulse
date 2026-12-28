// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/karamble/dcrairgap/ur"
)

// net-signed-stream.txt holds five frames of the endless stream the device
// showed for net.dcrtx, all numbered above its two parts.
func TestURProgressFollowsTheDeviceStream(t *testing.T) {
	frames := strings.Fields(string(airgapFixture(t, "net-signed-stream.txt")))
	fraction, complete, err := URProgress(frames[:1])
	if err != nil || complete || fraction <= 0 || fraction >= 1 {
		t.Fatalf("one frame: fraction %v, complete %v, err %v", fraction, complete, err)
	}
	fraction, complete, err = URProgress(frames)
	if err != nil || !complete || fraction != 1 {
		t.Fatalf("all frames: fraction %v, complete %v, err %v", fraction, complete, err)
	}
	// A frame shown twice adds nothing.
	if _, complete, err = URProgress([]string{frames[0], frames[0], frames[0]}); err != nil || complete {
		t.Fatalf("one frame three times: complete %v, err %v", complete, err)
	}
	fraction, complete, err = URProgress([]string{strings.TrimSpace(string(airgapFixture(t, "account.ur")))})
	if err != nil || !complete || fraction != 1 {
		t.Fatalf("single code: fraction %v, complete %v, err %v", fraction, complete, err)
	}
}

func TestURProgressRefusals(t *testing.T) {
	frames := strings.Fields(string(airgapFixture(t, "net-signed-stream.txt")))
	other := strings.Fields(string(airgapFixture(t, "send-signed-frames.txt")))
	// One frame over and over is harmless, so only the count refuses it.
	tooMany := make([]string, MaxURProgressParts+1)
	for i := range tooMany {
		tooMany[i] = frames[0]
	}
	tests := map[string][]string{
		"nothing":        nil,
		"too many codes": tooMany,
		// A valid code on its own, refused only for its length.
		"a code too long": {ur.Encode("dcr-signed-tx", make([]byte, maxURCodeLen/2))},
		"two series":      {frames[0], other[0]},
		"not a UR code":   {"hello"},
		"a damaged frame": {frames[0][:len(frames[0])-2] + "AE"},
		"another type":    {frames[0], strings.Replace(frames[1], "DCR-SIGNED-TX", "DCR-SIGNATURE", 1)},
	}
	for name, parts := range tests {
		if _, _, err := URProgress(parts); !errors.Is(err, ErrURParts) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// The largest question is still answered.
	most := make([]string, MaxURProgressParts)
	for i := range most {
		most[i] = frames[0]
	}
	if _, _, err := URProgress(most); err != nil {
		t.Errorf("the most codes allowed: %v", err)
	}
}

func TestSignedTransactionFromTheDeviceStream(t *testing.T) {
	stream := airgapFixture(t, "net-signed-stream.txt")
	txBytes, tx, err := ParseSignedTransaction(stream)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(txBytes, airgapFixture(t, "net-signed.dcrtx")) {
		t.Fatal("the stream gives another transaction than the device's file")
	}
	if err := CheckSignedAgainstRequest(airgapFixture(t, "net.dcrtx"), tx); err != nil {
		t.Fatal(err)
	}
	if err := CheckSignedAgainstRequest(airgapFixture(t, "send.dcrtx"), tx); !errors.Is(err, ErrSignedTxMismatch) {
		t.Fatalf("another request: %v", err)
	}
	// The screen of one frame of that stream, as the hardened app draws it.
	text, err := DecodeQRImage(airgapFixture(t, "qr/signed-fountain.png"))
	if err != nil || text != strings.Fields(string(stream))[0] {
		t.Fatalf("screen reads %.40q (%v)", text, err)
	}
}
