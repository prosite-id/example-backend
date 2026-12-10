package main

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBackupDataCopiesFiles(t *testing.T) {
	data, backups := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(data, "users.json"), []byte(`[1]`), 0o644); err != nil {
		t.Fatal(err)
	}

	dest, err := backupData(data, backups, 7, time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(dest) != "backup-20260102-030405" {
		t.Fatalf("unexpected dest: %s", dest)
	}
	got, err := os.ReadFile(filepath.Join(dest, "users.json"))
	if err != nil || string(got) != `[1]` {
		t.Fatalf("backup content = %q, err = %v", got, err)
	}
}

func TestBackupDataMissingDir(t *testing.T) {
	dest, err := backupData(filepath.Join(t.TempDir(), "nope"), t.TempDir(), 7, time.Now())
	if err != nil || dest != "" {
		t.Fatalf("expected no-op, got %q, %v", dest, err)
	}
}

func TestBackupDataPrunesOldest(t *testing.T) {
	data, backups := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(data, "a.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 4; i++ {
		if _, err := backupData(data, backups, 2, base.Add(time.Duration(i)*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(backups)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 backups, got %d", len(entries))
	}
	if entries[0].Name() != "backup-20260101-020000" || entries[1].Name() != "backup-20260101-030000" {
		t.Fatalf("wrong backups kept: %s, %s", entries[0].Name(), entries[1].Name())
	}
}

func TestWithLogging(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)

	rec := httptest.NewRecorder()
	withLogging(newMux()).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if out := buf.String(); !strings.Contains(out, "GET /health 200") {
		t.Fatalf("unexpected log: %q", out)
	}
}
