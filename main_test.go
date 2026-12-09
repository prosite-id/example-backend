package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHealth(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	newMux().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("unexpected body: %s", rec.Body.String())
	}
}

func TestReadPassword(t *testing.T) {
	if pw, err := readPassword(strings.NewReader("rahasia\r\n")); err != nil || pw != "rahasia" {
		t.Errorf("pw=%q err=%v", pw, err)
	}
	if _, err := readPassword(strings.NewReader(strings.Repeat("x", maxPasswordInput))); err != nil {
		t.Errorf("tepat di batas harus lolos: %v", err)
	}
	if _, err := readPassword(strings.NewReader(strings.Repeat("x", maxPasswordInput+1))); err == nil {
		t.Error("melebihi batas harus galat, bukan dipotong")
	}
}

func TestNewServerTimeouts(t *testing.T) {
	s := newServer("8080", newMux())
	if s.Addr != ":8080" || s.ReadHeaderTimeout <= 0 || s.ReadTimeout <= 0 || s.WriteTimeout <= 0 || s.IdleTimeout <= 0 {
		t.Errorf("server tanpa timeout: %+v", s)
	}
}
