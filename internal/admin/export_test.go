package admin_test

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Top-Ranger/whitegopher/internal/auth"
	"github.com/Top-Ranger/whitegopher/internal/store"
)

func TestAccountExport(t *testing.T) {
	e := newEnv(t)
	hash, _ := auth.HashPassword("hunter2hunter2")
	if _, err := e.st.CreateUser(store.User{Username: "root", PasswordHash: hash, IsAdmin: true}); err != nil {
		t.Fatal(err)
	}

	anon := newClient()
	resp, b := e.do(anon, "GET", "/admin/account/export", nil)
	status(t, resp, http.StatusSeeOther, b)
	if resp.Header.Get("Location") != "/admin/login" {
		t.Fatalf("anonymous export not redirected to login: %s", resp.Header.Get("Location"))
	}

	c := newClient()
	resp, b = e.do(c, "POST", "/admin/login", url.Values{"username": {"root"}, "password": {"hunter2hunter2"}})
	status(t, resp, 303, b)

	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "unavailable"))
	resp, b = e.do(c, "GET", "/admin/account/export", nil)
	status(t, resp, http.StatusOK, b)
	if ct := resp.Header.Get("Content-Type"); ct != "application/zip" {
		t.Fatalf("content type: %s", ct)
	}
	if cd := resp.Header.Get("Content-Disposition"); !strings.Contains(cd, `filename="root-export.zip"`) {
		t.Fatalf("content disposition: %s", cd)
	}
	zr, err := zip.NewReader(bytes.NewReader([]byte(b)), int64(len(b)))
	if err != nil {
		t.Fatalf("response is not a ZIP: %v", err)
	}
	found := false
	for _, f := range zr.File {
		if f.Name == "users/root/export.json" {
			found = true
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(rc)
			rc.Close()
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(body), `"password_hash": "[blinded]"`) {
				t.Fatalf("export.json does not blind the password hash: %s", body)
			}
		}
	}
	if !found {
		t.Fatal("ZIP has no users/root/export.json")
	}
}
