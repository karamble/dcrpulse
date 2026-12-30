// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package services

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dcrpulse/internal/types"

	"github.com/decred/dcrd/chaincfg/v3"
)

// The fixtures under testdata/airgap were made by the device app in
// Foundation's simulator, with the simulator's default seed.
const (
	deviceDpub = "dpubZFjuaDaxDkKV4K6rQCPLk19iezuVDEmLWPBZfQjwGxPCVkiwuxAthyYormxHN1rNSMpnq1RLPHuGBKwHNNnprAzQyVNJyCp2sAgdXCNJMKU"
	deviceFp   = "6ebc8332"
)

func airgapFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "airgap", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseAccountExportFromDevice(t *testing.T) {
	want := types.AccountExportEntry{Account: 0, Dpub: deviceDpub, Name: "Default", Fp: deviceFp, Device: "Passport Prime"}
	for _, name := range []string{"account.dcracct", "account.ur"} {
		entries, _, err := parseAccountExport(airgapFixture(t, name), chaincfg.MainNetParams())
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(entries) != 1 || entries[0] != want {
			t.Fatalf("%s: got %+v, want %+v", name, entries, want)
		}
	}

	// A bare account key carries its index but no name or device.
	entries, _, err := parseAccountExport([]byte(deviceDpub), chaincfg.MainNetParams())
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0] != (types.AccountExportEntry{Dpub: deviceDpub, Fp: deviceFp}) {
		t.Fatalf("bare key: got %+v", entries)
	}
}

func TestParseAccountExportRejects(t *testing.T) {
	file := string(airgapFixture(t, "account.dcracct"))
	mainnet := chaincfg.MainNetParams()

	if _, _, err := parseAccountExport([]byte(file), chaincfg.TestNet3Params()); err == nil ||
		!strings.Contains(err.Error(), "this wallet runs on") {
		t.Fatalf("mainnet export accepted by a testnet wallet: %v", err)
	}
	tests := map[string]string{
		"another fingerprint": strings.Replace(file, deviceFp, "00000000", 1),
		"another index":       strings.Replace(file, `"index": 0`, `"index": 1`, 1),
		"another format":      strings.Replace(file, "dcr-passport-account", "accounts", 1),
		"a later version":     strings.Replace(file, `"version": 1`, `"version": 2`, 1),
		"a damaged key":       strings.Replace(file, "dpubZFjuaD", "dpubZFjuaE", 1),
		"the old balance":     "dcr=1.23\n",
	}
	for name, input := range tests {
		if _, _, err := parseAccountExport([]byte(input), mainnet); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestParseAccountExportShortensLongNames(t *testing.T) {
	long := strings.Repeat("n", 60)
	file := strings.Replace(string(airgapFixture(t, "account.dcracct")), `"name": "Default"`, `"name": "`+long+`"`, 1)
	entries, _, err := parseAccountExport([]byte(file), chaincfg.MainNetParams())
	if err != nil {
		t.Fatal(err)
	}
	if entries[0].Name != long[:accountExportMaxName] {
		t.Fatalf("name is %d characters", len(entries[0].Name))
	}
}
