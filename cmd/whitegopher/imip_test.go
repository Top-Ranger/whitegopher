package main

import (
	"strings"
	"testing"

	"github.com/Top-Ranger/whitegopher/internal/config"
	"github.com/Top-Ranger/whitegopher/internal/storetest"
)

func TestImipReceiveTooManyArgs(t *testing.T) {
	cfg := config.Default()
	st := storetest.New(t)
	err := imipReceive(cfg, st, []string{"file1", "file2"})
	if err == nil {
		t.Fatal("expected error for too many args")
	}
	if !strings.Contains(err.Error(), "usage:") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestImipReceiveNonexistentFile(t *testing.T) {
	cfg := config.Default()
	st := storetest.New(t)
	err := imipReceive(cfg, st, []string{"/nonexistent/email.eml"})
	if err == nil {
		t.Fatal("expected error for nonexistent file")
	}
}

func TestImipReceiveNoAuthCheckFlag(t *testing.T) {
	cfg := config.Default()
	st := storetest.New(t)
	// With -no-auth-check and a nonexistent file, should still fail on file open.
	err := imipReceive(cfg, st, []string{"-no-auth-check", "/nonexistent/email.eml"})
	if err == nil {
		t.Fatal("expected error for nonexistent file")
	}
}
