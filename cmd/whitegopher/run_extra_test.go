package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunVersionFlagCombined(t *testing.T) {
	// -version should work even with other flags before it.
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	defer func() { os.Stdout = old }()

	err := run([]string{"-config", "/nonexistent.yaml", "-version"})
	w.Close()
	os.Stdout = old
	var buf bytes.Buffer
	io.Copy(&buf, r)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if !strings.Contains(buf.String(), "whitegopher") {
		t.Fatalf("output: %q", buf.String())
	}
}

func TestRunConfigFileNotFound(t *testing.T) {
	// A missing config file is not an error; defaults are used.
	// But defaults have no DB DSN, so Validate fails.
	err := run([]string{"-config", filepath.Join(t.TempDir(), "missing.yaml"), "serve"})
	if err == nil {
		t.Fatal("expected error (no DB DSN in defaults)")
	}
	if !strings.Contains(err.Error(), "no database configured") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRunInvalidConfigYAML(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.yaml")
	if err := os.WriteFile(path, []byte("{{{{not yaml"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := run([]string{"-config", path, "serve"})
	if err == nil {
		t.Fatal("expected error for invalid YAML")
	}
}

func TestRunInvalidConfigValues(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.yaml")
	content := "db:\n  driver: sqlite\n  dsn: \"x\"\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	err := run([]string{"-config", path, "serve"})
	if err == nil {
		t.Fatal("expected error for sqlite driver")
	}
	if !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("unexpected error: %v", err)
	}
}
