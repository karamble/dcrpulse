// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestReadRawJSONRejectsNullDocument(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte("null"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadGlobalCfgAt(path); err == nil {
		t.Fatal("LoadGlobalCfgAt accepted JSON literal null")
	}
}

func TestMergeSaveAndSetMapEntryHandleNullMapKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wallet.json")
	if err := os.WriteFile(path, []byte(`{"used_vsps":null}`), 0o600); err != nil {
		t.Fatal(err)
	}
	raw, err := readRawJSON(path)
	if err != nil {
		t.Fatalf("readRawJSON: %v", err)
	}
	wc := &WalletCfg{
		path:    path,
		raw:     raw,
		dirty:   map[string]bool{},
		entries: map[string]map[string]json.RawMessage{},
	}
	if err := wc.UpsertUsedVSP(VSPMetadata{Host: "https://vsp.example", Pubkey: "pk"}); err != nil {
		t.Fatalf("UpsertUsedVSP on null map: %v", err)
	}
	if err := wc.Save(); err != nil {
		t.Fatalf("Save on null map: %v", err)
	}
	got, err := wc.UsedVSPs()
	if err != nil {
		t.Fatalf("UsedVSPs: %v", err)
	}
	if got["https://vsp.example"].Pubkey != "pk" {
		t.Fatalf("expected saved VSP entry, got %+v", got)
	}
}
