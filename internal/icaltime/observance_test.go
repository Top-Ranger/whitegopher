package icaltime

import (
	"testing"
	"time"

	"github.com/emersion/go-ical"
)

func testObservance(t *testing.T, name, dtstart, from, to string) *ical.Component {
	t.Helper()
	obs := ical.NewComponent(name)
	obs.Props[ical.PropDateTimeStart] = []ical.Prop{{Name: ical.PropDateTimeStart, Value: dtstart}}
	obs.Props[ical.PropTimezoneOffsetFrom] = []ical.Prop{{Name: ical.PropTimezoneOffsetFrom, Value: from}}
	obs.Props[ical.PropTimezoneOffsetTo] = []ical.Prop{{Name: ical.PropTimezoneOffsetTo, Value: to}}
	return obs
}

// driveZoneOnsets parses a single-observance zone and lazily generates onsets
// up to until through the production embeddedZone cursor engine, returning the
// cached sorted onsets or the generation error. This keeps onset tests on the
// same code path the evaluator uses.
func driveZoneOnsets(t *testing.T, obs *ical.Component, until time.Time) ([]onset, error) {
	t.Helper()
	zone := zoneComponent("Custom/Test")
	zone.Children = []*ical.Component{obs}
	ez, err := parseEmbeddedZone(zone, "Custom/Test")
	if err != nil {
		t.Fatal(err)
	}
	if err := ez.ensureUntil(until); err != nil {
		return nil, err
	}
	return ez.cache, nil
}

func TestParseObservanceValid(t *testing.T) {
	obs := testObservance(t, ical.CompTimezoneStandard, "20001105T020000", "-0400", "-0500")
	obs.Props[ical.PropTimezoneName] = []ical.Prop{{Name: ical.PropTimezoneName, Value: "EST"}}
	obs.Props[ical.PropRecurrenceRule] = []ical.Prop{{Name: ical.PropRecurrenceRule, Value: "FREQ=YEARLY;BYMONTH=11;BYDAY=1SU"}}
	obs.Props[ical.PropRecurrenceDates] = []ical.Prop{{Name: ical.PropRecurrenceDates, Value: "20150101T000000,20160101T000000"}}

	def, err := parseObservance(obs)
	if err != nil {
		t.Fatal(err)
	}
	if def.kind != observanceStandard {
		t.Errorf("kind = %d, expected standard", def.kind)
	}
	if def.dtstart.String() != "20001105T020000" {
		t.Errorf("dtstart = %s, expected 20001105T020000", def.dtstart.String())
	}
	if def.offsetFrom != -4*3600 {
		t.Errorf("offsetFrom = %d, expected %d", def.offsetFrom, -4*3600)
	}
	if def.offsetTo != -5*3600 {
		t.Errorf("offsetTo = %d, expected %d", def.offsetTo, -5*3600)
	}
	if def.tzname != "EST" {
		t.Errorf("tzname = %q, expected EST", def.tzname)
	}
	if def.rrule == nil {
		t.Error("rrule is nil, expected parsed rule")
	}
	if len(def.rdates) != 2 {
		t.Errorf("rdates count = %d, expected 2", len(def.rdates))
	}
}

func TestParseObservanceDaylight(t *testing.T) {
	obs := testObservance(t, ical.CompTimezoneDaylight, "20000312T020000", "-0500", "-0400")
	def, err := parseObservance(obs)
	if err != nil {
		t.Fatal(err)
	}
	if def.kind != observanceDaylight {
		t.Errorf("kind = %d, expected daylight", def.kind)
	}
}

func TestParseObservanceRejectsInvalid(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*ical.Component)
	}{
		{"wrong component name", func(obs *ical.Component) { obs.Name = "X-WRONG" }},
		{"missing DTSTART", func(obs *ical.Component) { delete(obs.Props, ical.PropDateTimeStart) }},
		{"multiple DTSTART", func(obs *ical.Component) {
			obs.Props[ical.PropDateTimeStart] = append(obs.Props[ical.PropDateTimeStart], ical.Prop{Name: ical.PropDateTimeStart, Value: "20010101T000000"})
		}},
		{"UTC DTSTART", func(obs *ical.Component) { obs.Props[ical.PropDateTimeStart][0].Value = "20001105T020000Z" }},
		{"zoned DTSTART", func(obs *ical.Component) {
			obs.Props[ical.PropDateTimeStart][0].Params = ical.Params{ical.ParamTimezoneID: []string{"America/New_York"}}
		}},
		{"missing TZOFFSETFROM", func(obs *ical.Component) { delete(obs.Props, ical.PropTimezoneOffsetFrom) }},
		{"missing TZOFFSETTO", func(obs *ical.Component) { delete(obs.Props, ical.PropTimezoneOffsetTo) }},
		{"unknown TZOFFSETFROM", func(obs *ical.Component) { obs.Props[ical.PropTimezoneOffsetFrom][0].Value = "-000000" }},
		{"unknown TZOFFSETTO", func(obs *ical.Component) { obs.Props[ical.PropTimezoneOffsetTo][0].Value = "-000000" }},
		{"invalid TZOFFSETFROM", func(obs *ical.Component) { obs.Props[ical.PropTimezoneOffsetFrom][0].Value = "+2500" }},
		{"multiple RRULE", func(obs *ical.Component) {
			obs.Props[ical.PropRecurrenceRule] = []ical.Prop{
				{Name: ical.PropRecurrenceRule, Value: "FREQ=YEARLY"},
				{Name: ical.PropRecurrenceRule, Value: "FREQ=MONTHLY"},
			}
		}},
		{"multiple TZNAME", func(obs *ical.Component) {
			obs.Props[ical.PropTimezoneName] = []ical.Prop{
				{Name: ical.PropTimezoneName, Value: "EST"},
				{Name: ical.PropTimezoneName, Value: "EDT"},
			}
		}},
		{"RDATE PERIOD", func(obs *ical.Component) {
			obs.Props[ical.PropRecurrenceDates] = []ical.Prop{{Name: ical.PropRecurrenceDates, Value: "20150101T000000/20150101T010000"}}
		}},
		{"RDATE UTC", func(obs *ical.Component) {
			obs.Props[ical.PropRecurrenceDates] = []ical.Prop{{Name: ical.PropRecurrenceDates, Value: "20150101T000000Z"}}
		}},
		{"RDATE empty value", func(obs *ical.Component) {
			obs.Props[ical.PropRecurrenceDates] = []ical.Prop{{Name: ical.PropRecurrenceDates, Value: ""}}
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			obs := testObservance(t, ical.CompTimezoneStandard, "20001105T020000", "-0400", "-0500")
			test.mutate(obs)
			if _, err := parseObservance(obs); StatusOf(err) != StatusInvalidValue {
				t.Fatalf("status = %s, expected invalid-value (error %v)", StatusOf(err), err)
			}
		})
	}
}

func TestParseObservanceUnsupportedRuleParts(t *testing.T) {
	tests := []struct {
		name  string
		rrule string
	}{
		{"BYWEEKNO", "FREQ=YEARLY;BYWEEKNO=2;BYDAY=MO"},
		{"BYYEARDAY", "FREQ=YEARLY;BYYEARDAY=100"},
		{"BYSETPOS", "FREQ=MONTHLY;BYDAY=MO;BYSETPOS=1"},
		{"BYSECOND", "FREQ=YEARLY;BYSECOND=30"},
		{"BYMINUTE", "FREQ=YEARLY;BYMINUTE=30"},
		{"BYHOUR", "FREQ=YEARLY;BYHOUR=9"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			obs := testObservance(t, ical.CompTimezoneStandard, "20001105T020000", "-0400", "-0500")
			obs.Props[ical.PropRecurrenceRule] = []ical.Prop{{Name: ical.PropRecurrenceRule, Value: test.rrule}}
			if _, err := parseObservance(obs); StatusOf(err) != StatusUnsupported {
				t.Fatalf("status = %s, expected unsupported (error %v)", StatusOf(err), err)
			}
		})
	}
}

func TestObservanceOnsetUTCCalculation(t *testing.T) {
	// onset UTC = local onset fields - TZOFFSETFROM
	obs := testObservance(t, ical.CompTimezoneStandard, "20001105T020000", "-0400", "-0500")
	def, err := parseObservance(obs)
	if err != nil {
		t.Fatal(err)
	}
	// Local 02:00:00 at offset -0400 = 06:00:00 UTC
	utc := def.onsetUTC(def.dtstart)
	expected := time.Date(2000, 11, 5, 6, 0, 0, 0, time.UTC)
	if !utc.Equal(expected) {
		t.Fatalf("onsetUTC = %s, expected %s", utc.Format(time.RFC3339), expected.Format(time.RFC3339))
	}
}

func TestObservanceOnsetsDeduplicateAndSort(t *testing.T) {
	obs := testObservance(t, ical.CompTimezoneStandard, "20000101T000000", "+0100", "+0200")
	// RDATE duplicates DTSTART and adds an earlier onset.
	obs.Props[ical.PropRecurrenceDates] = []ical.Prop{{Name: ical.PropRecurrenceDates, Value: "20000101T000000,19990101T000000"}}
	onsets, err := driveZoneOnsets(t, obs, time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if len(onsets) != 2 {
		t.Fatalf("onset count = %d, expected 2 (deduplicated)", len(onsets))
	}
	if !onsets[0].utc.Before(onsets[1].utc) {
		t.Fatal("onsets are not sorted")
	}
}

func TestObservanceOnsetsConflictingDefinitions(t *testing.T) {
	zone := zoneComponent("Custom/Conflict")
	obsA := testObservance(t, ical.CompTimezoneStandard, "20200101T000000", "+0100", "+0100")
	obsB := testObservance(t, ical.CompTimezoneStandard, "20200101T000000", "+0100", "+0200")
	zone.Children = []*ical.Component{obsA, obsB}
	// Parsing succeeds; the conflict surfaces when the onset is generated.
	ez, err := parseEmbeddedZone(zone, "Custom/Conflict")
	if err != nil {
		t.Fatal(err)
	}
	instant := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	if _, err := ez.OffsetAt(instant); StatusOf(err) != StatusInvalidValue {
		t.Fatalf("OffsetAt status = %s, expected invalid-value (error %v)", StatusOf(err), err)
	}
}

func TestObservanceOnsetsWorkCap(t *testing.T) {
	obs := testObservance(t, ical.CompTimezoneStandard, "20000101T000000", "+0100", "+0200")
	obs.Props[ical.PropRecurrenceRule] = []ical.Prop{{Name: ical.PropRecurrenceRule, Value: "FREQ=DAILY"}}
	// An open-ended daily rule from 2000 exceeds the MaxZoneOnsets cache cap
	// well before 2040; generation must stop with a sticky limit-exceeded.
	if _, err := driveZoneOnsets(t, obs, time.Date(2040, 1, 1, 0, 0, 0, 0, time.UTC)); StatusOf(err) != StatusLimitExceeded {
		t.Fatalf("status = %s, expected limit-exceeded (error %v)", StatusOf(err), err)
	}
}

func TestObservanceOnsetsRRULEUntilUTCInclusive(t *testing.T) {
	obs := testObservance(t, ical.CompTimezoneStandard, "20000101T000000", "+0000", "+0100")
	// DTSTART 2000-01-01 00:00 local at +0000 = 2000-01-01T00:00:00Z.
	// UNTIL=20000103T000000Z is inclusive; daily onsets on Jan 1, 2, 3.
	obs.Props[ical.PropRecurrenceRule] = []ical.Prop{{Name: ical.PropRecurrenceRule, Value: "FREQ=DAILY;UNTIL=20000103T000000Z"}}
	onsets, err := driveZoneOnsets(t, obs, time.Date(2000, 1, 10, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	// DTSTART + RRULE generates Jan 1, 2, 3 (UNTIL inclusive). DTSTART
	// deduplicates with the first RRULE onset.
	if len(onsets) != 3 {
		t.Fatalf("onset count = %d, expected 3", len(onsets))
	}
}

func TestEmbeddedZoneOffsetAt(t *testing.T) {
	zone := zoneComponent("Custom/DST")
	daylight := testObservance(t, ical.CompTimezoneDaylight, "20000312T020000", "-0500", "-0400")
	daylight.Props[ical.PropRecurrenceRule] = []ical.Prop{{Name: ical.PropRecurrenceRule, Value: "FREQ=YEARLY;BYMONTH=3;BYDAY=2SU"}}
	standard := testObservance(t, ical.CompTimezoneStandard, "20001105T020000", "-0400", "-0500")
	standard.Props[ical.PropRecurrenceRule] = []ical.Prop{{Name: ical.PropRecurrenceRule, Value: "FREQ=YEARLY;BYMONTH=11;BYDAY=1SU"}}
	zone.Children = []*ical.Component{daylight, standard}

	ez, err := parseEmbeddedZone(zone, "Custom/DST")
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name     string
		instant  string
		expected int
	}{
		{"winter standard", "2026-01-15T12:00:00Z", -5 * 3600},
		{"summer daylight", "2026-07-15T12:00:00Z", -4 * 3600},
		{"spring transition day after", "2026-03-08T08:00:00Z", -4 * 3600},
		{"fall transition day after", "2026-11-01T07:00:00Z", -5 * 3600},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			instant, err := time.Parse(time.RFC3339, test.instant)
			if err != nil {
				t.Fatal(err)
			}
			offset, err := ez.OffsetAt(instant)
			if err != nil {
				t.Fatal(err)
			}
			if offset != test.expected {
				t.Fatalf("offset = %d, expected %d", offset, test.expected)
			}
		})
	}
}

func TestEmbeddedZoneOffsetAtBeforeFirstOnset(t *testing.T) {
	zone := zoneComponent("Custom/Late")
	obs := testObservance(t, ical.CompTimezoneStandard, "20300101T000000", "+0900", "+1000")
	zone.Children = []*ical.Component{obs}
	ez, err := parseEmbeddedZone(zone, "Custom/Late")
	if err != nil {
		t.Fatal(err)
	}
	instant := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	if _, err := ez.OffsetAt(instant); StatusOf(err) != StatusZoneCoverage {
		t.Fatalf("status = %s, expected zone-coverage (error %v)", StatusOf(err), err)
	}
}

func TestEmbeddedZoneWallAtRoundTrip(t *testing.T) {
	zone := zoneComponent("Custom/Fixed")
	obs := testObservance(t, ical.CompTimezoneStandard, "19000101T000000", "+0530", "+0530")
	zone.Children = []*ical.Component{obs}
	ez, err := parseEmbeddedZone(zone, "Custom/Fixed")
	if err != nil {
		t.Fatal(err)
	}
	instant := time.Date(2026, 7, 1, 6, 30, 0, 0, time.UTC)
	wall, err := ez.WallAt(instant)
	if err != nil {
		t.Fatal(err)
	}
	if wall.Hour != 12 || wall.Minute != 0 {
		t.Fatalf("wall = %s, expected 12:00", wall.String())
	}
	if wall.TZID != "Custom/Fixed" {
		t.Fatalf("wall TZID = %q, expected Custom/Fixed", wall.TZID)
	}
}

func TestEmbeddedZoneAbbreviationAt(t *testing.T) {
	zone := zoneComponent("Custom/Named")
	obs := testObservance(t, ical.CompTimezoneStandard, "19000101T000000", "+0100", "+0100")
	obs.Props[ical.PropTimezoneName] = []ical.Prop{{Name: ical.PropTimezoneName, Value: "CET"}}
	zone.Children = []*ical.Component{obs}
	ez, err := parseEmbeddedZone(zone, "Custom/Named")
	if err != nil {
		t.Fatal(err)
	}
	instant := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	abbr, err := ez.AbbreviationAt(instant)
	if err != nil {
		t.Fatal(err)
	}
	if abbr != "CET" {
		t.Fatalf("abbreviation = %q, expected CET", abbr)
	}
}

func TestEmbeddedZoneAbbreviationFallsBackToTZID(t *testing.T) {
	zone := zoneComponent("Custom/NoName")
	obs := testObservance(t, ical.CompTimezoneStandard, "19000101T000000", "+0100", "+0100")
	zone.Children = []*ical.Component{obs}
	ez, err := parseEmbeddedZone(zone, "Custom/NoName")
	if err != nil {
		t.Fatal(err)
	}
	instant := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	abbr, err := ez.AbbreviationAt(instant)
	if err != nil {
		t.Fatal(err)
	}
	if abbr != "Custom/NoName" {
		t.Fatalf("abbreviation = %q, expected Custom/NoName", abbr)
	}
}

func TestParseEmbeddedZoneRejectsUnexpectedChildren(t *testing.T) {
	zone := zoneComponent("Custom/Bad")
	zone.Children = []*ical.Component{ical.NewComponent("X-UNEXPECTED")}
	if _, err := parseEmbeddedZone(zone, "Custom/Bad"); StatusOf(err) != StatusInvalidValue {
		t.Fatalf("status = %s, expected invalid-value (error %v)", StatusOf(err), err)
	}
}

func TestParseEmbeddedZoneRejectsEmpty(t *testing.T) {
	zone := zoneComponent("Custom/Empty")
	if _, err := parseEmbeddedZone(zone, "Custom/Empty"); StatusOf(err) != StatusInvalidValue {
		t.Fatalf("status = %s, expected invalid-value (error %v)", StatusOf(err), err)
	}
}

func TestZoneHasKnownOffsets(t *testing.T) {
	tests := []struct {
		name     string
		zone     *ical.Component
		expected bool
	}{
		{"no children", zoneComponent("Custom/Empty"), false},
		{"unknown offsets", func() *ical.Component {
			z := zoneComponent("Custom/Unknown")
			z.Children = []*ical.Component{testObservance(t, ical.CompTimezoneStandard, "20000101T000000", "-000000", "-000000")}
			return z
		}(), false},
		{"known from offset", func() *ical.Component {
			z := zoneComponent("Custom/Known")
			z.Children = []*ical.Component{testObservance(t, ical.CompTimezoneStandard, "20000101T000000", "+0100", "-000000")}
			return z
		}(), true},
		{"known to offset", func() *ical.Component {
			z := zoneComponent("Custom/Known")
			z.Children = []*ical.Component{testObservance(t, ical.CompTimezoneStandard, "20000101T000000", "-000000", "+0100")}
			return z
		}(), true},
		{"empty observance", func() *ical.Component {
			z := zoneComponent("Custom/Empty")
			z.Children = []*ical.Component{ical.NewComponent(ical.CompTimezoneStandard)}
			return z
		}(), false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := zoneHasKnownOffsets(test.zone); got != test.expected {
				t.Fatalf("zoneHasKnownOffsets = %v, expected %v", got, test.expected)
			}
		})
	}
}

func TestFixedZoneAdapter(t *testing.T) {
	zone := &fixedZoneAdapter{name: "Custom/Fixed", offset: 5*3600 + 30*60}
	offset, err := zone.OffsetAt(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || offset != 19800 {
		t.Fatalf("OffsetAt = %d, %v; expected 19800, nil", offset, err)
	}
	wall, err := zone.WallAt(time.Date(2026, 1, 1, 6, 30, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if wall.Hour != 12 || wall.Minute != 0 {
		t.Fatalf("WallAt hour/minute = %d:%d, expected 12:00", wall.Hour, wall.Minute)
	}
	abbr, err := zone.AbbreviationAt(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || abbr != "Custom/Fixed" {
		t.Fatalf("AbbreviationAt = %q, %v; expected Custom/Fixed, nil", abbr, err)
	}
}

func TestUTCZone(t *testing.T) {
	var zone Zone = utcZone{}
	offset, err := zone.OffsetAt(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || offset != 0 {
		t.Fatalf("OffsetAt = %d, %v; expected 0, nil", offset, err)
	}
	abbr, err := zone.AbbreviationAt(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || abbr != "UTC" {
		t.Fatalf("AbbreviationAt = %q, %v; expected UTC, nil", abbr, err)
	}
}
