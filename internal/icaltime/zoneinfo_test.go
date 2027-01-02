package icaltime

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestLocationCacheIsPerEvaluator(t *testing.T) {
	first := mustEvaluator(t, nil, nil)
	firstLocation, err := first.loadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	cachedLocation, err := first.loadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	if firstLocation != cachedLocation {
		t.Fatal("same evaluator loaded the location twice")
	}
	second := mustEvaluator(t, nil, nil)
	secondLocation, err := second.loadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	if firstLocation == secondLocation {
		t.Fatal("evaluators share a mutable location cache")
	}
	instant, err := first.DateTime(temporalProp("20260701T120000", "Eastern Standard Time"))
	if err != nil {
		t.Fatal(err)
	}
	requireInstant(t, instant, "2026-07-01T16:00:00Z")
	if len(first.locations) != 2 {
		t.Fatalf("location cache has %d entries, expected 2 (Windows alias did not reuse the cached IANA target)", len(first.locations))
	}
	if _, err := first.loadLocation("Custom/Missing"); StatusOf(err) != StatusUnknownZone {
		t.Fatalf("missing zone status = %s", StatusOf(err))
	}
	if _, err := first.loadLocation("Custom/Missing"); StatusOf(err) != StatusUnknownZone {
		t.Fatalf("cached missing zone status = %s", StatusOf(err))
	}
	if len(first.locations) != 3 {
		t.Fatalf("location cache has %d entries, expected 3", len(first.locations))
	}
}

func TestResolutionIgnoresHostZoneinfo(t *testing.T) {
	utcData := readZoneinfoTestEntry(t, "UTC")
	hostRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(hostRoot, "America"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(hostRoot, "Host"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hostRoot, "America", "New_York"), utcData, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hostRoot, "Host", "Only"), utcData, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZONEINFO", hostRoot)
	first := mustEvaluator(t, nil, nil)
	firstInstant, err := first.DateTime(temporalProp("20260701T120000", "America/New_York"))
	if err != nil {
		t.Fatal(err)
	}
	requireInstant(t, firstInstant, "2026-07-01T16:00:00Z")
	if _, err := first.DateTime(temporalProp("20260701T120000", "Host/Only")); StatusOf(err) != StatusUnknownZone {
		t.Fatalf("host-only zone status = %s, expected unknown zone (error %v)", StatusOf(err), err)
	}
	t.Setenv("ZONEINFO", t.TempDir())
	second := mustEvaluator(t, nil, nil)
	secondInstant, err := second.DateTime(temporalProp("20260701T120000", "America/New_York"))
	if err != nil {
		t.Fatal(err)
	}
	requireInstant(t, secondInstant, "2026-07-01T16:00:00Z")
	if !firstInstant.Equal(secondInstant) {
		t.Fatalf("host ZONEINFO changed the result: %s versus %s", firstInstant, secondInstant)
	}
}

func TestZoneinfoLoaderConcurrent(t *testing.T) {
	const workers = 16
	var wait sync.WaitGroup
	errors := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			location, err := loadZoneinfoLocation("America/New_York")
			if err != nil {
				errors <- err
				return
			}
			_, offset := time.Date(2026, time.July, 1, 12, 0, 0, 0, location).Zone()
			if offset != -4*3600 {
				errors <- fmt.Errorf("offset = %d, expected %d", offset, -4*3600)
			}
		}()
	}
	wait.Wait()
	close(errors)
	for err := range errors {
		t.Error(err)
	}
}

func readZoneinfoTestEntry(t *testing.T, name string) []byte {
	t.Helper()
	index, err := openZoneinfoIndex()
	if err != nil {
		t.Fatal(err)
	}
	file := index.files[name]
	if file == nil {
		t.Fatalf("test ZIP entry %q is missing", name)
	}
	reader, err := file.Open()
	if err != nil {
		t.Fatal(err)
	}
	data, readErr := io.ReadAll(reader)
	closeErr := reader.Close()
	if readErr != nil {
		t.Fatal(readErr)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
	return data
}
