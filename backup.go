package main

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const backupPrefix = "backup-"

// backupData menyalin berkas biasa di dataDir ke backupDir/backup-<waktu>,
// lalu menghapus cadangan terlama sehingga tersisa maksimal keep.
// Mengembalikan path cadangan, atau "" bila dataDir belum ada.
func backupData(dataDir, backupDir string, keep int, now time.Time) (string, error) {
	entries, err := os.ReadDir(dataDir)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}

	dest := filepath.Join(backupDir, backupPrefix+now.UTC().Format("20060102-150405"))
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return "", err
	}
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		if err := copyFile(filepath.Join(dataDir, e.Name()), filepath.Join(dest, e.Name())); err != nil {
			return "", fmt.Errorf("salin %s: %w", e.Name(), err)
		}
	}
	return dest, pruneBackups(backupDir, keep)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func pruneBackups(backupDir string, keep int) error {
	if keep < 1 {
		return nil
	}
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		return err
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), backupPrefix) {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names) // format waktu sortable: terlama di depan
	for len(names) > keep {
		if err := os.RemoveAll(filepath.Join(backupDir, names[0])); err != nil {
			return err
		}
		names = names[1:]
	}
	return nil
}

// runBackups mencadangkan sekali di awal lalu tiap interval, sampai stop ditutup.
func runBackups(dataDir, backupDir string, keep int, interval time.Duration, stop <-chan struct{}) {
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
	do()
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			do()
		case <-stop:
			return
		}
	}
}
