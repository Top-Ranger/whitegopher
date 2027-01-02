package icaltime

import (
	"testing"

	"github.com/emersion/go-ical"
)

func TestParseUTCOffset(t *testing.T) {
	tests := []struct {
		value  string
		offset int
		ok     bool
	}{
		{"+0000", 0, true},
		{"+000000", 0, true},
		{"-0500", -18000, true},
		{"+053045", 19845, true},
		{"-033015", -12615, true},
		{"-000000", 0, false},
		{"+2400", 0, false},
		{"+0060", 0, false},
		{"+000060", 0, false},
		{"0500", 0, false},
		{"+05", 0, false},
		{"+05ab", 0, false},
	}
	for _, test := range tests {
		t.Run(test.value, func(t *testing.T) {
			offset, ok := parseUTCOffset(test.value)
			if offset != test.offset || ok != test.ok {
				t.Fatalf("parseUTCOffset(%q) = %d, %v; expected %d, %v", test.value, offset, ok, test.offset, test.ok)
			}
		})
	}
}

func TestFixedZoneOffsetAcceptsExactDefinitions(t *testing.T) {
	for _, name := range []string{ical.CompTimezoneStandard, ical.CompTimezoneDaylight} {
		zone := fixedZone("Custom/Fixed", "+053045")
		zone.Children[0].Name = name
		if offset, ok := fixedZoneOffset(zone); !ok || offset != 19845 {
			t.Fatalf("%s offset = %d, %v; expected 19845, true", name, offset, ok)
		}
	}
}

func TestFixedZoneOffsetRejectsUnsupportedDefinitions(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*ical.Component)
	}{
		{"missing DTSTART", func(zone *ical.Component) { delete(zone.Children[0].Props, ical.PropDateTimeStart) }},
		{"invalid DTSTART", func(zone *ical.Component) {
			zone.Children[0].Props[ical.PropDateTimeStart][0].Value = "19700230T000000"
		}},
		{"RRULE", func(zone *ical.Component) {
			zone.Children[0].Props[ical.PropRecurrenceRule] = []ical.Prop{{Name: ical.PropRecurrenceRule, Value: "FREQ=YEARLY"}}
		}},
		{"RDATE", func(zone *ical.Component) {
			zone.Children[0].Props[ical.PropRecurrenceDates] = []ical.Prop{{Name: ical.PropRecurrenceDates, Value: "19700101T000000"}}
		}},
		{"different offsets", func(zone *ical.Component) { zone.Children[0].Props[ical.PropTimezoneOffsetTo][0].Value = "+0600" }},
		{"unknown offset", func(zone *ical.Component) {
			zone.Children[0].Props[ical.PropTimezoneOffsetFrom][0].Value = "-000000"
			zone.Children[0].Props[ical.PropTimezoneOffsetTo][0].Value = "-000000"
		}},
		{"multiple observances", func(zone *ical.Component) {
			zone.Children = append(zone.Children, ical.NewComponent(ical.CompTimezoneDaylight))
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			zone := fixedZone("Custom/Fixed", "+0500")
			test.mutate(zone)
			if offset, ok := fixedZoneOffset(zone); ok {
				t.Fatalf("unsupported definition resolved as fixed offset %d", offset)
			}
		})
	}
}

func TestEvaluatorCachesParsedZones(t *testing.T) {
	zone := fixedZone("Custom/Fixed", "+0100")
	evaluator := mustEvaluator(t, calendarWithZones(zone), nil)
	zone.Children[0].Props[ical.PropTimezoneOffsetTo][0].Value = "+0200"
	instant, err := evaluator.DateTime(temporalProp("20260101T120000", "Custom/Fixed"))
	if err != nil {
		t.Fatal(err)
	}
	requireInstant(t, instant, "2026-01-01T11:00:00Z")
}
