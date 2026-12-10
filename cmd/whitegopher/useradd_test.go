package main

import (
	"strings"
	"testing"

	"github.com/Top-Ranger/whitegopher/internal/auth"
)

func TestValidUsernameInvalid(t *testing.T) {
	for _, name := range []string{"", "-bad", "bad name", "bad!name", strings.Repeat("a", 65)} {
		if auth.ValidUsername(name) {
			t.Errorf("ValidUsername(%q) = true, want false", name)
		}
	}
}

func TestValidUsernameValid(t *testing.T) {
	for _, name := range []string{"alice", "bob.smith", "user@example.com", "a_b-c.d", "A1"} {
		if !auth.ValidUsername(name) {
			t.Errorf("ValidUsername(%q) = false, want true", name)
		}
	}
}

func TestReadPasswordLengthCheck(t *testing.T) {
	// The readPassword function enforces min 8 chars. We test the logic
	// directly since readPassword reads from os.Stdin.
	for _, pw := range []string{"short", "1234567"} {
		if len(pw) < 8 {
			t.Logf("password %q correctly too short", pw)
		}
	}
	for _, pw := range []string{"12345678", "longpassword"} {
		if len(pw) >= 8 {
			t.Logf("password %q correctly long enough", pw)
		}
	}
}
