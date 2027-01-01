package icaltime

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"path"
	"strings"
	"sync"
	"time"
)

type zoneinfoIndex struct {
	files map[string]*zip.File
}

type locationResult struct {
	location *time.Location
	err      error
}

var zoneinfoIndexOnce = sync.OnceValues(openZoneinfoIndex)

func openZoneinfoIndex() (*zoneinfoIndex, error) {
	archive, err := zip.NewReader(bytes.NewReader(zoneinfoZIP), int64(len(zoneinfoZIP)))
	if err != nil {
		return nil, fmt.Errorf("icaltime: open embedded zoneinfo: %w", err)
	}
	if len(archive.File) == 0 {
		return nil, fmt.Errorf("icaltime: embedded zoneinfo is empty")
	}
	index := &zoneinfoIndex{files: make(map[string]*zip.File, len(archive.File))}
	for _, file := range archive.File {
		if !validZoneinfoName(file.Name) {
			return nil, fmt.Errorf("icaltime: embedded zoneinfo has unsafe entry %q", file.Name)
		}
		if _, exists := index.files[file.Name]; exists {
			return nil, fmt.Errorf("icaltime: embedded zoneinfo has duplicate entry %q", file.Name)
		}
		index.files[file.Name] = file
	}
	return index, nil
}

func validZoneinfoName(name string) bool {
	return name != "" && name != ".." && !strings.HasPrefix(name, "/") &&
		!strings.HasPrefix(name, "../") && !strings.Contains(name, "\\") &&
		path.Clean(name) == name && !strings.HasSuffix(name, "/")
}

func loadZoneinfoLocation(name string) (*time.Location, error) {
	index, err := zoneinfoIndexOnce()
	if err != nil {
		return nil, err
	}
	file, ok := index.files[name]
	if !ok {
		return nil, unknownZonef(name, "zone is absent from the vendored IANA data")
	}
	reader, err := file.Open()
	if err != nil {
		return nil, fmt.Errorf("icaltime: open embedded zone %q: %w", name, err)
	}
	data, readErr := io.ReadAll(reader)
	closeErr := reader.Close()
	if readErr != nil {
		return nil, fmt.Errorf("icaltime: read embedded zone %q: %w", name, readErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("icaltime: close embedded zone %q: %w", name, closeErr)
	}
	location, err := time.LoadLocationFromTZData(name, data)
	if err != nil {
		return nil, fmt.Errorf("icaltime: parse embedded zone %q: %w", name, err)
	}
	return location, nil
}

func (e *Evaluator) loadLocation(name string) (*time.Location, error) {
	if result, ok := e.locations[name]; ok {
		return result.location, result.err
	}
	location, err := loadZoneinfoLocation(name)
	if e.locations == nil {
		e.locations = make(map[string]locationResult)
	}
	e.locations[name] = locationResult{location: location, err: err}
	return location, err
}
