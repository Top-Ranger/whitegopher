package icaltime

import (
	"testing"

	"github.com/emersion/go-ical"
)

// zonedRangeOverride builds a RANGE=THISANDFUTURE override whose
// RECURRENCE-ID, DTSTART, and DTEND share the master's zone.
func zonedRangeOverride(rid, start, end, tzid string) *ical.Component {
	override := testEvent(temporalProp(start, tzid))
	ridProp := temporalProp(rid, tzid)
	ridProp.Name = ical.PropRecurrenceID
	ridProp.Params.Set(ical.ParamRange, "THISANDFUTURE")
	override.Props[ical.PropRecurrenceID] = []ical.Prop{*ridProp}
	if end != "" {
		testTemporalProperty(override, ical.PropDateTimeEnd, end, tzid)
	}
	return override
}

// TestRangeShiftAcrossDST proves that the range shift is an exact instant
// difference applied across a DST transition while recurrence identities
// stay original (RFC 5545 3.8.4.4). America/New_York springs forward on
// 2026-03-08, so 09:00 local is 14:00Z before and 13:00Z after the
// transition.
func TestRangeShiftAcrossDST(t *testing.T) {
	newMaster := func() *ical.Component {
		master := testEvent(temporalProp("20260307T090000", "America/New_York"))
		testTemporalProperty(master, ical.PropDateTimeEnd, "20260307T100000", "America/New_York")
		testProperty(master, ical.PropRecurrenceRule, "FREQ=DAILY;COUNT=3")
		return master
	}
	t.Run("same duration", func(t *testing.T) {
		master := newMaster()
		override := zonedRangeOverride("20260308T090000", "20260308T150000", "20260308T160000", "America/New_York")
		evaluator := mustEvaluator(t, calendarWithZones(master, override), nil)
		// The override moves the 03-08 identity from 13:00Z to 19:00Z (+6h);
		// the 03-09 identity shifts by the same instant difference.
		result := evaluator.Occurrences(master, Window{})
		requireResultStatus(t, result, StatusResolved)
		requireResultStarts(t, result,
			"2026-03-07T14:00:00Z",
			"2026-03-08T19:00:00Z",
			"2026-03-09T19:00:00Z",
		)
		requireInstant(t, result.Instances[2].End, "2026-03-09T20:00:00Z")
		rid, err := evaluator.ResolveWallTime(result.Instances[2].RecurrenceID.Wall)
		if err != nil {
			t.Fatal(err)
		}
		requireInstant(t, rid.Instant, "2026-03-09T13:00:00Z")
	})
	t.Run("duration change propagates", func(t *testing.T) {
		master := newMaster()
		override := zonedRangeOverride("20260308T090000", "20260308T150000", "20260308T170000", "America/New_York")
		evaluator := mustEvaluator(t, calendarWithZones(master, override), nil)
		result := evaluator.Occurrences(master, Window{})
		requireResultStatus(t, result, StatusResolved)
		requireResultStarts(t, result,
			"2026-03-07T14:00:00Z",
			"2026-03-08T19:00:00Z",
			"2026-03-09T19:00:00Z",
		)
		// Affected instances inherit the override's two-hour timing.
		requireInstant(t, result.Instances[2].End, "2026-03-09T21:00:00Z")
	})
}

// TestRangeShiftAcrossGap proves that a range identity inside a spring-forward
// gap resolves with the pre-transition offset when the shift is computed.
// 2026-03-08 02:30 does not exist in America/New_York; the original identity
// instant is therefore 07:30Z. Per RFC 5545 3.8.5.3 the nonexistent 03-08
// instance is ignored and not counted, so COUNT=3 yields the 03-07, 03-09,
// and 03-10 identities, and the range override of the 03-08 identity is
// retained as an orphan override.
func TestRangeShiftAcrossGap(t *testing.T) {
	master := testEvent(temporalProp("20260307T023000", "America/New_York"))
	testTemporalProperty(master, ical.PropDateTimeEnd, "20260307T033000", "America/New_York")
	testProperty(master, ical.PropRecurrenceRule, "FREQ=DAILY;COUNT=3")
	override := zonedRangeOverride("20260308T023000", "20260308T123000", "20260308T133000", "America/New_York")
	evaluator := mustEvaluator(t, calendarWithZones(master, override), nil)
	// Shift = 16:30Z (override start) - 07:30Z (gap-resolved original) = 9h;
	// the 03-09 and 03-10 identities (06:30Z) move to 15:30Z.
	result := evaluator.Occurrences(master, Window{})
	requireResultStatus(t, result, StatusResolved)
	requireResultStarts(t, result,
		"2026-03-07T07:30:00Z",
		"2026-03-08T16:30:00Z",
		"2026-03-09T15:30:00Z",
		"2026-03-10T15:30:00Z",
	)
	if result.Instances[1].Source != override {
		t.Fatal("gap-identity range override was not retained")
	}
}

// TestRangeShiftAcrossFold proves that a range identity inside a fall-back
// fold resolves to the earliest instant when the shift is computed. 2026-11-01
// 01:30 occurs twice in America/New_York; the first occurrence is 05:30Z (EDT).
func TestRangeShiftAcrossFold(t *testing.T) {
	master := testEvent(temporalProp("20261031T013000", "America/New_York"))
	testTemporalProperty(master, ical.PropDateTimeEnd, "20261031T023000", "America/New_York")
	testProperty(master, ical.PropRecurrenceRule, "FREQ=DAILY;COUNT=3")
	override := zonedRangeOverride("20261101T013000", "20261101T123000", "20261101T133000", "America/New_York")
	evaluator := mustEvaluator(t, calendarWithZones(master, override), nil)
	// Shift = 17:30Z (override start, EST) - 05:30Z (fold-resolved original,
	// EDT) = 12h; the 11-02 identity (06:30Z) moves to 18:30Z.
	result := evaluator.Occurrences(master, Window{})
	requireResultStatus(t, result, StatusResolved)
	requireResultStarts(t, result,
		"2026-10-31T05:30:00Z",
		"2026-11-01T17:30:00Z",
		"2026-11-02T18:30:00Z",
	)
}

// TestRangeShiftWithLaterOverrides proves that separate override components
// after the range start are not shifted: a cancelled override stays
// cancelled, and a moved override keeps its own current time.
func TestRangeShiftWithLaterOverrides(t *testing.T) {
	newMaster := func() *ical.Component {
		master := testEvent(temporalProp("20260301T090000Z", ""))
		testTemporalProperty(master, ical.PropDateTimeEnd, "20260301T100000Z", "")
		testProperty(master, ical.PropRecurrenceRule, "FREQ=DAILY;COUNT=5")
		return master
	}
	newRange := func() *ical.Component {
		override := recurringOverride("20260302T090000Z", "20260302T150000Z", "20260302T160000Z")
		override.Props[ical.PropRecurrenceID][0].Params.Set(ical.ParamRange, "THISANDFUTURE")
		return override
	}
	t.Run("cancelled later override stays cancelled", func(t *testing.T) {
		master := newMaster()
		cancelled := recurringOverride("20260304T090000Z", "20260304T090000Z", "")
		testProperty(cancelled, ical.PropStatus, "CANCELLED")
		evaluator := mustEvaluator(t, calendarWithZones(master, newRange(), cancelled), nil)
		result := evaluator.Occurrences(master, Window{})
		requireResultStatus(t, result, StatusResolved)
		requireResultStarts(t, result,
			"2026-03-01T09:00:00Z",
			"2026-03-02T15:00:00Z",
			"2026-03-03T15:00:00Z",
			"2026-03-05T15:00:00Z",
		)
	})
	t.Run("separate later override keeps its own time", func(t *testing.T) {
		master := newMaster()
		later := recurringOverride("20260304T090000Z", "20260304T200000Z", "20260304T210000Z")
		evaluator := mustEvaluator(t, calendarWithZones(master, newRange(), later), nil)
		result := evaluator.Occurrences(master, Window{})
		requireResultStatus(t, result, StatusResolved)
		requireResultStarts(t, result,
			"2026-03-01T09:00:00Z",
			"2026-03-02T15:00:00Z",
			"2026-03-03T15:00:00Z",
			"2026-03-04T20:00:00Z",
			"2026-03-05T15:00:00Z",
		)
	})
}

// TestRangeShiftWorkCap proves that occurrence generation and range impact
// evaluation stay bounded and fail with the typed limit-exceeded status when
// a range series exceeds the instance cap.
func TestRangeShiftWorkCap(t *testing.T) {
	master := testEvent(temporalProp("20260301T090000Z", ""))
	testTemporalProperty(master, ical.PropDateTimeEnd, "20260301T100000Z", "")
	testProperty(master, ical.PropRecurrenceRule, "FREQ=SECONDLY;COUNT=10001")
	override := recurringOverride("20260301T090001Z", "20260301T120000Z", "20260301T130000Z")
	override.Props[ical.PropRecurrenceID][0].Params.Set(ical.ParamRange, "THISANDFUTURE")
	evaluator := mustEvaluator(t, calendarWithZones(master, override), nil)
	result := evaluator.Occurrences(master, Window{})
	requireResultStatus(t, result, StatusLimitExceeded)
	// The window matches no original span, so impact evaluation must generate
	// the series and hit the same cap rather than looping unbounded.
	_, err := evaluator.MatchRangeImpact(master, override, utcWindow("2027-01-01T00:00:00Z", "2027-01-02T00:00:00Z"))
	if StatusOf(err) != StatusLimitExceeded {
		t.Fatalf("MatchRangeImpact error = %v, want limit-exceeded", err)
	}
}
