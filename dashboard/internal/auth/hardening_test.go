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
		"auth_enabled null":       `{"auth_enabled":null}`,
		"auth_password_hash null": `{"auth_password_hash":null}`,
	} {
		t.Run(name, func(t *testing.T) {
			pointAt(t, tempCfg(t, doc))
			requireLocked(t, Init())
		})
	}
}

// The enabled flag without a stored password enables nothing and locks nothing.
func TestInitEnabledFlagWithoutPasswordStaysOpen(t *testing.T) {
	for name, doc := range map[string]string{
		"flag only":              `{"auth_enabled":true}`,
		"flag with empty fields": `{"auth_enabled":true,"auth_password_hash":"","auth_session_secret":""}`,
	} {
		t.Run(name, func(t *testing.T) {
			pointAt(t, tempCfg(t, doc))
			if err := Init(); err != nil {
				t.Fatalf("Init: %v", err)
			}
			requireOpen(t)
			if !EnabledFlagWithoutPassword() {
				t.Fatal("the stray enabled flag was not reported")
			}
		})
	}
}

// A stored password is in effect whatever the flag says.
func TestInitStoredPasswordDecides(t *testing.T) {
	path := tempCfg(t, `{}`)
	pointAt(t, path)
	if err := Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := Setup("stored-pass"); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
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
		t.Fatalf("Init with the flag off: %v", err)
	}
	if Locked() {
		t.Fatal("the gate is locked, want the password in effect")
	}
	if !Enabled() {
		t.Fatal("a stored password is not in effect while the flag is off")
	}
	if EnabledFlagWithoutPassword() {
		t.Fatal("a stray enabled flag was reported while the flag is off")
	}
	if rec := gate(t, http.MethodGet, "/api/wallet/status"); rec.Code == http.StatusTeapot {
		t.Fatal("a request without a session got through")
	}
	if ok, _ := Verify("stored-pass"); !ok {
		t.Fatal("the stored password was not accepted")
	}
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
