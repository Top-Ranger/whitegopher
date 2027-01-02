package icaltime

import (
	"testing"
	"time"

	"github.com/emersion/go-ical"
)

func TestSelectFallbackPrecedence(t *testing.T) {
	query := &Fallback{Zone: fixedZone("Query", "+0200"), Source: ZoneSourceQuery}
	collection := &Fallback{Zone: fixedZone("Collection", "+0300"), Source: ZoneSourceCollection}
	if SelectFallback(query, collection) != query {
		t.Fatal("query fallback did not take precedence")
	}
	if SelectFallback(&Fallback{Source: ZoneSourceQuery}, collection) != collection {
		t.Fatal("empty query fallback did not yield to the collection")
	}
	if SelectFallback(nil, nil) != nil {
		t.Fatal("missing fallbacks did not select UTC")
	}
	floating := temporalProp("20260101T120000", "")
	tests := []struct {
		name     string
		fallback *Fallback
		expected string
	}{
		{"query", SelectFallback(query, collection), "2026-01-01T10:00:00Z"},
		{"collection", SelectFallback(nil, collection), "2026-01-01T09:00:00Z"},
		{"UTC", SelectFallback(nil, nil), "2026-01-01T12:00:00Z"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			evaluator := mustEvaluator(t, nil, test.fallback)
			instant, err := evaluator.DateTime(floating)
			if err != nil {
				t.Fatal(err)
			}
			requireInstant(t, instant, test.expected)
		})
	}
}

func TestUnsupportedQueryFallbackDoesNotYieldToCollection(t *testing.T) {
	query := &Fallback{Zone: zoneComponent("Custom/Unsupported"), Source: ZoneSourceQuery}
	collection := &Fallback{Zone: fixedZone("Collection", "+0300"), Source: ZoneSourceCollection}
	evaluator := mustEvaluator(t, nil, SelectFallback(query, collection))
	if _, err := evaluator.DateTime(temporalProp("20260101T120000", "")); StatusOf(err) != StatusUnknownZone {
		t.Fatalf("status = %s, expected unknown zone (error %v)", StatusOf(err), err)
	}
}

func TestExplicitValuesIgnoreFallback(t *testing.T) {
	fallback := &Fallback{Zone: fixedZone("Fallback", "+0900"), Source: ZoneSourceCollection}
	object := calendarWithZones(fixedZone("Custom/Fixed", "+0530"))
	evaluator := mustEvaluator(t, object, fallback)
	tests := []struct {
		name     string
		prop     *ical.Prop
		expected string
	}{
		{"UTC", temporalProp("20260701T120000Z", ""), "2026-07-01T12:00:00Z"},
		{"fixed TZID", temporalProp("20260701T120000", "Custom/Fixed"), "2026-07-01T06:30:00Z"},
		{"IANA TZID", temporalProp("20260701T120000", "America/New_York"), "2026-07-01T16:00:00Z"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			instant, err := evaluator.DateTime(test.prop)
			if err != nil {
				t.Fatal(err)
			}
			requireInstant(t, instant, test.expected)
		})
	}
}

func TestFixedDefinitionPrecedesNamedLocation(t *testing.T) {
	tests := []struct {
		name     string
		tzid     string
		offset   string
		expected string
	}{
		{"IANA", "America/New_York", "+0530", "2026-07-01T06:30:00Z"},
		{"Windows", "Eastern Standard Time", "+0545", "2026-07-01T06:15:00Z"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			evaluator := mustEvaluator(t, calendarWithZones(fixedZone(test.tzid, test.offset)), nil)
			instant, err := evaluator.DateTime(temporalProp("20260701T120000", test.tzid))
			if err != nil {
				t.Fatal(err)
			}
			requireInstant(t, instant, test.expected)
		})
	}
}

func TestHintAndWindowsResolution(t *testing.T) {
	parameterHint := zoneComponent("Custom/ParameterHint")
	parameterHint.Props.Get(ical.PropTimezoneID).Params.Set("X-LIC-LOCATION", "America/New_York")
	propertyHint := zoneComponent("Custom/PropertyHint")
	propertyHint.Props.SetText("X-LIC-LOCATION", "Europe/Berlin")
	direct := zoneComponent("Europe/Berlin")
	direct.Props.Get(ical.PropTimezoneID).Params.Set("X-LIC-LOCATION", "America/New_York")
	object := calendarWithZones(parameterHint, propertyHint, direct)
	evaluator := mustEvaluator(t, object, nil)
	tests := []struct {
		name     string
		tzid     string
		expected string
	}{
		{"parameter hint", "Custom/ParameterHint", "2026-07-01T16:00:00Z"},
		{"property hint", "Custom/PropertyHint", "2026-07-01T10:00:00Z"},
		{"direct IANA beats hint", "Europe/Berlin", "2026-07-01T10:00:00Z"},
		{"Windows default", "Eastern Standard Time", "2026-07-01T16:00:00Z"},
		{"Windows exact case", "eastern standard time", ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			instant, err := evaluator.DateTime(temporalProp("20260701T120000", test.tzid))
			if test.expected == "" {
				if StatusOf(err) != StatusUnknownZone {
					t.Fatalf("status = %s, expected unknown zone (error %v)", StatusOf(err), err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			requireInstant(t, instant, test.expected)
		})
	}
}

func TestUnknownZoneNeverSubstitutesUTC(t *testing.T) {
	evaluator := mustEvaluator(t, calendarWithZones(zoneComponent("Custom/Unknown")), nil)
	if instant, err := evaluator.DateTime(temporalProp("20260101T120000", "Custom/Unknown")); StatusOf(err) != StatusUnknownZone || !instant.IsZero() {
		t.Fatalf("instant/status = %s/%s, expected zero/unknown (error %v)", instant, StatusOf(err), err)
	}
	fallbackEvaluator := mustEvaluator(t, nil, &Fallback{Zone: zoneComponent("Custom/Unknown"), Source: ZoneSourceQuery})
	if _, err := fallbackEvaluator.DateTime(temporalProp("20260101T120000", "")); StatusOf(err) != StatusUnknownZone {
		t.Fatalf("floating fallback status = %s, expected unknown zone", StatusOf(err))
	}
	instant, err := fallbackEvaluator.DateTime(temporalProp("20260101T120000Z", ""))
	if err != nil {
		t.Fatal(err)
	}
	requireInstant(t, instant, "2026-01-01T12:00:00Z")
}

func TestUnknownFixedOffsetNeverSubstitutesUTC(t *testing.T) {
	evaluator := mustEvaluator(t, calendarWithZones(fixedZone("Custom/UnknownOffset", "-000000")), nil)
	if _, err := evaluator.DateTime(temporalProp("20260101T120000", "Custom/UnknownOffset")); StatusOf(err) != StatusUnknownZone {
		t.Fatalf("status = %s, expected unknown zone (error %v)", StatusOf(err), err)
	}
}

func TestFullEmbeddedZoneUsesNamedLocation(t *testing.T) {
	zone := zoneComponent("America/New_York")
	zone.Children = []*ical.Component{
		ical.NewComponent(ical.CompTimezoneStandard),
		ical.NewComponent(ical.CompTimezoneDaylight),
	}
	evaluator := mustEvaluator(t, calendarWithZones(zone), nil)
	instant, err := evaluator.DateTime(temporalProp("20260701T120000", "America/New_York"))
	if err != nil {
		t.Fatal(err)
	}
	requireInstant(t, instant, "2026-07-01T16:00:00Z")
}

func TestDateSpanAcrossDST(t *testing.T) {
	fallback := &Fallback{Zone: zoneComponent("America/New_York"), Source: ZoneSourceCollection}
	evaluator := mustEvaluator(t, nil, fallback)
	tests := []struct {
		name          string
		start         string
		end           string
		expectedStart string
		expectedEnd   string
		hours         int
	}{
		{"spring default end", "20260308", "", "2026-03-08T05:00:00Z", "2026-03-09T04:00:00Z", 23},
		{"fall default end", "20261101", "", "2026-11-01T04:00:00Z", "2026-11-02T05:00:00Z", 25},
		{"explicit exclusive end", "20260307", "20260309", "2026-03-07T05:00:00Z", "2026-03-09T04:00:00Z", 47},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var endProp *ical.Prop
			if test.end != "" {
				endProp = dateProp(test.end)
			}
			span, err := evaluator.DateSpan(dateProp(test.start), endProp)
			if err != nil {
				t.Fatal(err)
			}
			requireInstant(t, span.Start, test.expectedStart)
			requireInstant(t, span.End, test.expectedEnd)
			if got := int(span.End.Sub(span.Start) / time.Hour); got != test.hours {
				t.Fatalf("span duration = %d hours, expected %d", got, test.hours)
			}
			location, err := evaluator.loadLocation("America/New_York")
			if err != nil {
				t.Fatal(err)
			}
			if hour, minute, second := span.End.In(location).Clock(); hour != 0 || minute != 0 || second != 0 {
				t.Fatalf("exclusive end is not local midnight: %s", span.End.In(location))
			}
		})
	}
}

func TestDateSpanRejectsInvalidRanges(t *testing.T) {
	evaluator := mustEvaluator(t, nil, nil)
	for _, end := range []string{"20260101", "20251231"} {
		if _, err := evaluator.DateSpan(dateProp("20260101"), dateProp(end)); StatusOf(err) != StatusInvalidValue {
			t.Fatalf("end %s status = %s, expected invalid value", end, StatusOf(err))
		}
	}
	if _, err := evaluator.DateSpan(temporalProp("20260101T000000", ""), nil); StatusOf(err) != StatusInvalidValue {
		t.Fatalf("DATE-TIME start status = %s, expected invalid value", StatusOf(err))
	}
}

func TestDateSpanUsesSelectedFallback(t *testing.T) {
	query := &Fallback{Zone: fixedZone("Query", "+0200"), Source: ZoneSourceQuery}
	collection := &Fallback{Zone: fixedZone("Collection", "+0300"), Source: ZoneSourceCollection}
	evaluator := mustEvaluator(t, nil, SelectFallback(query, collection))
	span, err := evaluator.DateSpan(dateProp("20260101"), nil)
	if err != nil {
		t.Fatal(err)
	}
	requireInstant(t, span.Start, "2025-12-31T22:00:00Z")
	requireInstant(t, span.End, "2026-01-01T22:00:00Z")
}

func TestEvaluatorValidatesZoneDefinitions(t *testing.T) {
	duplicate := calendarWithZones(zoneComponent("Duplicate"), zoneComponent("Duplicate"))
	if _, err := NewEvaluator(duplicate, nil); StatusOf(err) != StatusInvalidValue {
		t.Fatalf("duplicate zone status = %s, expected invalid value", StatusOf(err))
	}
	missingTZID := ical.NewComponent(ical.CompTimezone)
	if _, err := NewEvaluator(nil, &Fallback{Zone: missingTZID}); StatusOf(err) != StatusInvalidValue {
		t.Fatalf("missing TZID status = %s, expected invalid value", StatusOf(err))
	}
}
