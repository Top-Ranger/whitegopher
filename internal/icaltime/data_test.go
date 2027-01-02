package icaltime

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"testing"
	"time"
)

func TestEmbeddedZoneinfoMatchesCommittedData(t *testing.T) {
	committed, err := os.ReadFile("testdata/zoneinfo.zip")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(zoneinfoZIP, committed) {
		t.Fatal("embedded zoneinfo.zip differs from the committed archive")
	}
	metadataData, err := os.ReadFile("testdata/zoneinfo.source.json")
	if err != nil {
		t.Fatal(err)
	}
	var meta struct {
		SHA256 string `json:"sha256"`
	}
	if err := json.Unmarshal(metadataData, &meta); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%x", sha256.Sum256(zoneinfoZIP)); got != meta.SHA256 {
		t.Fatalf("embedded ZIP checksum is %s, metadata requires %s", got, meta.SHA256)
	}
}

func TestEveryWindowsZoneDefaultResolves(t *testing.T) {
	archive, err := zip.NewReader(bytes.NewReader(zoneinfoZIP), int64(len(zoneinfoZIP)))
	if err != nil {
		t.Fatal(err)
	}
	files := make(map[string]*zip.File, len(archive.File))
	for _, file := range archive.File {
		if _, exists := files[file.Name]; exists {
			t.Fatalf("duplicate ZIP entry %q", file.Name)
		}
		files[file.Name] = file
	}
	if len(windowsZoneDefaults) == 0 {
		t.Fatal("generated Windows-zone map is empty")
	}
	names := make([]string, 0, len(windowsZoneDefaults))
	for name := range windowsZoneDefaults {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		target := windowsZoneDefaults[name]
		file, ok := files[target]
		if !ok {
			t.Errorf("Windows zone %q target %q is absent", name, target)
			continue
		}
		reader, err := file.Open()
		if err != nil {
			t.Errorf("open %q: %v", target, err)
			continue
		}
		data, readErr := io.ReadAll(reader)
		closeErr := reader.Close()
		if readErr != nil {
			t.Errorf("read %q: %v", target, readErr)
			continue
		}
		if closeErr != nil {
			t.Errorf("close %q: %v", target, closeErr)
			continue
		}
		location, err := time.LoadLocationFromTZData(target, data)
		if err != nil {
			t.Errorf("load Windows zone %q target %q: %v", name, target, err)
			continue
		}
		if location.String() != target {
			t.Errorf("Windows zone %q loaded location %q, expected %q", name, location, target)
		}
	}
}

func TestWindowsZoneDefaultExamples(t *testing.T) {
	tests := map[string]string{
		"Pacific Standard Time":   "America/Los_Angeles",
		"Eastern Standard Time":   "America/New_York",
		"W. Europe Standard Time": "Europe/Berlin",
		"Romance Standard Time":   "Europe/Paris",
		"GMT Standard Time":       "Europe/London",
	}
	for name, expected := range tests {
		target, ok := windowsZoneDefault(name)
		if !ok || target != expected {
			t.Errorf("windowsZoneDefault(%q) = %q, %v; expected %q, true", name, target, ok, expected)
		}
	}
	if _, ok := windowsZoneDefault("Not a Windows zone"); ok {
		t.Fatal("unknown Windows zone unexpectedly resolved")
	}
}

func TestTimezoneLicenseNotices(t *testing.T) {
	tests := []struct {
		path     string
		contains string
	}{
		{"../../docs/licenses/Unicode-3.0.txt", "SPDX-License-Identifier: Unicode-3.0"},
		{"../../docs/licenses/Go-BSD-3-Clause.txt", "Redistribution and use"},
		{"../../docs/licenses/IANA-tzdb.txt", "public domain"},
	}
	for _, test := range tests {
		data, err := os.ReadFile(test.path)
		if err != nil {
			t.Error(err)
			continue
		}
		if !strings.Contains(string(data), test.contains) {
			t.Errorf("%s does not contain %q", test.path, test.contains)
		}
	}
}
