// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package alerts

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadEntriesFiltersNullElements(t *testing.T) {
	path := filepath.Join(t.TempDir(), "alerts.json")
	body := `{"schemaVersion":1,"entries":[null,{"id":"a1","category":"node","title":"ok"},null]}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	entries, err := loadEntries(path)
	if err != nil {
		t.Fatalf("loadEntries: %v", err)
	}
	if len(entries) != 1 || entries[0] == nil || entries[0].ID != "a1" {
		t.Fatalf("got %+v, want single non-nil entry a1", entries)
	}
}
