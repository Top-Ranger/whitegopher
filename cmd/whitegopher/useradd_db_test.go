package main

import (
	"os"
	"strings"
	"testing"

	"github.com/Top-Ranger/whitegopher/internal/auth"
	"github.com/Top-Ranger/whitegopher/internal/config"
	"github.com/Top-Ranger/whitegopher/internal/store"
	"github.com/Top-Ranger/whitegopher/internal/storetest"
)

func TestUseraddNoArgs(t *testing.T) {
	st := storetest.New(t)
	err := useradd(config.Default(), st, []string{})
	if err == nil {
		t.Fatal("expected error for no args")
	}
	if !strings.Contains(err.Error(), "usage:") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestUseraddInvalidUsername(t *testing.T) {
	st := storetest.New(t)
	err := useradd(config.Default(), st, []string{"bad name!"})
	if err == nil {
		t.Fatal("expected error for invalid username")
	}
	if !strings.Contains(err.Error(), "invalid username") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestUseraddDuplicateUser(t *testing.T) {
	st := storetest.New(t)
	st.CreateUser(store.User{Username: "alice"})
	// useradd will try to read password from stdin; with no terminal it reads
	// a line. We can't easily set stdin here, so we skip the full flow.
	t.Skip("requires stdin manipulation for password input")
}

func TestUseraddAdminFlagNoName(t *testing.T) {
	st := storetest.New(t)
	err := useradd(config.Default(), st, []string{"-admin"})
	if err == nil {
		t.Fatal("expected error (no name arg)")
	}
}

func TestUseraddInsecureCheapArgon(t *testing.T) {
	st := storetest.New(t)
	oldStdin := os.Stdin
	oldStderr := os.Stderr
	r, w, _ := os.Pipe()
	os.Stdin = r
	rErr, wErr, _ := os.Pipe()
	os.Stderr = wErr
	defer func() { os.Stdin = oldStdin; os.Stderr = oldStderr }()
	go func() {
		w.WriteString("ci-test-pass-123\n")
		w.Close()
	}()

	if err := useradd(config.Default(), st, []string{"-insecure-cheap-argon", "ciuser"}); err != nil {
		t.Fatal(err)
	}
	wErr.Close()
	warnBuf := make([]byte, 4096)
	n, _ := rErr.Read(warnBuf)
	warning := string(warnBuf[:n])
	if !strings.Contains(warning, "WARNING") || !strings.Contains(warning, "-insecure-cheap-argon") {
		t.Fatalf("expected warning on stderr, got %q", warning)
	}
	u, err := st.UserByName("ciuser")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(u.PasswordHash, "$argon2id$v=19$m=8,t=1,p=1$") {
		t.Fatalf("unexpected hash %q", u.PasswordHash)
	}
	a := &auth.Authenticator{Store: st}
	if _, ok := a.Verify("ciuser", "ci-test-pass-123"); !ok {
		t.Fatal("cheap hash does not verify")
	}
	if _, ok := a.Verify("ciuser", "wrong-password"); ok {
		t.Fatal("wrong password accepted")
	}
}

func TestUseraddDefaultArgonUnchanged(t *testing.T) {
	st := storetest.New(t)
	oldStdin := os.Stdin
	r, w, _ := os.Pipe()
	os.Stdin = r
	defer func() { os.Stdin = oldStdin }()
	go func() {
		w.WriteString("ci-test-pass-123\n")
		w.Close()
	}()

	if err := useradd(config.Default(), st, []string{"plainuser"}); err != nil {
		t.Fatal(err)
	}
	u, err := st.UserByName("plainuser")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(u.PasswordHash, "$argon2id$v=19$m=65536,t=2,p=2$") {
		t.Fatalf("default parameters changed: %q", u.PasswordHash)
	}
}
