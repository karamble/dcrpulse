// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package auth

import (
	"testing"
)

func TestInitNullOrCredentialLessEnabledLocks(t *testing.T) {
	for name, doc := range map[string]string{
		"auth_enabled null":         `{"auth_enabled":null}`,
		"auth_password_hash null":   `{"auth_password_hash":null}`,
		"enabled without hash":      `{"auth_enabled":true}`,
		"enabled with empty secret": `{"auth_enabled":true,"auth_password_hash":"","auth_session_secret":""}`,
	} {
		t.Run(name, func(t *testing.T) {
			pointAt(t, tempCfg(t, doc))
			requireLocked(t, Init())
		})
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
