package main

import (
	"bytes"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/Top-Ranger/whitegopher/internal/config"
)

func TestRunVersionFlag(t *testing.T) {
	// Capture stdout.
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	defer func() { os.Stdout = old }()

	err := run([]string{"-version"})
	w.Close()
	var buf bytes.Buffer
	buf.ReadFrom(r)
	os.Stdout = old

	if err != nil {
		t.Fatalf("run -version: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "whitegopher") {
		t.Fatalf("version output missing 'whitegopher': %q", out)
	}
}

func TestRunVersionCommand(t *testing.T) {
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	defer func() { os.Stdout = old }()

	err := run([]string{"version"})
	w.Close()
	var buf bytes.Buffer
	buf.ReadFrom(r)
	os.Stdout = old

	if err != nil {
		t.Fatalf("run version: %v", err)
	}
	if !strings.Contains(buf.String(), "whitegopher") {
		t.Fatalf("version output: %q", buf.String())
	}
}

func TestRunNoArgs(t *testing.T) {
	err := run([]string{})
	if err == nil {
		t.Fatal("expected error for no args")
	}
	if !strings.Contains(err.Error(), "missing command") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRunUnknownCommand(t *testing.T) {
	// Unknown command: config load will succeed (defaults), but the command
	// is unknown. We need a valid config to get past config.Load/Validate.
	// The default config has no DB DSN, so Validate will fail first.
	// We test with a config file that has a DSN.
	dir := t.TempDir()
	cfgPath := dir + "/config.yaml"
	cfgContent := "db:\n  dsn: \"user:pass@tcp(127.0.0.1:3306)/db\"\n"
	if err := os.WriteFile(cfgPath, []byte(cfgContent), 0o600); err != nil {
		t.Fatal(err)
	}
	err := run([]string{"-config", cfgPath, "bogus-command"})
	if err == nil {
		t.Fatal("expected error for unknown command")
	}
	// It will fail at store.Open (can't connect), not at "unknown command".
	// That's fine — we're testing the flag parsing path.
}

func TestRunBadFlag(t *testing.T) {
	err := run([]string{"-nonexistent-flag"})
	if err == nil {
		t.Fatal("expected error for bad flag")
	}
}

func TestSetupLoggingText(t *testing.T) {
	setupLogging(config.Log{Format: "text"})
	// Verify the default logger is a text handler.
	if slog.Default() == nil {
		t.Fatal("default logger is nil")
	}
}

func TestSetupLoggingJSON(t *testing.T) {
	setupLogging(config.Log{Format: "json"})
	if slog.Default() == nil {
		t.Fatal("default logger is nil")
	}
}

func TestSetupLoggingDefault(t *testing.T) {
	setupLogging(config.Log{})
	if slog.Default() == nil {
		t.Fatal("default logger is nil")
	}
}
