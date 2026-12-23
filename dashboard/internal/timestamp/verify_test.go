// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package timestamp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"dcrpulse/internal/merkle"
	"dcrpulse/internal/types"
)

func TestVerifyAuthPathValidBranch(t *testing.T) {
	leaves := make([]*[sha256.Size]byte, 5)
	for i := range leaves {
		h := sha256.Sum256([]byte{byte(i)})
		leaves[i] = &h
	}
	br := merkle.AuthPath(leaves, leaves[3])
	want, err := merkle.VerifyAuthPath(br)
	if err != nil {
		t.Fatalf("upstream: %v", err)
	}
	got, matched, err := verifyAuthPath(br)
	if err != nil || *got != *want {
		t.Fatalf("got %x, %v; want %x", got, err, want)
	}
	if len(matched) != 1 || matched[0] != *leaves[3] {
		t.Fatalf("matched leaves = %x, want [%x]", matched, *leaves[3])
	}
}

func TestVerifyAuthPathMalformedBranch(t *testing.T) {
	h := sha256.Sum256([]byte("leaf"))
	for _, br := range []*merkle.Branch{
		{NumLeaves: 4, Hashes: [][sha256.Size]byte{h}},
		{NumLeaves: 8, Hashes: [][sha256.Size]byte{h}, Flags: []byte{0xff}},
	} {
		root, matched, err := verifyAuthPath(br)
		if root != nil || matched != nil || err == nil || err.Error() != "malformed merkle path" {
			t.Fatalf("leaves %d: got %x, %x, %v", br.NumLeaves, root, matched, err)
		}
	}
}

func TestValidateProofChecksMatchedLeavesOnly(t *testing.T) {
	leaves := make([]*[sha256.Size]byte, 5)
	for i := range leaves {
		h := sha256.Sum256([]byte{byte(i)})
		leaves[i] = &h
	}
	br := merkle.AuthPath(leaves, leaves[3])
	root, err := merkle.VerifyAuthPath(br)
	if err != nil {
		t.Fatalf("upstream: %v", err)
	}
	path, err := json.Marshal(br)
	if err != nil {
		t.Fatal(err)
	}
	rootHex := hex.EncodeToString(root[:])

	// Matched leaf passes steps 1-3 (step 4 fails cleanly on invalid txid).
	v := ValidateProof(context.Background(), hex.EncodeToString(leaves[3][:]), rootHex, path, "not-a-txid")
	if !v.MerklePathValid || !v.DigestInTree || !v.RootMatches {
		t.Fatalf("matched leaf: got %+v, want path/digest/root true", v)
	}

	// Every other hash carried in br.Hashes (unmatched sibling leaf and
	// internal subtree hashes) must not satisfy DigestInTree.
	otherCount := 0
	for _, h := range br.Hashes {
		if h == *leaves[3] {
			continue
		}
		otherCount++
		v := ValidateProof(context.Background(), hex.EncodeToString(h[:]), rootHex, path, "not-a-txid")
		if !v.MerklePathValid || !v.RootMatches {
			t.Fatalf("branch hash %x: path/root unexpectedly failed: %+v", h, v)
		}
		if v.DigestInTree {
			t.Fatalf("non-matched branch hash %x accepted as DigestInTree", h)
		}
	}
	if otherCount < 2 {
		t.Fatalf("expected sibling + internal hashes in 5-leaf branch, saw %d", otherCount)
	}

	// A degenerate zero-flag branch carrying only the root itself resolves to
	// root but matches no leaves.
	rootOnly, err := json.Marshal(merkle.Branch{
		NumLeaves: 5,
		Hashes:    [][sha256.Size]byte{*root},
		Flags:     []byte{0x00},
	})
	if err != nil {
		t.Fatal(err)
	}
	v = ValidateProof(context.Background(), rootHex, rootHex, rootOnly, "not-a-txid")
	if !v.MerklePathValid || !v.RootMatches || v.DigestInTree {
		t.Fatalf("zero-flag root-only branch: got %+v, want DigestInTree=false", v)
	}

	// Single-leaf tree: valid matched leaf succeeds, zero-flag fails.
	single := merkle.AuthPath(leaves[:1], leaves[0])
	singlePath, err := json.Marshal(single)
	if err != nil {
		t.Fatal(err)
	}
	leaf0Hex := hex.EncodeToString(leaves[0][:])
	v = ValidateProof(context.Background(), leaf0Hex, leaf0Hex, singlePath, "not-a-txid")
	if !v.MerklePathValid || !v.DigestInTree || !v.RootMatches {
		t.Fatalf("single-leaf valid: got %+v", v)
	}
	singleZeroFlag, err := json.Marshal(merkle.Branch{
		NumLeaves: 1,
		Hashes:    [][sha256.Size]byte{*leaves[0]},
		Flags:     []byte{0x00},
	})
	if err != nil {
		t.Fatal(err)
	}
	v = ValidateProof(context.Background(), leaf0Hex, leaf0Hex, singleZeroFlag, "not-a-txid")
	if v.DigestInTree {
		t.Fatalf("single-leaf zero-flag branch accepted as DigestInTree: %+v", v)
	}
}

func TestValidateProofMalformedPath(t *testing.T) {
	h := sha256.Sum256([]byte("leaf"))
	path, err := json.Marshal(merkle.Branch{NumLeaves: 4, Hashes: [][sha256.Size]byte{h}})
	if err != nil {
		t.Fatal(err)
	}
	v := ValidateProof(context.Background(), "ab", "cd", path, "ef")
	if v.MerklePathValid || !strings.Contains(v.Note, "malformed merkle path") {
		t.Fatalf("validation = %+v", v)
	}
}

func TestApplyResultRefusesUnverifiedAnchoredTransition(t *testing.T) {
	leaves := make([]*[sha256.Size]byte, 4)
	for i := range leaves {
		h := sha256.Sum256([]byte{byte(0x40 + i)})
		leaves[i] = &h
	}
	br := merkle.AuthPath(leaves, leaves[2])
	root, err := merkle.VerifyAuthPath(br)
	if err != nil {
		t.Fatal(err)
	}
	validPath, err := json.Marshal(br)
	if err != nil {
		t.Fatal(err)
	}
	otherPath, err := json.Marshal(merkle.AuthPath(leaves, leaves[0]))
	if err != nil {
		t.Fatal(err)
	}

	digest := hex.EncodeToString(leaves[2][:])
	rootHex := hex.EncodeToString(root[:])
	validTxID := strings.Repeat("ab", 32)
	zeroTxID := strings.Repeat("0", 64)
	otherRootHex := hex.EncodeToString(leaves[0][:])

	store, err := OpenStore(filepath.Join(t.TempDir(), "timestamps.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Create(&Record{
		Digest:   digest,
		Filename: "doc.pdf",
		FileSize: 123,
		Status:   StatusAwaiting,
	}); err != nil {
		t.Fatal(err)
	}

	badResults := []struct {
		name string
		res  DigestResult
	}{
		{"malformed txid", DigestResult{State: StateAnchored, AnchorTime: 1700000000, TxID: "bad", MerkleRoot: rootHex, MerklePath: validPath}},
		{"all-zero txid", DigestResult{State: StateAnchored, AnchorTime: 1700000000, TxID: zeroTxID, MerkleRoot: rootHex, MerklePath: validPath}},
		{"empty merkle path", DigestResult{State: StateAnchored, AnchorTime: 1700000000, TxID: validTxID, MerkleRoot: rootHex}},
		{"unmatched leaf path", DigestResult{State: StateAnchored, AnchorTime: 1700000000, TxID: validTxID, MerkleRoot: rootHex, MerklePath: otherPath}},
		{"mismatched merkle root", DigestResult{State: StateAnchored, AnchorTime: 1700000000, TxID: validTxID, MerkleRoot: otherRootHex, MerklePath: validPath}},
	}
	for _, tc := range badResults {
		ApplyResult(store, digest, tc.res)
		rec, err := store.Get(digest)
		if err != nil {
			t.Fatal(err)
		}
		if rec.Status == StatusAnchored {
			t.Fatalf("%s promoted record to terminal StatusAnchored without valid proof", tc.name)
		}
		if len(store.PendingDigests()) != 1 {
			t.Fatalf("%s dropped record from PendingDigests()", tc.name)
		}
	}

	ApplyResult(store, digest, DigestResult{
		State:      StateAnchored,
		AnchorTime: 1700000000,
		TxID:       validTxID,
		MerkleRoot: rootHex,
		MerklePath: validPath,
	})
	rec, err := store.Get(digest)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Status != StatusAnchored || len(store.PendingDigests()) != 0 {
		t.Fatalf("valid anchored proof did not promote record: status=%s pending=%v", rec.Status, store.PendingDigests())
	}
}

// A root carried by a transaction that is still in the mempool is not anchored
// on chain, so the record it belongs to may not become anchored either.
func TestValidateProofNeedsTheAnchorTxInABlock(t *testing.T) {
	leaf := sha256.Sum256([]byte("anchored"))
	br := merkle.AuthPath([]*[sha256.Size]byte{&leaf}, &leaf)
	root, err := merkle.VerifyAuthPath(br)
	if err != nil {
		t.Fatalf("upstream: %v", err)
	}
	path, err := json.Marshal(br)
	if err != nil {
		t.Fatal(err)
	}
	digest, rootHex := hex.EncodeToString(leaf[:]), hex.EncodeToString(root[:])
	txID := strings.Repeat("ab", sha256.Size)

	anchorTx := func(height int64, script string) *types.TransactionDetail {
		tx := &types.TransactionDetail{Outputs: []types.TxOutput{{ScriptPubKey: types.Script{Type: "nulldata", Hex: script}}}}
		tx.BlockHeight = height
		return tx
	}
	prev := fetchAnchorTx
	t.Cleanup(func() { fetchAnchorTx = prev })

	for name, tc := range map[string]struct {
		tx       *types.TransactionDetail
		onChain  bool
		canApply bool
	}{
		"in a block":       {anchorTx(1000, "6a20"+rootHex), true, true},
		"in the mempool":   {anchorTx(0, "6a20"+rootHex), false, false},
		"other root mined": {anchorTx(1000, "6a20"+strings.Repeat("00", sha256.Size)), false, false},
	} {
		fetchAnchorTx = func(context.Context, string) (*types.TransactionDetail, error) { return tc.tx, nil }
		v := ValidateProof(context.Background(), digest, rootHex, path, txID)
		if !v.OfflineProofValid() {
			t.Fatalf("%s: the proof itself did not verify: %+v", name, v)
		}
		if v.AnchoredOnChain != tc.onChain || v.CanApplyAnchored() != tc.canApply {
			t.Errorf("%s: anchored on chain %v, may apply %v; want %v, %v (%s)",
				name, v.AnchoredOnChain, v.CanApplyAnchored(), tc.onChain, tc.canApply, v.Note)
		}
	}
}
