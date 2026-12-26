// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package auth

import (
	"encoding/json"
	"net/http"
	"os"
	"testing"
)

func TestInitNullValueLocks(t *testing.T) {
	for name, doc := range map[string]string{
		"auth_password_hash null":   `{"auth_password_hash":null}`,
		"auth_session_secret null":  `{"auth_session_secret":null}`,
		"auth_setup_dismissed null": `{"auth_setup_dismissed":null}`,
	} {
		t.Run(name, func(t *testing.T) {
			pointAt(t, tempCfg(t, doc))
			requireLocked(t, Init())
		})
	}
}

// Configs written by earlier versions carry an auth_enabled key. It is not read:
// whatever it holds, it neither enables the gate nor locks the dashboard.
func TestInitLeftoverEnabledKeyIsIgnored(t *testing.T) {
	for name, doc := range map[string]string{
		"true":        `{"auth_enabled":true}`,
		"false":       `{"auth_enabled":false}`,
		"wrong type":  `{"auth_enabled":"yes"}`,
		"null":        `{"auth_enabled":null}`,
		"with blanks": `{"auth_enabled":true,"auth_password_hash":"","auth_session_secret":""}`,
	} {
		t.Run(name, func(t *testing.T) {
			pointAt(t, tempCfg(t, doc))
			if err := Init(); err != nil {
				t.Fatalf("Init: %v", err)
			}
			requireOpen(t)
		})
	}
}

// A stored password is in effect whatever a leftover auth_enabled key says, and
// the dashboard does not write that key.
func TestStoredPasswordIsTheOnlySwitch(t *testing.T) {
	path := tempCfg(t, `{}`)
	pointAt(t, path)
	if err := Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := Setup("stored-pass"); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	readDoc := func() map[string]json.RawMessage {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]json.RawMessage
		if err := json.Unmarshal(data, &doc); err != nil {
			t.Fatal(err)
		}
		return doc
	}
	doc := readDoc()
	if _, ok := doc["auth_enabled"]; ok {
		t.Fatal("Setup wrote an auth_enabled key")
	}
	doc["auth_enabled"] = json.RawMessage("false")
	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, out, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := Init(); err != nil {
		t.Fatalf("Init with a leftover key: %v", err)
	}
	if Locked() {
		t.Fatal("the gate is locked, want the password in effect")
	}
	if !Enabled() {
		t.Fatal("a stored password is not in effect next to auth_enabled false")
	}
	if rec := gate(t, http.MethodGet, "/api/wallet/status"); rec.Code == http.StatusTeapot {
		t.Fatal("a request without a session got through")
	}
	if ok, _ := Verify("stored-pass"); !ok {
		t.Fatal("the stored password was not accepted")
	}

	if err := Disable("stored-pass"); err != nil {
		t.Fatalf("Disable: %v", err)
	}
	if Enabled() || Configured() {
		t.Fatal("the gate is still on after Disable")
	}
	if err := Init(); err != nil {
		t.Fatalf("Init after Disable: %v", err)
	}
	requireOpen(t)
}

func TestChangeFailsIfDisabledConcurrently(t *testing.T) {
	pointAt(t, tempCfg(t, `{}`))
	if err := Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := Setup("initial-pass"); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	if err := Disable("initial-pass"); err != nil {
		t.Fatalf("Disable: %v", err)
	}
	if err := Change("initial-pass", "new-pass"); err == nil {
		t.Fatal("Change succeeded after Disable")
	}
	if Enabled() || Configured() {
		t.Fatal("gate became enabled/configured after Disable + rejected Change")
	}
}
