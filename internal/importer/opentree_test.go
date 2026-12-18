package importer

import (
	"archive/zip"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenTreeDir(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "users", "alice"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "whitegopher-import.json"), []byte(`{"format":"whitegopher-import","version":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	fsys, closeTree, err := openTree(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer closeTree()
	var m manifest
	if err := readJSON(fsys, "whitegopher-import.json", &m); err != nil {
		t.Fatal(err)
	}
	if m.Format != Format {
		t.Fatalf("manifest: %+v", m)
	}
	entries, err := fs.ReadDir(fsys, "users")
	if err != nil || len(entries) != 1 || entries[0].Name() != "alice" {
		t.Fatalf("users entries: %v %v", entries, err)
	}
}

func TestOpenTreeZip(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "export.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("whitegopher-import.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(`{"format":"whitegopher-import","version":1,"generator":"whitegopher export"}`)); err != nil {
		t.Fatal(err)
	}
	w, err = zw.Create("users/alice/user.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(`{"display_name":"Alice"}`)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	fsys, closeTree, err := openTree(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer closeTree()
	var m manifest
	if err := readJSON(fsys, "whitegopher-import.json", &m); err != nil {
		t.Fatal(err)
	}
	if m.Generator != "whitegopher export" {
		t.Fatalf("manifest: %+v", m)
	}
	var uf userFile
	if err := readJSON(fsys, "users/alice/user.json", &uf); err != nil || uf.DisplayName != "Alice" {
		t.Fatalf("user.json: %+v %v", uf, err)
	}
	if _, closeLimited, err := openTreeWithLimit(zipPath, 1); err == nil {
		closeLimited()
		t.Fatal("accepted a ZIP archive over the decompressed-size limit")
	}
}

func TestOpenTreeRejectsNonZip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "tree.txt")
	if err := os.WriteFile(p, []byte("plain text"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, closeTree, err := openTree(p); err == nil {
		closeTree()
		t.Fatal("accepted a file that is not a ZIP archive")
	}
	if _, _, err := openTree(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("accepted a missing path")
	}
}
