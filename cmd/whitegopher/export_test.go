package main

import (
	"os"
	"strings"
	"testing"

	"github.com/Top-Ranger/whitegopher/internal/store"
	"github.com/Top-Ranger/whitegopher/internal/storetest"
)

func TestExportNoUsers(t *testing.T) {
	st := storetest.New(t)
	err := exportUsers(st, []string{})
	if err == nil {
		t.Fatal("expected error for no users")
	}
	if !strings.Contains(err.Error(), "usage:") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestExportUserNotFound(t *testing.T) {
	st := storetest.New(t)
	err := exportUsers(st, []string{"nobody"})
	if err == nil {
		t.Fatal("expected error for missing user")
	}
}

func TestExportSingleUser(t *testing.T) {
	st := storetest.New(t)
	st.CreateUser(store.User{Username: "alice"})
	dir := t.TempDir()
	out := dir + "/export.zip"
	err := exportUsers(st, []string{"-o", out, "alice"})
	if err != nil {
		t.Fatal(err)
	}
}

func TestExportMultipleUsers(t *testing.T) {
	st := storetest.New(t)
	st.CreateUser(store.User{Username: "alice"})
	st.CreateUser(store.User{Username: "bob"})
	dir := t.TempDir()
	out := dir + "/export.zip"
	err := exportUsers(st, []string{"-o", out, "alice", "bob"})
	if err != nil {
		t.Fatal(err)
	}
}

func TestExportDefaultFilename(t *testing.T) {
	st := storetest.New(t)
	st.CreateUser(store.User{Username: "alice"})
	// Change to temp dir so the default file lands there.
	dir := t.TempDir()
	oldWd, _ := os.Getwd()
	os.Chdir(dir)
	defer os.Chdir(oldWd)
	err := exportUsers(st, []string{"alice"})
	if err != nil {
		t.Fatal(err)
	}
}

func TestExportWithSecrets(t *testing.T) {
	st := storetest.New(t)
	st.CreateUser(store.User{Username: "alice"})
	dir := t.TempDir()
	out := dir + "/export.zip"
	err := exportUsers(st, []string{"-o", out, "-with-secrets", "alice"})
	if err != nil {
		t.Fatal(err)
	}
}
