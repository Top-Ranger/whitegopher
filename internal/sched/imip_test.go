package sched

import (
	"strings"
	"testing"
)

// A METHOD with embedded control characters must not reach the MIME output
// as a bare CR/LF (header injection into outgoing iMIP mail).
func TestBuildMIMESanitizesMethod(t *testing.T) {
	msg := Message{
		To:      "bob@example.org",
		From:    "alice@example.org",
		Method:  "REQUEST\rBcc:evil@example.org",
		Summary: "Hi",
		ICS:     []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nEND:VCALENDAR\r\n"),
	}
	out, err := buildMIME("noreply@example.org", msg)
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for i := 0; i < len(s); i++ {
		if s[i] == '\r' && (i+1 >= len(s) || s[i+1] != '\n') {
			t.Fatalf("bare CR at offset %d in MIME output: %q", i, s)
		}
		if s[i] == '\n' && (i == 0 || s[i-1] != '\r') {
			t.Fatalf("bare LF at offset %d in MIME output: %q", i, s)
		}
	}
	if !strings.Contains(s, "method=REQUEST Bcc:evil@example.org\r\n") {
		t.Fatalf("expected sanitized method token in MIME output: %q", s)
	}
}
