package icaltime

import (
	"testing"
	"time"

	"github.com/emersion/go-ical"
)

func TestParseWallTimeForms(t *testing.T) {
	tests := []struct {
		name     string
		prop     *ical.Prop
		form     ValueForm
		tzid     string
		expected string
	}{
		{"date", dateProp("20260308"), FormDate, "", "2026-03-08T00:00:00Z"},
		{"floating", temporalProp("20260308T123045", ""), FormFloating, "", "2026-03-08T12:30:45Z"},
		{"UTC", temporalProp("20260308T123045Z", ""), FormUTC, "", "2026-03-08T12:30:45Z"},
		{"zoned", temporalProp("20260308T123045", "Europe/Berlin"), FormZoned, "Europe/Berlin", "2026-03-08T12:30:45Z"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			wall, err := ParseWallTime(test.prop)
			if err != nil {
				t.Fatal(err)
			}
			if wall.Form != test.form || wall.TZID != test.tzid {
				t.Fatalf("form/TZID = %v/%q, expected %v/%q", wall.Form, wall.TZID, test.form, test.tzid)
			}
			requireInstant(t, wall.Naive(), test.expected)
			if got := wall.AddDate(0, 0, 1); got.Form != wall.Form || got.TZID != wall.TZID || !got.Naive().After(wall.Naive()) {
				t.Fatalf("AddDate did not preserve the wall value: %+v", got)
			}
		})
	}
}

func TestParseWallTimeRejectsInvalidValues(t *testing.T) {
	dateWithZone := dateProp("20260308")
	dateWithZone.Params.Set(ical.ParamTimezoneID, "Europe/Berlin")
	utcWithZone := temporalProp("20260308T123045Z", "Europe/Berlin")
	wrongType := temporalProp("20260308T123045", "")
	wrongType.SetValueType(ical.ValueText)
	tests := []struct {
		name string
		prop *ical.Prop
	}{
		{"nil", nil},
		{"invalid date", dateProp("20260230")},
		{"date with TZID", dateWithZone},
		{"UTC with TZID", utcWithZone},
		{"lowercase UTC suffix", temporalProp("20260308T123045z", "")},
		{"missing time", temporalProp("20260308", "")},
		{"invalid seconds", temporalProp("20260308T123060", "")},
		{"wrong value type", wrongType},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := ParseWallTime(test.prop); StatusOf(err) != StatusInvalidValue {
				t.Fatalf("status = %s, expected %s (error %v)", StatusOf(err), StatusInvalidValue, err)
			}
		})
	}
}

func TestStatusOf(t *testing.T) {
	if StatusOf(nil) != StatusResolved {
		t.Fatal("nil error is not resolved")
	}
	if StatusOf(ErrNonexistentWallTime) != StatusError {
		t.Fatal("ordinary sentinel error has an unexpected status")
	}
	if StatusOf(unknownZonef("X", "missing")) != StatusUnknownZone {
		t.Fatal("typed unknown zone lost its status")
	}
}

func TestWallTimeValidation(t *testing.T) {
	wall := WallTime{Year: 2026, Month: time.February, Day: 30, Form: FormFloating}
	if _, err := resolveWallWithZone(wall, utcZone{}, GapUsePreTransitionOffset); StatusOf(err) != StatusInvalidValue {
		t.Fatalf("invalid wall time status = %s, error %v", StatusOf(err), err)
	}
}
