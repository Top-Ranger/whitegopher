package main

import (
	"strings"
	"testing"

	"github.com/Top-Ranger/whitegopher/internal/storetest"
)

func TestImportNoArgs(t *testing.T) {
	st := storetest.New(t)
	err := importTree(st, []string{})
	if err == nil {
		t.Fatal("expected error for no args")
	}
	if !strings.Contains(err.Error(), "usage:") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestImportTooManyArgs(t *testing.T) {
	st := storetest.New(t)
	err := importTree(st, []string{"a", "b"})
	if err == nil {
		t.Fatal("expected error for too many args")
	}
}

func TestImportNonexistentPath(t *testing.T) {
	st := storetest.New(t)
	err := importTree(st, []string{"/nonexistent/path/xyz"})
	if err == nil {
		t.Fatal("expected error for nonexistent path")
	}
}

func TestImportRejectsInvalidDecompressedLimit(t *testing.T) {
	for _, value := range []string{"0", "-1"} {
		err := importTree(nil, []string{"-max-decompressed-mib", value, "unused"})
		if err == nil || !strings.Contains(err.Error(), "invalid decompressed-size limit") {
			t.Errorf("limit %s: %v", value, err)
		}
	}
}

func TestImportDryRunNonexistent(t *testing.T) {
	st := storetest.New(t)
	err := importTree(st, []string{"-dry-run", "/nonexistent/path/xyz"})
	if err == nil {
		t.Fatal("expected error for nonexistent path")
	}
}
