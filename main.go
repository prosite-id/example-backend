package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
)

const minBackupInterval = time.Minute

func newMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	})
	return mux
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run dipisah dari main agar defer (penutupan cadangan) tetap jalan sebelum proses keluar.
func run() error {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	done := make(chan struct{})
	go func() {
		defer close(done)
		runBackups(
			ctx,
			envOr("DATA_DIR", "data"),
			envOr("BACKUP_DIR", "backups"),
			envInt("BACKUP_KEEP", 7),
			envDuration("BACKUP_INTERVAL", 24*time.Hour, minBackupInterval),
		)
	}()
	defer func() {
		stop()
		<-done // tunggu cadangan yang sedang berjalan selesai
	}()

	srv := &http.Server{Addr: ":" + port, Handler: withLogging(newMux())}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	log.Printf("listening on :%s", port)

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		log.Printf("peringatan: %s=%q tidak valid, pakai %d", key, v, def)
		return def
	}
	return n
}

func envDuration(key string, def, min time.Duration) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil || d < min {
		log.Printf("peringatan: %s=%q tidak valid (minimal %s), pakai %s", key, v, min, def)
		return def
	}
	return d
}
