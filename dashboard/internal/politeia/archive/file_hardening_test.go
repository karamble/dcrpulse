// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package archive

import (
	"strings"
	"testing"
)

func TestImportRejectsDuplicateProposalsKeyAndTrailingData(t *testing.T) {
	s := NewStore(t.TempDir(), strings.Repeat("00", 32))

	dup := `{"format":"dcrpulse-politeia-archive","schemaVersion":1,"proposals":[],"proposals":[]}`
	if _, err := s.Import(strings.NewReader(dup)); err == nil || !strings.Contains(err.Error(), "duplicate proposals") {
		t.Fatalf("duplicate proposals key err = %v, want duplicate proposals rejection", err)
	}

	trailing := `{"format":"dcrpulse-politeia-archive","schemaVersion":1,"proposals":[]}{"extra":true}`
	if _, err := s.Import(strings.NewReader(trailing)); err == nil || !strings.Contains(err.Error(), "trailing") {
		t.Fatalf("trailing data err = %v, want trailing data rejection", err)
	}

	badSchema := `{"format":"dcrpulse-politeia-archive","schemaVersion":99,"proposals":[]}`
	if _, err := s.Import(strings.NewReader(badSchema)); err == nil || !strings.Contains(err.Error(), "schema version") {
		t.Fatalf("bad schemaVersion err = %v, want schema version rejection", err)
	}
}
