// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package alerts

import (
	"path/filepath"
	"sync"
	"testing"
)

// freshEngine starts the engine on an empty ring in a temp directory.
func freshEngine(t *testing.T) {
	t.Helper()
	prevPath := alertsPath
	dir := t.TempDir()
	alertsPath = func() string { return filepath.Join(dir, "alerts.json") }
	reset := func() {
		engOnce = sync.Once{}
		eng = nil
	}
	reset()
	t.Cleanup(func() {
		alertsPath = prevPath
		reset()
	})
	// Opt-outs come from the global config; every category starts on here.
	e := get()
	e.mu.Lock()
	e.disabled = map[Category]bool{}
	e.mu.Unlock()
}

func TestSharedWalletCatalog(t *testing.T) {
	want := map[string]struct {
		sev   Severity
		title string
	}{
		"msig_invite_received":   {SeverityInfo, "Shared wallet invitation"},
		"msig_action_needed":     {SeverityWarning, "Shared wallet needs you"},
		"msig_wallet_active":     {SeverityInfo, "Shared wallet ready"},
		"msig_payment_request":   {SeverityWarning, "Payment request to approve"},
		"msig_payment_sent":      {SeverityInfo, "Shared wallet payment sent"},
		"msig_payment_failed":    {SeverityWarning, "Shared wallet payment failed"},
		"msig_payment_expired":   {SeverityWarning, "Shared wallet payment expired"},
		"msig_payment_withdrawn": {SeverityInfo, "Payment request withdrawn"},
	}
	for code, w := range want {
		ce, ok := catalog[code]
		if !ok {
			t.Errorf("%s is not catalogued", code)
			continue
		}
		if ce.Category != CategorySharedWallet || ce.Kind != KindEvent || ce.Severity != w.sev || ce.Title != w.title {
			t.Errorf("%s is %+v, want a %s sharedwallet event titled %q", code, ce, w.sev, w.title)
		}
	}
	if !knownCategory(CategorySharedWallet) {
		t.Error("the sharedwallet category is not known")
	}
}

// A scoped event keeps its scope, and its dedupe key admits it once.
func TestEmitScoped(t *testing.T) {
	freshEngine(t)
	EmitScoped("msig_payment_request", "w1", "alice asks you to approve a payment.", "tx1|incoming")
	EmitScoped("msig_payment_request", "w1", "alice asks you to approve a payment.", "tx1|incoming")
	Emit("ticket_voted", "Ticket abc", "abc|VOTED")
	got := List()
	if len(got) != 2 {
		t.Fatalf("%d entries, want 2: %+v", len(got), got)
	}
	en := got[1]
	if en.Code != "msig_payment_request" || en.Scope != "w1" || en.Category != CategorySharedWallet ||
		en.Severity != SeverityWarning || en.Title != "Payment request to approve" || en.DedupeKey != "tx1|incoming" {
		t.Fatalf("entry %+v", en)
	}
	if got[0].Scope != "" {
		t.Fatalf("an unscoped event carries scope %q", got[0].Scope)
	}
}

// Switching the category off silences it at the source.
func TestSharedWalletCategoryCanBeSwitchedOff(t *testing.T) {
	freshEngine(t)
	e := get()
	e.mu.Lock()
	e.disabled[CategorySharedWallet] = true
	e.mu.Unlock()
	EmitScoped("msig_invite_received", "w1", "alice invited you.", "w1|invited")
	if n := len(List()); n != 0 {
		t.Fatalf("%d entries from a switched-off category", n)
	}
}
