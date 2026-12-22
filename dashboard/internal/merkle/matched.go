// Copyright (c) 2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package merkle

import (
	"crypto/sha256"
	"fmt"
	"math"
)

// VerifyAuthPathLeaves validates mb identically to VerifyAuthPath and also
// returns the matched leaf hashes (height-0 nodes marked with flag bit 1).
// Kept in a separate file so merkle.go stays byte-for-byte in sync with
// upstream github.com/decred/dcrtime/merkle/merkle.go.
func VerifyAuthPathLeaves(mb *Branch) (*[sha256.Size]byte, [][sha256.Size]byte, error) {
	if mb.NumLeaves == 0 || len(mb.Hashes) == 0 {
		return nil, nil, ErrEmpty
	}

	m := &merkleBranch{
		bits:      bytes2bits(mb.Flags),
		inHashes:  mb.Hashes,
		numLeaves: mb.NumLeaves,
	}

	height := uint32(math.Ceil(math.Log2(float64(mb.NumLeaves))))
	merkleRoot, err := m.extract(height, 0)
	if err != nil {
		return nil, nil, err
	}

	flagByte := int(m.bitsUsed / 8)
	if flagByte+1 < len(mb.Flags) && mb.Flags[flagByte] > 1<<m.bitsUsed%8 {
		return nil, nil, fmt.Errorf("did not consume all flag bits")
	}

	if m.hashUsed != uint32(len(mb.Hashes)) {
		return nil, nil, fmt.Errorf("did not consume all hashes")
	}

	return merkleRoot, m.hashes, nil
}
