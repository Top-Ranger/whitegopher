package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVerifyCommittedData(t *testing.T) {
	if err := verifyFiles("../../icaltime/testdata/zoneinfo.zip", "../../icaltime/testdata/zoneinfo.source.json"); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyRejectsChecksumMismatch(t *testing.T) {
	zipData, err := os.ReadFile("../../icaltime/testdata/zoneinfo.zip")
	if err != nil {
		t.Fatal(err)
	}
	metadataData, err := os.ReadFile("../../icaltime/testdata/zoneinfo.source.json")
	if err != nil {
		t.Fatal(err)
	}
	var meta metadata
	if err := json.Unmarshal(metadataData, &meta); err != nil {
		t.Fatal(err)
	}
	meta.SHA256 = strings.Repeat("0", 64)
	metadataData, err = json.Marshal(meta)
	if err != nil {
		t.Fatal(err)
	}
	if err := verify(zipData, metadataData); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("expected checksum error, got %v", err)
	}
}

func TestValidateArchiveRejectsUnsafeNames(t *testing.T) {
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	entry, err := writer.Create("../escape")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte("data")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := validateArchive(buffer.Bytes()); err == nil || !strings.Contains(err.Error(), "unsafe entry") {
		t.Fatalf("expected unsafe-entry error, got %v", err)
	}
}

func TestUpdateArchiveIsDeterministic(t *testing.T) {
	tempDir := t.TempDir()
	goroot := filepath.Join(tempDir, "goroot")
	if err := os.MkdirAll(filepath.Join(goroot, "lib", "time"), 0o755); err != nil {
		t.Fatal(err)
	}
	zipData := testArchive(t)
	if err := os.WriteFile(filepath.Join(goroot, "lib", "time", "zoneinfo.zip"), zipData, 0o644); err != nil {
		t.Fatal(err)
	}
	zipPath := filepath.Join(tempDir, "zoneinfo.zip")
	metadataPath := filepath.Join(tempDir, "zoneinfo.source.json")
	commit := strings.Repeat("b", 40)
	if err := updateArchive(zipPath, metadataPath, goroot, "go1.99.1", commit); err != nil {
		t.Fatal(err)
	}
	firstZIP, err := os.ReadFile(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	firstMetadata, err := os.ReadFile(metadataPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(firstZIP, zipData) {
		t.Fatal("update changed the ZIP bytes")
	}
	if err := updateArchive(zipPath, metadataPath, goroot, "go1.99.1", commit); err != nil {
		t.Fatal(err)
	}
	secondZIP, err := os.ReadFile(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	secondMetadata, err := os.ReadFile(metadataPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(firstZIP, secondZIP) || !bytes.Equal(firstMetadata, secondMetadata) {
		t.Fatal("repeated update produced different output")
	}
	var meta metadata
	if err := json.Unmarshal(firstMetadata, &meta); err != nil {
		t.Fatal(err)
	}
	if meta.GoVersion != "go1.99.1" || meta.Commit != commit || meta.Path != archivePath {
		t.Fatalf("unexpected metadata: %+v", meta)
	}
}

func testArchive(t *testing.T) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	entry, err := writer.Create("UTC")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte("test data")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}
