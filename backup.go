package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	backupPrefix = "backup-"
	tmpPrefix    = ".tmp-backup-"
	backupLayout = "20060102-150405"
)

// backupData menyalin berkas biasa di dataDir ke backupDir/backup-<waktu>,
// lalu menghapus cadangan terlama sehingga tersisa maksimal keep.
// Salinan ditulis ke folder sementara dan baru di-rename setelah utuh, sehingga
// cadangan yang gagal tidak pernah dihitung retensi. Izin 0o700/0o600 karena
// isinya data pengguna. Mengembalikan path cadangan, atau "" bila dataDir belum ada.
func backupData(dataDir, backupDir string, keep int, now time.Time) (string, error) {
	entries, err := os.ReadDir(dataDir)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		return "", err
	}

	tmp, err := os.MkdirTemp(backupDir, tmpPrefix)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		if err := copyFile(filepath.Join(dataDir, e.Name()), filepath.Join(tmp, e.Name())); err != nil {
			os.RemoveAll(tmp)
			return "", fmt.Errorf("salin %s: %w", e.Name(), err)
		}
	}

	dest := filepath.Join(backupDir, backupPrefix+now.UTC().Format(backupLayout))
	if err := os.Rename(tmp, dest); err != nil {
		os.RemoveAll(tmp)
		return "", err
	}
	return dest, pruneBackups(backupDir, keep)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// listBackups mengembalikan nama folder cadangan sah, terlama di depan, dan
// membuang sisa folder sementara dari proses yang sempat terhenti.
func listBackups(backupDir string) ([]string, error) {
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		switch {
		case strings.HasPrefix(e.Name(), backupPrefix):
			names = append(names, e.Name())
		case strings.HasPrefix(e.Name(), tmpPrefix):
			os.RemoveAll(filepath.Join(backupDir, e.Name()))
		}
	}
	sort.Strings(names) // format waktu sortable: terlama di depan
	return names, nil
}

func pruneBackups(backupDir string, keep int) error {
	names, err := listBackups(backupDir)
	if err != nil || keep < 1 {
		return err
	}
	for len(names) > keep {
		if err := os.RemoveAll(filepath.Join(backupDir, names[0])); err != nil {
			return err
		}
		names = names[1:]
	}
	return nil
}

// latestBackup mengembalikan waktu cadangan sah terbaru.
func latestBackup(backupDir string) (time.Time, bool) {
	names, err := listBackups(backupDir)
	if err != nil || len(names) == 0 {
		return time.Time{}, false
	}
	t, err := time.Parse(backupLayout, strings.TrimPrefix(names[len(names)-1], backupPrefix))
	return t, err == nil
}

// runBackups mencadangkan tiap interval sampai ctx dibatalkan. Cadangan pertama
// ditunda bila yang terbaru masih lebih muda dari interval, agar aplikasi yang
// sering restart tidak menggeser semua cadangan lama. Cadangan yang sedang
// berjalan selalu diselesaikan dulu sebelum fungsi ini kembali.
func runBackups(ctx context.Context, dataDir, backupDir string, keep int, interval time.Duration) {
	do := func() {
		path, err := backupData(dataDir, backupDir, keep, time.Now())
		if err != nil {
			log.Printf("backup gagal: %v", err)
			return
		}
		if path != "" {
			log.Printf("backup dibuat: %s", path)
		}
	}

	var delay time.Duration
	if last, ok := latestBackup(backupDir); ok {
		if d := interval - time.Since(last); d > 0 {
			delay = d
		}
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	for {
		select {
		case <-timer.C:
			do()
			timer.Reset(interval)
		case <-ctx.Done():
			return
		}
	}
}
