// Copyright (c) 2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dcrpulse/internal/services"
)

func TestActiveWalletSwitchClearsPreparedBRBackup(t *testing.T) {
	for _, p := range []string{"/dashboard-data", "/app-data"} {
		if _, err := os.Stat(p); err == nil {
			t.Skipf("%s exists: SetActiveWallet would write to a real deployment", p)
		}
	}

	tmpPath := filepath.Join(t.TempDir(), "br-backup-wallet-a.tar.gz")
	payload := []byte("wallet-a-private-br-identity-tarball")
	if err := os.WriteFile(tmpPath, payload, 0o600); err != nil {
		t.Fatalf("write temp backup: %v", err)
	}

	brBackupMu.Lock()
	brBackupState = "ready"
	brBackupErr = ""
	brBackupPath = tmpPath
	brBackupFilename = "wallet-a.tar.gz"
	brBackupCType = "application/gzip"
	brBackupSize = int64(len(payload))
	brBackupStartedAt = time.Now().Add(-2 * time.Second)
	brBackupReadyAt = time.Now()
	prevGen := brBackupGen
	brBackupMu.Unlock()

	t.Cleanup(func() {
		brBackupMu.Lock()
		brBackupState = ""
		brBackupErr = ""
		brBackupPath = ""
		brBackupFilename = ""
		brBackupCType = ""
		brBackupSize = 0
		brBackupStartedAt = time.Time{}
		brBackupReadyAt = time.Time{}
		brBackupMu.Unlock()
		_ = os.Remove(tmpPath)
	})

	prevWallet := services.ActiveWalletName()
	t.Cleanup(func() {
		if prevWallet == "" {
			_ = services.ClearActiveWallet()
			return
		}
		_ = services.SetActiveWallet(prevWallet, "mainnet")
	})

	_ = services.SetActiveWallet("wallet-b", "mainnet")

	statusRec := httptest.NewRecorder()
	BisonrelayBackupStatusHandler(statusRec, httptest.NewRequest(http.MethodGet, "/api/br/backup/status", nil))
	var st brBackupStatus
	if err := json.Unmarshal(statusRec.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode backup status: %v", err)
	}
	if st.State != "idle" {
		t.Fatalf("backup state after wallet switch = %q, want \"idle\"", st.State)
	}

	dlRec := httptest.NewRecorder()
	BisonrelayBackupHandler(dlRec, httptest.NewRequest(http.MethodGet, "/api/br/backup", nil))
	if dlRec.Code != http.StatusConflict {
		t.Fatalf("GET /api/br/backup after wallet switch = %d, want 409 Conflict", dlRec.Code)
	}

	if _, err := os.Stat(tmpPath); !os.IsNotExist(err) {
		t.Fatalf("wallet A prepared backup file still exists on disk after wallet switch (err=%v)", err)
	}

	brBackupMu.Lock()
	afterGen := brBackupGen
	brBackupMu.Unlock()
	if afterGen <= prevGen {
		t.Fatalf("brBackupGen = %d, want > %d to invalidate in-flight prepare jobs", afterGen, prevGen)
	}
}
