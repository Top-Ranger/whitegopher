package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestCommittedGeneration(t *testing.T) {
	xmlData, err := os.ReadFile("../../icaltime/testdata/windowsZones.xml")
	if err != nil {
		t.Fatal(err)
	}
	metadataData, err := os.ReadFile("../../icaltime/testdata/windowsZones.source.json")
	if err != nil {
		t.Fatal(err)
	}
	zipData, err := os.ReadFile("../../icaltime/testdata/zoneinfo.zip")
	if err != nil {
		t.Fatal(err)
	}
	generated, err := generate(xmlData, metadataData, zipData)
	if err != nil {
		t.Fatal(err)
	}
	committed, err := os.ReadFile("../../icaltime/windows_zones_gen.go")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(generated, committed) {
		t.Fatal("windows_zones_gen.go is stale; run go generate ./internal/icaltime")
	}
}

func TestGenerateRejectsChecksumMismatch(t *testing.T) {
	xmlData := []byte(testXML(`<mapZone other="Eastern Standard Time" territory="001" type="America/New_York"/>`))
	meta := testMetadata(t, xmlData)
	meta.SHA256 = strings.Repeat("0", 64)
	metadataData, err := json.Marshal(meta)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := generate(xmlData, metadataData, nil); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("expected checksum error, got %v", err)
	}
}

func TestGenerateRejectsAmbiguousDefault(t *testing.T) {
	xmlData := []byte(testXML(`<mapZone other="Eastern Standard Time" territory="001" type="America/New_York America/Toronto"/>`))
	if _, err := generate(xmlData, testMetadataData(t, xmlData), nil); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("expected ambiguous-default error, got %v", err)
	}
}

func TestGenerateRejectsMissingDefault(t *testing.T) {
	xmlData := []byte(testXML(`
<mapZone other="Eastern Standard Time" territory="001" type="America/New_York"/>
<mapZone other="Pacific Standard Time" territory="US" type="America/Los_Angeles"/>`))
	if _, err := generate(xmlData, testMetadataData(t, xmlData), nil); err == nil || !strings.Contains(err.Error(), "has no territory=001 default") {
		t.Fatalf("expected missing-default error, got %v", err)
	}
}

func TestGenerateRejectsUnknownTarget(t *testing.T) {
	xmlData := []byte(testXML(`<mapZone other="Eastern Standard Time" territory="001" type="America/New_York"/>`))
	if _, err := generate(xmlData, testMetadataData(t, xmlData), testZIP(t, nil)); err == nil || !strings.Contains(err.Error(), "absent") {
		t.Fatalf("expected absent-target error, got %v", err)
	}
}

func TestGenerateRejectsInvalidTarget(t *testing.T) {
	xmlData := []byte(testXML(`<mapZone other="Eastern Standard Time" territory="001" type="America/New_York"/>`))
	zipData := testZIP(t, map[string]string{"America/New_York": "not a TZif file"})
	if _, err := generate(xmlData, testMetadataData(t, xmlData), zipData); err == nil || !strings.Contains(err.Error(), "load IANA target") {
		t.Fatalf("expected invalid-target error, got %v", err)
	}
}

func testXML(entries string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<supplementalData><windowsZones><mapTimezones>` + entries + `</mapTimezones></windowsZones></supplementalData>`
}

func testMetadataData(t *testing.T, xmlData []byte) []byte {
	data, err := json.Marshal(testMetadata(t, xmlData))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func testMetadata(t *testing.T, xmlData []byte) metadata {
	t.Helper()
	commit := strings.Repeat("a", 40)
	return metadata{
		Repository:  "https://example.test/cldr",
		Release:     "test-release",
		Commit:      commit,
		Path:        "common/supplemental/windowsZones.xml",
		SourceURL:   "https://example.test/cldr/blob/" + commit + "/common/supplemental/windowsZones.xml",
		SHA256:      fmt.Sprintf("%x", sha256.Sum256(xmlData)),
		License:     "Unicode-3.0",
		LicenseFile: "docs/licenses/Unicode-3.0.txt",
	}
}

func testZIP(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for name, data := range entries {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}
