package icaltime

import (
	"testing"

	"github.com/emersion/go-ical"
)

// seriesMatchFixture builds a daily UTC master (09:00-10:00 from 2026-03-01,
// COUNT=3) with a moved override of the 2026-03-02 identity to 15:00-16:00.
func seriesMatchFixture(t *testing.T) (*Evaluator, *ical.Component, *ical.Component) {
	t.Helper()
	master := testEvent(temporalProp("20260301T090000Z", ""))
	testTemporalProperty(master, ical.PropDateTimeEnd, "20260301T100000Z", "")
	testProperty(master, ical.PropRecurrenceRule, "FREQ=DAILY;COUNT=3")
	override := recurringOverride("20260302T090000Z", "20260302T150000Z", "20260302T160000Z")
	evaluator := mustEvaluator(t, calendarWithZones(master, override), nil)
	return evaluator, master, override
}

func TestMatchInstancesRecurrenceSet(t *testing.T) {
	evaluator, master, override := seriesMatchFixture(t)
	result := evaluator.MatchInstances(master, Window{})
	requireResultStatus(t, result, StatusResolved)
	requireResultStarts(t, result,
		"2026-03-01T09:00:00Z",
		"2026-03-02T15:00:00Z",
		"2026-03-03T09:00:00Z",
	)
	if result.Instances[1].Source != override {
		t.Fatal("override instance does not reference its source component")
	}
	// The moved-away original slot defines no instance.
	original := evaluator.MatchInstances(master, utcWindow("2026-03-02T09:00:00Z", "2026-03-02T10:00:00Z"))
	requireResultStatus(t, original, StatusResolved)
	requireResultStarts(t, original)
	// Evaluating the override component selects its own current instance.
	moved := evaluator.MatchInstances(override, utcWindow("2026-03-02T15:00:00Z", "2026-03-02T16:00:00Z"))
	requireResultStatus(t, moved, StatusResolved)
	requireResultStarts(t, moved, "2026-03-02T15:00:00Z")
	if moved.Instances[0].Source != override {
		t.Fatal("override evaluation returned a master-sourced instance")
	}
	// A VJOURNAL without DTSTART defines no instances and is complete.
	empty := evaluator.MatchInstances(matchTestComponent(ical.CompJournal), Window{})
	requireResultStatus(t, empty, StatusResolved)
	requireResultStarts(t, empty)
	// Unsupported component types stay typed unsupported.
	unsupported := evaluator.MatchInstances(matchTestComponent(ical.CompFreeBusy), Window{})
	requireResultStatus(t, unsupported, StatusUnsupported)
}

func TestMatchPropertyRecurrenceSeries(t *testing.T) {
	evaluator, master, override := seriesMatchFixture(t)
	for _, probe := range []struct {
		name      string
		component *ical.Component
		property  string
		window    Window
		want      bool
	}{
		{"master dtstart initial", master, ical.PropDateTimeStart, utcWindow("2026-03-01T09:00:00Z", "2026-03-01T10:00:00Z"), true},
		{"master dtstart original slot", master, ical.PropDateTimeStart, utcWindow("2026-03-02T09:00:00Z", "2026-03-02T10:00:00Z"), false},
		{"master dtstart moved", master, ical.PropDateTimeStart, utcWindow("2026-03-02T15:00:00Z", "2026-03-02T16:00:00Z"), true},
		{"master dtstart ordinary", master, ical.PropDateTimeStart, utcWindow("2026-03-03T09:00:00Z", "2026-03-03T10:00:00Z"), true},
		{"override dtstart moved", override, ical.PropDateTimeStart, utcWindow("2026-03-02T15:00:00Z", "2026-03-02T16:00:00Z"), true},
		{"override dtstart original slot", override, ical.PropDateTimeStart, utcWindow("2026-03-02T09:00:00Z", "2026-03-02T10:00:00Z"), false},
		{"master dtend initial", master, ical.PropDateTimeEnd, utcWindow("2026-03-01T10:00:00Z", "2026-03-01T11:00:00Z"), true},
		{"master dtend original slot", master, ical.PropDateTimeEnd, utcWindow("2026-03-02T10:00:00Z", "2026-03-02T11:00:00Z"), false},
		{"master dtend moved", master, ical.PropDateTimeEnd, utcWindow("2026-03-02T16:00:00Z", "2026-03-02T17:00:00Z"), true},
		{"master dtend ordinary", master, ical.PropDateTimeEnd, utcWindow("2026-03-03T10:00:00Z", "2026-03-03T11:00:00Z"), true},
		{"override dtend moved", override, ical.PropDateTimeEnd, utcWindow("2026-03-02T16:00:00Z", "2026-03-02T17:00:00Z"), true},
	} {
		t.Run(probe.name, func(t *testing.T) {
			got, err := evaluator.MatchProperty(probe.component, probe.property, probe.window)
			requireMatch(t, got, err, probe.want)
		})
	}
}

func TestMatchPropertyToDoSeriesDue(t *testing.T) {
	master := ical.NewComponent(ical.CompToDo)
	master.Props.SetText(ical.PropUID, "u")
	testTemporalProperty(master, ical.PropDateTimeStart, "20260301T090000Z", "")
	testProperty(master, ical.PropDuration, "PT2H")
	testProperty(master, ical.PropRecurrenceRule, "FREQ=DAILY;COUNT=2")
	override := ical.NewComponent(ical.CompToDo)
	override.Props.SetText(ical.PropUID, "u")
	testProperty(override, ical.PropRecurrenceID, "20260302T090000Z")
	testTemporalProperty(override, ical.PropDateTimeStart, "20260302T150000Z", "")
	testProperty(override, ical.PropDuration, "PT1H")
	evaluator := mustEvaluator(t, calendarWithZones(master, override), nil)
	// Effective DUE values come from each instance's own start and duration:
	// the initial instance is due at 11:00, the moved override at 16:00, and
	// the moved-away original slot defines no instance.
	for _, probe := range []struct {
		name   string
		window Window
		want   bool
	}{
		{"initial due", utcWindow("2026-03-01T11:00:00Z", "2026-03-01T12:00:00Z"), true},
		{"original slot due", utcWindow("2026-03-02T11:00:00Z", "2026-03-02T12:00:00Z"), false},
		{"moved due", utcWindow("2026-03-02T16:00:00Z", "2026-03-02T17:00:00Z"), true},
		{"moved due from override", utcWindow("2026-03-02T16:00:00Z", "2026-03-02T17:00:00Z"), true},
	} {
		t.Run(probe.name, func(t *testing.T) {
			component := master
			if probe.name == "moved due from override" {
				component = override
			}
			got, err := evaluator.MatchProperty(component, ical.PropDue, probe.window)
			requireMatch(t, got, err, probe.want)
		})
	}
}

func TestMatchOriginalOccurrence(t *testing.T) {
	evaluator, master, override := seriesMatchFixture(t)
	ridProp := temporalProp("20260302T090000Z", "")
	rid, err := ParseWallTime(ridProp)
	if err != nil {
		t.Fatal(err)
	}
	// The original-time half of limiting tests the pre-override span only.
	got, err := evaluator.MatchOriginalOccurrence(master, rid, utcWindow("2026-03-02T09:00:00Z", "2026-03-02T10:00:00Z"))
	requireMatch(t, got, err, true)
	got, err = evaluator.MatchOriginalOccurrence(master, rid, utcWindow("2026-03-02T15:00:00Z", "2026-03-02T16:00:00Z"))
	requireMatch(t, got, err, false)
	got, err = evaluator.MatchOriginalOccurrence(master, rid, utcWindow("2026-03-03T09:00:00Z", "2026-03-03T10:00:00Z"))
	requireMatch(t, got, err, false)
	// A component that is itself an override is not a recurrence master.
	got, err = evaluator.MatchOriginalOccurrence(override, rid, Window{})
	requireMatchStatus(t, got, err, false, StatusInvalidValue)
	// The recurrence identity form must match the master's DTSTART form.
	zonedMaster := testEvent(temporalProp("20260301T090000", "America/New_York"))
	testProperty(zonedMaster, ical.PropRecurrenceRule, "FREQ=DAILY;COUNT=2")
	zonedEvaluator := mustEvaluator(t, calendarWithZones(zonedMaster), nil)
	got, err = zonedEvaluator.MatchOriginalOccurrence(zonedMaster, rid, Window{})
	requireMatchStatus(t, got, err, false, StatusInvalidValue)
}

// rangeImpactFixture builds a daily UTC master (09:00-10:00 from 2026-06-01,
// COUNT=4) with a RANGE=THISANDFUTURE override that moves the 2026-06-02
// identity to 2026-06-05T12:00Z (+75h), shifting the 06-03 and 06-04
// identities to 06-06 and 06-07 at 12:00Z.
func rangeImpactFixture(t *testing.T) (*Evaluator, *ical.Component, *ical.Component) {
	t.Helper()
	master := testEvent(temporalProp("20260601T090000Z", ""))
	testTemporalProperty(master, ical.PropDateTimeEnd, "20260601T100000Z", "")
	testProperty(master, ical.PropRecurrenceRule, "FREQ=DAILY;COUNT=4")
	override := recurringOverride("20260602T090000Z", "20260605T120000Z", "20260605T130000Z")
	override.Props[ical.PropRecurrenceID][0].Params.Set(ical.ParamRange, "THISANDFUTURE")
	evaluator := mustEvaluator(t, calendarWithZones(master, override), nil)
	return evaluator, master, override
}

func TestMatchRangeImpact(t *testing.T) {
	evaluator, master, override := rangeImpactFixture(t)
	for _, probe := range []struct {
		name   string
		window Window
		want   bool
	}{
		{"rid original span", utcWindow("2026-06-02T09:00:00Z", "2026-06-02T10:00:00Z"), true},
		{"affected original span", utcWindow("2026-06-03T09:00:00Z", "2026-06-03T10:00:00Z"), true},
		{"affected shifted span", utcWindow("2026-06-06T12:00:00Z", "2026-06-06T13:00:00Z"), true},
		{"last affected shifted span", utcWindow("2026-06-07T12:00:00Z", "2026-06-07T13:00:00Z"), true},
		{"before range", utcWindow("2026-06-01T09:00:00Z", "2026-06-01T10:00:00Z"), false},
		{"after series", utcWindow("2026-06-10T09:00:00Z", "2026-06-10T10:00:00Z"), false},
		{"open window", Window{}, true},
	} {
		t.Run(probe.name, func(t *testing.T) {
			got, err := evaluator.MatchRangeImpact(master, override, probe.window)
			requireMatch(t, got, err, probe.want)
		})
	}
	// A plain override is not a RANGE=THISANDFUTURE override.
	plain := recurringOverride("20260602T090000Z", "20260605T120000Z", "20260605T130000Z")
	got, err := evaluator.MatchRangeImpact(master, plain, Window{})
	requireMatchStatus(t, got, err, false, StatusInvalidValue)
}

func TestMatchRangeImpactExcludesSeparateLaterOverride(t *testing.T) {
	master := testEvent(temporalProp("20260601T090000Z", ""))
	testTemporalProperty(master, ical.PropDateTimeEnd, "20260601T100000Z", "")
	testProperty(master, ical.PropRecurrenceRule, "FREQ=DAILY;COUNT=4")
	rangeOverride := recurringOverride("20260602T090000Z", "20260605T120000Z", "20260605T130000Z")
	rangeOverride.Props[ical.PropRecurrenceID][0].Params.Set(ical.ParamRange, "THISANDFUTURE")
	later := recurringOverride("20260603T090000Z", "20260603T200000Z", "20260603T210000Z")
	evaluator := mustEvaluator(t, calendarWithZones(master, rangeOverride, later), nil)
	// The separate later override's own current time is not range impact; it
	// is tested through MatchComponent instead.
	got, err := evaluator.MatchRangeImpact(master, rangeOverride, utcWindow("2026-06-03T20:00:00Z", "2026-06-03T21:00:00Z"))
	requireMatch(t, got, err, false)
	// Identities after the separate override still impact by original time.
	got, err = evaluator.MatchRangeImpact(master, rangeOverride, utcWindow("2026-06-04T09:00:00Z", "2026-06-04T10:00:00Z"))
	requireMatch(t, got, err, true)
	// ... and by shifted time.
	got, err = evaluator.MatchRangeImpact(master, rangeOverride, utcWindow("2026-06-07T12:00:00Z", "2026-06-07T13:00:00Z"))
	requireMatch(t, got, err, true)
}
