package icaltime

import (
	"errors"
	"testing"
	"time"
)

// resolveWallInZone resolves a wall time through the production
// resolveWallWithZone path using the vendored IANA location for zone, and
// returns both the UTC instant and its local RFC3339 form in that zone.
func resolveWallInZone(t *testing.T, zoneName string, wall WallTime, gap GapPolicy) (time.Time, string, error) {
	t.Helper()
	evaluator := mustEvaluator(t, nil, nil)
	location, err := evaluator.loadLocation(zoneName)
	if err != nil {
		t.Fatal(err)
	}
	zone := &ianaZoneAdapter{location: location}
	instant, err := resolveWallWithZone(wall, zone, gap)
	if err != nil {
		return time.Time{}, "", err
	}
	return instant, instant.In(location).Format(time.RFC3339), nil
}

func TestResolveWallFoldChoosesFirstOccurrence(t *testing.T) {
	tests := []struct {
		name     string
		zone     string
		wall     WallTime
		expected string
	}{
		{
			name:     "New York",
			zone:     "America/New_York",
			wall:     WallTime{Year: 2026, Month: time.November, Day: 1, Hour: 1, Minute: 30, Form: FormZoned, TZID: "America/New_York"},
			expected: "2026-11-01T05:30:00Z",
		},
		{
			name:     "Berlin",
			zone:     "Europe/Berlin",
			wall:     WallTime{Year: 2026, Month: time.October, Day: 25, Hour: 2, Minute: 30, Form: FormZoned, TZID: "Europe/Berlin"},
			expected: "2026-10-25T00:30:00Z",
		},
		{
			name:     "Lord Howe 30 minutes",
			zone:     "Australia/Lord_Howe",
			wall:     WallTime{Year: 2026, Month: time.April, Day: 5, Hour: 1, Minute: 45, Form: FormZoned, TZID: "Australia/Lord_Howe"},
			expected: "2026-04-04T14:45:00Z",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			instant, _, err := resolveWallInZone(t, test.zone, test.wall, GapUsePreTransitionOffset)
			if err != nil {
				t.Fatal(err)
			}
			requireInstant(t, instant, test.expected)
			again, _, err := resolveWallInZone(t, test.zone, test.wall, GapReject)
			if err != nil {
				t.Fatal(err)
			}
			if !again.Equal(instant) {
				t.Fatalf("GapReject changed a repeated time: %s versus %s", again, instant)
			}
		})
	}
}

func TestResolveWallGapUsesPreTransitionOffset(t *testing.T) {
	tests := []struct {
		name            string
		zone            string
		wall            WallTime
		expected        string
		normalizedLocal string
	}{
		{
			name:            "New York",
			zone:            "America/New_York",
			wall:            WallTime{Year: 2026, Month: time.March, Day: 8, Hour: 2, Minute: 30, Form: FormZoned, TZID: "America/New_York"},
			expected:        "2026-03-08T07:30:00Z",
			normalizedLocal: "2026-03-08T03:30:00-04:00",
		},
		{
			name:            "Berlin",
			zone:            "Europe/Berlin",
			wall:            WallTime{Year: 2026, Month: time.March, Day: 29, Hour: 2, Minute: 30, Form: FormZoned, TZID: "Europe/Berlin"},
			expected:        "2026-03-29T01:30:00Z",
			normalizedLocal: "2026-03-29T03:30:00+02:00",
		},
		{
			name:            "Lord Howe 30 minutes",
			zone:            "Australia/Lord_Howe",
			wall:            WallTime{Year: 2026, Month: time.October, Day: 4, Hour: 2, Minute: 15, Form: FormZoned, TZID: "Australia/Lord_Howe"},
			expected:        "2026-10-03T15:45:00Z",
			normalizedLocal: "2026-10-04T02:45:00+11:00",
		},
		{
			name:            "Apia skipped day",
			zone:            "Pacific/Apia",
			wall:            WallTime{Year: 2011, Month: time.December, Day: 30, Hour: 12, Form: FormZoned, TZID: "Pacific/Apia"},
			expected:        "2011-12-30T22:00:00Z",
			normalizedLocal: "2011-12-31T12:00:00+14:00",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			instant, local, err := resolveWallInZone(t, test.zone, test.wall, GapUsePreTransitionOffset)
			if err != nil {
				t.Fatal(err)
			}
			requireInstant(t, instant, test.expected)
			if local != test.normalizedLocal {
				t.Fatalf("normalized local time = %s, expected %s", local, test.normalizedLocal)
			}
			if _, _, err := resolveWallInZone(t, test.zone, test.wall, GapReject); !errors.Is(err, ErrNonexistentWallTime) {
				t.Fatalf("GapReject error = %v, expected ErrNonexistentWallTime", err)
			}
		})
	}
}

func TestResolveWallOrdinaryTime(t *testing.T) {
	wall := WallTime{Year: 2026, Month: time.January, Day: 15, Hour: 12, Form: FormZoned, TZID: "America/New_York"}
	instant, _, err := resolveWallInZone(t, "America/New_York", wall, GapUsePreTransitionOffset)
	if err != nil {
		t.Fatal(err)
	}
	requireInstant(t, instant, "2026-01-15T17:00:00Z")
}
