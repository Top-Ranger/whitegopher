package main

import (
	"strings"
	"testing"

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
