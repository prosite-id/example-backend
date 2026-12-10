package main

import (
	"bytes"
	"context"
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

func TestBackupDataPermissions(t *testing.T) {
	data, backups := t.TempDir(), filepath.Join(t.TempDir(), "backups")
	if err := os.WriteFile(filepath.Join(data, "a.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	dest, err := backupData(data, backups, 7, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]os.FileMode{
		backups:                       0o700,
		dest:                          0o700,
		filepath.Join(dest, "a.json"): 0o600,
	} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != want {
			t.Fatalf("%s: perm %o, want %o", path, got, want)
		}
	}
}

func TestBackupDataFailureKeepsOldBackups(t *testing.T) {
	data, backups := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(data, "a.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 2; i++ {
		if _, err := backupData(data, backups, 2, base.Add(time.Duration(i)*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}

	// Rename ke cadangan yang sudah ada (tidak kosong) gagal.
	if _, err := backupData(data, backups, 2, base.Add(time.Hour)); err == nil {
		t.Fatal("expected error")
	}

	entries, err := os.ReadDir(backups)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 intact backups and no leftovers, got %d", len(entries))
	}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), backupPrefix) {
			t.Fatalf("leftover: %s", e.Name())
		}
	}
}

func TestPruneRemovesStaleTempDirs(t *testing.T) {
	backups := t.TempDir()
	stale := filepath.Join(backups, tmpPrefix+"123")
	if err := os.Mkdir(stale, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := pruneBackups(backups, 7); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("stale temp dir not removed: %v", err)
	}
}

func TestRunBackupsSkipsWhenLatestIsFresh(t *testing.T) {
	data, backups := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(data, "a.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := backupData(data, backups, 7, time.Now()); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	runBackups(ctx, data, backups, 7, time.Hour)

	entries, err := os.ReadDir(backups)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected no new backup, got %d entries", len(entries))
	}
}

func TestEnvDurationEnforcesMinimum(t *testing.T) {
	t.Setenv("T_INTERVAL", "1ns")
	if got := envDuration("T_INTERVAL", time.Hour, time.Minute); got != time.Hour {
		t.Fatalf("got %s, want default", got)
	}
	t.Setenv("T_INTERVAL", "5m")
	if got := envDuration("T_INTERVAL", time.Hour, time.Minute); got != 5*time.Minute {
		t.Fatalf("got %s, want 5m", got)
	}
}

func TestWithLoggingEscapesPath(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)

	req := httptest.NewRequest(http.MethodGet, "/x%0Afake", nil)
	withLogging(newMux()).ServeHTTP(httptest.NewRecorder(), req)

	if n := strings.Count(buf.String(), "\n"); n != 1 {
		t.Fatalf("expected a single log line, got %d: %q", n, buf.String())
	}
}

func TestStatusRecorderUnwrap(t *testing.T) {
	rec := httptest.NewRecorder()
	if (&statusRecorder{ResponseWriter: rec}).Unwrap() != http.ResponseWriter(rec) {
		t.Fatal("Unwrap should return the original writer")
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
