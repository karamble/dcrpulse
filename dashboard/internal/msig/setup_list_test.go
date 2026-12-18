// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package msig

import (
	"testing"
	"time"
)

// putRecord stores a bare record in the given status, created at createdAt.
func putRecord(t *testing.T, s *Store, status, transport string, createdAt time.Time) string {
	t.Helper()
	id, err := NewID()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.PutWallet(&WalletRecord{
		TempID: id, Label: "shared", M: 2, N: 2, Network: "simnet",
		Role: RoleInitiator, Status: status, Transport: transport,
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateWallet(id, func(r *WalletRecord) error {
		r.CreatedAt = createdAt.Unix()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestSetupDeadlineIsWhatTheSweepExpiresOn(t *testing.T) {
	h := newHsHarness(t, "alice")
	s := h.store("alice")
	now := time.Now()
	for _, c := range []struct {
		transport string
		ttl       time.Duration
	}{{"", roundExpiry}, {TransportManual, manualRoundExpiry}} {
		overdue := putRecord(t, s, StatusInviting, c.transport, now.Add(-c.ttl-time.Minute))
		due := putRecord(t, s, StatusInviting, c.transport, now.Add(-c.ttl+time.Minute))

		rec, _ := s.Wallet(due)
		deadline, ok := SetupDeadline(rec)
		if !ok {
			t.Fatalf("transport %q: no deadline for a setup in progress", c.transport)
		}
		if want := time.Unix(rec.CreatedAt, 0).Add(c.ttl); !deadline.Equal(want) {
			t.Errorf("transport %q: deadline %v, want %v", c.transport, deadline, want)
		}

		expireStaleRounds(s)
		if rec, _ := s.Wallet(overdue); rec.Status != StatusFailed {
			t.Errorf("transport %q: overdue setup is %s, want failed", c.transport, rec.Status)
		}
		if rec, _ := s.Wallet(due); rec.Status != StatusInviting {
			t.Errorf("transport %q: setup before its deadline is %s, want inviting", c.transport, rec.Status)
		}
	}
}

func TestSetupDeadlineOnlyWhileTheClockCanEndIt(t *testing.T) {
	h := newHsHarness(t, "alice")
	s := h.store("alice")
	now := time.Now()
	for _, status := range []string{StatusInviting, StatusInvited, StatusAccepted, StatusReviewing, StatusConfirming} {
		rec, _ := s.Wallet(putRecord(t, s, status, "", now))
		if _, ok := SetupDeadline(rec); !ok {
			t.Errorf("%s has no deadline, want one", status)
		}
	}
	for _, status := range []string{StatusActivating, StatusAttested, StatusPendingImport, StatusActive, StatusFailed, StatusDeclined} {
		rec, _ := s.Wallet(putRecord(t, s, status, "", now.Add(-roundExpiry-time.Hour)))
		if d, ok := SetupDeadline(rec); ok {
			t.Errorf("%s has deadline %v, want none", status, d)
		}
	}
}

func TestSetHiddenOnlyClearsEndedSetups(t *testing.T) {
	h := newHsHarness(t, "alice")
	s := h.store("alice")
	now := time.Now()
	for _, status := range []string{StatusActive, StatusInviting, StatusConfirming, StatusActivating} {
		id := putRecord(t, s, status, "", now)
		if err := SetHidden(h.ctx, id, true); err == nil {
			t.Errorf("%s record was cleared from the list", status)
		}
		if rec, _ := s.Wallet(id); rec.Hidden {
			t.Errorf("%s record is hidden after a refused clear", status)
		}
	}
}

func TestSetHiddenPersistsAndRestores(t *testing.T) {
	h := newHsHarness(t, "alice")
	s := h.store("alice")
	now := time.Now()
	for _, status := range []string{StatusFailed, StatusDeclined} {
		id := putRecord(t, s, status, "", now)
		if err := SetHidden(h.ctx, id, true); err != nil {
			t.Fatalf("clear %s record: %v", status, err)
		}
		reopened, err := openStore(s.path, s.walletName)
		if err != nil {
			t.Fatal(err)
		}
		if rec, _ := reopened.Wallet(id); !rec.Hidden {
			t.Errorf("%s record lost its hidden flag on reopening the store", status)
		}
		if err := SetHidden(h.ctx, id, false); err != nil {
			t.Fatalf("restore %s record: %v", status, err)
		}
		reopened, err = openStore(s.path, s.walletName)
		if err != nil {
			t.Fatal(err)
		}
		if rec, _ := reopened.Wallet(id); rec.Hidden {
			t.Errorf("%s record still hidden after restoring it", status)
		}
	}
}

func TestPendingNamesTheTransport(t *testing.T) {
	h := newHsHarness(t, "alice")
	s := h.store("alice")
	manual := putRecord(t, s, StatusInvited, TransportManual, time.Now())
	relay := putRecord(t, s, StatusInvited, "", time.Now())
	items, err := Pending(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, it := range items {
		got[it.TempID] = it.Transport
	}
	if got[manual] != TransportManual || got[relay] != "" {
		t.Errorf("transports %v, want %s manual and %s relay", got, manual, relay)
	}
}
