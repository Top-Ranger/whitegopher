package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

const archivePath = "lib/time/zoneinfo.zip"

type metadata struct {
	Repository string `json:"repository"`
	GoVersion  string `json:"go_version"`
	Commit     string `json:"commit"`
	Path       string `json:"path"`
	SourceURL  string `json:"source_url"`
	SHA256     string `json:"sha256"`
	License    string `json:"license"`
	IANANotice string `json:"iana_notice"`
}

func main() {
	var update bool
	var commit, zipPath, metadataPath string
	flag.BoolVar(&update, "update", false, "copy the active Go toolchain archive and update metadata")
	flag.StringVar(&commit, "commit", "", "full Go source commit for -update")
	flag.StringVar(&zipPath, "zip", "testdata/zoneinfo.zip", "vendored IANA ZIP")
	flag.StringVar(&metadataPath, "metadata", "testdata/zoneinfo.source.json", "IANA provenance metadata")
	flag.Parse()
	var err error
	if update {
		err = updateArchive(zipPath, metadataPath, runtime.GOROOT(), runtime.Version(), commit)
	} else {
		err = verifyFiles(zipPath, metadataPath)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "tzdata:", err)
		os.Exit(1)
	}
}

func verifyFiles(zipPath, metadataPath string) error {
	zipData, err := os.ReadFile(zipPath)
	if err != nil {
		return err
	}
	metadataData, err := os.ReadFile(metadataPath)
	if err != nil {
		return err
	}
	return verify(zipData, metadataData)
}

func verify(zipData, metadataData []byte) error {
	meta, err := parseMetadata(metadataData)
	if err != nil {
		return err
	}
	if got := fmt.Sprintf("%x", sha256.Sum256(zipData)); got != meta.SHA256 {
		return fmt.Errorf("ZIP checksum is %s, metadata requires %s", got, meta.SHA256)
	}
	return validateArchive(zipData)
}

func parseMetadata(data []byte) (metadata, error) {
	var meta metadata
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&meta); err != nil {
		return meta, fmt.Errorf("parse metadata: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return meta, fmt.Errorf("metadata contains multiple JSON values")
		}
		return meta, fmt.Errorf("parse trailing metadata: %w", err)
	}
	if meta.Repository == "" || meta.GoVersion == "" || meta.Path == "" || meta.License == "" || meta.IANANotice == "" {
		return meta, fmt.Errorf("metadata has an empty required field")
	}
	if !validHex(meta.Commit, 40) || !validHex(meta.SHA256, 64) {
		return meta, fmt.Errorf("metadata commit or SHA-256 is invalid")
	}
	if meta.Path != archivePath {
		return meta, fmt.Errorf("metadata path is %q, expected %q", meta.Path, archivePath)
	}
	expectedURL := strings.TrimSuffix(meta.Repository, "/") + "/blob/" + meta.Commit + "/" + meta.Path
	if meta.SourceURL != expectedURL {
		return meta, fmt.Errorf("source URL %q does not match pinned commit and path %q", meta.SourceURL, expectedURL)
	}
	return meta, nil
}

func validHex(value string, length int) bool {
	if len(value) != length || strings.ToLower(value) != value {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func validArchiveEntryName(name string) bool {
	return name != "" && name != ".." && !strings.HasPrefix(name, "/") &&
		!strings.HasPrefix(name, "../") && !strings.Contains(name, "\\") &&
		path.Clean(name) == name && !strings.HasSuffix(name, "/")
}

func validateArchive(data []byte) error {
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return fmt.Errorf("open vendored IANA ZIP: %w", err)
	}
	if len(archive.File) == 0 {
		return fmt.Errorf("vendored IANA ZIP is empty")
	}
	seen := make(map[string]struct{}, len(archive.File))
	for _, file := range archive.File {
		if !validArchiveEntryName(file.Name) {
			return fmt.Errorf("vendored IANA ZIP has unsafe entry name %q", file.Name)
		}
		if _, exists := seen[file.Name]; exists {
			return fmt.Errorf("vendored IANA ZIP contains duplicate entry %q", file.Name)
		}
		seen[file.Name] = struct{}{}
		reader, err := file.Open()
		if err != nil {
			return fmt.Errorf("open ZIP entry %q: %w", file.Name, err)
		}
		_, copyErr := io.Copy(io.Discard, reader)
		closeErr := reader.Close()
		if copyErr != nil {
			return fmt.Errorf("read ZIP entry %q: %w", file.Name, copyErr)
		}
		if closeErr != nil {
			return fmt.Errorf("close ZIP entry %q: %w", file.Name, closeErr)
		}
	}
	return nil
}

func updateArchive(zipPath, metadataPath, goroot, version, commit string) error {
	if !strings.HasPrefix(version, "go1.") || strings.Contains(version, " ") {
		return fmt.Errorf("active Go version %q is not a release version", version)
	}
	if !validHex(commit, 40) {
		return fmt.Errorf("-update requires a full lowercase Go source commit")
	}
	data, err := os.ReadFile(filepath.Join(goroot, filepath.FromSlash(archivePath)))
	if err != nil {
		return err
	}
	meta := metadata{
		Repository: "https://github.com/golang/go",
		GoVersion:  version,
		Commit:     commit,
		Path:       archivePath,
		SourceURL:  "https://github.com/golang/go/blob/" + commit + "/" + archivePath,
		SHA256:     fmt.Sprintf("%x", sha256.Sum256(data)),
		License:    "BSD-3-Clause",
		IANANotice: "public domain",
	}
	metadataData, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	metadataData = append(metadataData, '\n')
	if err := verify(data, metadataData); err != nil {
		return err
	}
	if err := os.WriteFile(zipPath, data, 0o644); err != nil {
		return err
	}
	return os.WriteFile(metadataPath, metadataData, 0o644)
}
