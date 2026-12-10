package main

import (
	"os"
	"strings"
	"testing"
)

func TestReadPasswordFromPipe(t *testing.T) {
	// Replace stdin with a pipe containing a valid password.
	oldStdin := os.Stdin
	r, w, _ := os.Pipe()
	os.Stdin = r
	defer func() { os.Stdin = oldStdin }()

	go func() {
		w.WriteString("validpassword123\n")
		w.Close()
	}()

	pw, err := readPassword()
	if err != nil {
		t.Fatalf("readPassword: %v", err)
	}
	if pw != "validpassword123" {
		t.Fatalf("got %q", pw)
	}
}

func TestReadPasswordTooShort(t *testing.T) {
	oldStdin := os.Stdin
	r, w, _ := os.Pipe()
	os.Stdin = r
	defer func() { os.Stdin = oldStdin }()

	go func() {
		w.WriteString("short\n")
		w.Close()
	}()

	_, err := readPassword()
	if err == nil {
		t.Fatal("expected error for short password")
	}
	if !strings.Contains(err.Error(), "at least 8 characters") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestReadPasswordEmpty(t *testing.T) {
	oldStdin := os.Stdin
	r, w, _ := os.Pipe()
	os.Stdin = r
	defer func() { os.Stdin = oldStdin }()

	go func() {
		w.WriteString("\n")
		w.Close()
	}()

	_, err := readPassword()
	if err == nil {
		t.Fatal("expected error for empty password")
	}
}

func TestReadPasswordCRLF(t *testing.T) {
	oldStdin := os.Stdin
	r, w, _ := os.Pipe()
	os.Stdin = r
	defer func() { os.Stdin = oldStdin }()

	go func() {
		w.WriteString("password123\r\n")
		w.Close()
	}()

	pw, err := readPassword()
	if err != nil {
		t.Fatalf("readPassword: %v", err)
	}
	if pw != "password123" {
		t.Fatalf("CRLF not trimmed: %q", pw)
	}
}

func TestReadPasswordExactlyEight(t *testing.T) {
	oldStdin := os.Stdin
	r, w, _ := os.Pipe()
	os.Stdin = r
	defer func() { os.Stdin = oldStdin }()

	go func() {
		w.WriteString("12345678\n")
		w.Close()
	}()

	pw, err := readPassword()
	if err != nil {
		t.Fatalf("8-char password should be accepted: %v", err)
	}
	if pw != "12345678" {
		t.Fatalf("got %q", pw)
	}
}
