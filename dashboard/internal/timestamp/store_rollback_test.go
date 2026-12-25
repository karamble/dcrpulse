// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package timestamp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dcrpulse/internal/merkle"
	"dcrpulse/internal/types"
)

func TestStoreOpenFiltersNullRecordsAndCounts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "timestamps.json")
	body := `{"schemaVersion":1,"clientId":"cid","records":{"good":{"digest":"good","filename":"a.txt","status":"pending"},"bad":null}}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	total, byStatus := s.Counts()
	if total != 1 || byStatus[StatusPending] != 1 {
		t.Fatalf("Counts() = (%d, %v), want (1, pending=1)", total, byStatus)
	}
}

func TestStoreUpdateRollsBackOnSaveFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "timestamps.json")
	s, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	if err := s.Create(&Record{Digest: "d1", Filename: "orig.txt", Status: StatusSubmitted}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	// Replace the file path's parent with a regular file so saveLocked fails.
	blocker := filepath.Join(t.TempDir(), "notadir")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.path = filepath.Join(blocker, "timestamps.json")
	s.mu.Unlock()

	if err := s.Update("d1", func(r *Record) error {
		r.Title = "mutated"
		return nil
	}); err == nil {
		t.Fatal("Update succeeded despite unwriteable path")
	}
	got, err := s.Get("d1")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Title != "" {
		t.Fatalf("in-memory record mutated despite failed save: Title=%q", got.Title)
	}
	if err := s.Delete("d1"); err == nil {
		t.Fatal("Delete succeeded despite unwriteable path")
	}
	if _, err := s.Get("d1"); err != nil {
		t.Fatalf("Delete removed record from RAM despite failed save: %v", err)
	}
}

func TestCanApplyAnchoredRejectsUncheckedFullNode(t *testing.T) {
	leaf := sha256.Sum256([]byte("unchecked"))
	br := merkle.AuthPath([]*[sha256.Size]byte{&leaf}, &leaf)
	root, err := merkle.VerifyAuthPath(br)
	if err != nil {
		t.Fatal(err)
	}
	path, err := json.Marshal(br)
	if err != nil {
		t.Fatal(err)
	}
	digest, rootHex := hex.EncodeToString(leaf[:]), hex.EncodeToString(root[:])
	txID := strings.Repeat("cd", sha256.Size)

	prev := fetchAnchorTx
	fetchAnchorTx = func(context.Context, string) (*types.TransactionDetail, error) {
		return nil, errors.New("dcrd unreachable")
	}
	t.Cleanup(func() { fetchAnchorTx = prev })

	v := ValidateProof(context.Background(), digest, rootHex, path, txID)
	if !v.OfflineProofValid() {
		t.Fatalf("expected valid offline proof, got %+v", v)
	}
	if v.CanApplyAnchored() {
		t.Fatalf("CanApplyAnchored() = true when full-node dcrd lookup failed (chainChecked=%v)", v.chainChecked)
	}
}
