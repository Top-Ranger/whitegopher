package icaltime

import (
	"testing"
	"time"

	"github.com/emersion/go-ical"
)

func recurringOverride(rid, start, end string) *ical.Component {
	override := testEvent(temporalProp(start, ""))
	testProperty(override, ical.PropRecurrenceID, rid)
	if end != "" {
		testTemporalProperty(override, ical.PropDateTimeEnd, end, "")
	}
	return override
}

func TestMovedOverrideSuppressesOriginal(t *testing.T) {
	master := testEvent(temporalProp("20260301T090000Z", ""))
	testTemporalProperty(master, ical.PropDateTimeEnd, "20260301T100000Z", "")
	testProperty(master, ical.PropRecurrenceRule, "FREQ=DAILY;COUNT=3")
	override := recurringOverride("20260302T090000Z", "20260302T150000Z", "20260302T160000Z")
	calendar := calendarWithZones(master, override)
	evaluator := mustEvaluator(t, calendar, nil)
	result := evaluator.Occurrences(master, Window{})
	requireResultStatus(t, result, StatusResolved)
	requireResultStarts(t, result,
		"2026-03-01T09:00:00Z",
		"2026-03-02T15:00:00Z",
		"2026-03-03T09:00:00Z",
	)
	if result.Instances[1].Source != override {
		t.Fatal("moved instance does not reference its override")
	}
	oldWindow := evaluator.Occurrences(master, utcWindow("2026-03-02T09:00:00Z", "2026-03-02T10:00:00Z"))
	requireResultStatus(t, oldWindow, StatusResolved)
	requireResultStarts(t, oldWindow)
	newWindow := evaluator.Occurrences(master, utcWindow("2026-03-02T15:00:00Z", "2026-03-02T16:00:00Z"))
	requireResultStatus(t, newWindow, StatusResolved)
	requireResultStarts(t, newWindow, "2026-03-02T15:00:00Z")
}

func TestCancelledOverrideSuppressesOriginal(t *testing.T) {
	master := testEvent(temporalProp("20260301T090000Z", ""))
	testProperty(master, ical.PropRecurrenceRule, "FREQ=DAILY;COUNT=3")
	override := recurringOverride("20260302T090000Z", "20260302T090000Z", "")
	testProperty(override, ical.PropStatus, "CANCELLED")
	evaluator := mustEvaluator(t, calendarWithZones(master, override), nil)
	result := evaluator.Occurrences(master, Window{})
	requireResultStatus(t, result, StatusResolved)
	requireResultStarts(t, result, "2026-03-01T09:00:00Z", "2026-03-03T09:00:00Z")
}

func TestOrphanOverrideIsIncluded(t *testing.T) {
	master := testEvent(temporalProp("20260301T090000Z", ""))
	testProperty(master, ical.PropRecurrenceRule, "FREQ=DAILY;COUNT=1")
	override := recurringOverride("20260305T090000Z", "20260305T120000Z", "20260305T130000Z")
	evaluator := mustEvaluator(t, calendarWithZones(master, override), nil)
	result := evaluator.Occurrences(master, Window{})
	requireResultStatus(t, result, StatusResolved)
	requireResultStarts(t, result, "2026-03-01T09:00:00Z", "2026-03-05T12:00:00Z")
}

func TestOverrideFoldIdentity(t *testing.T) {
	master := testEvent(temporalProp("20261101T013000", "America/New_York"))
	testProperty(master, ical.PropRecurrenceRule, "FREQ=DAILY;COUNT=1")
	override := testEvent(temporalProp("20261101T023000", "America/New_York"))
	rid := temporalProp("20261101T013000", "America/New_York")
	rid.Name = ical.PropRecurrenceID
	override.Props[ical.PropRecurrenceID] = []ical.Prop{*rid}
	evaluator := mustEvaluator(t, calendarWithZones(master, override), nil)
	result := evaluator.Occurrences(master, Window{})
	requireResultStatus(t, result, StatusResolved)
	requireResultStarts(t, result, "2026-11-01T07:30:00Z")
}

func TestOverrideDurationInheritanceAndCustomEnd(t *testing.T) {
	t.Run("inherited", func(t *testing.T) {
		master := testEvent(temporalProp("20260301T090000Z", ""))
		testTemporalProperty(master, ical.PropDateTimeEnd, "20260301T100000Z", "")
		testProperty(master, ical.PropRecurrenceRule, "FREQ=DAILY;COUNT=2")
		override := recurringOverride("20260302T090000Z", "20260302T150000Z", "")
		evaluator := mustEvaluator(t, calendarWithZones(master, override), nil)
		result := evaluator.Occurrences(master, Window{})
		requireResultStatus(t, result, StatusResolved)
		moved := result.Instances[1]
		requireInstant(t, moved.Start, "2026-03-02T15:00:00Z")
		requireInstant(t, moved.End, "2026-03-02T16:00:00Z")
	})
	t.Run("custom", func(t *testing.T) {
		master := testEvent(temporalProp("20260301T090000Z", ""))
		testTemporalProperty(master, ical.PropDateTimeEnd, "20260301T100000Z", "")
		testProperty(master, ical.PropRecurrenceRule, "FREQ=DAILY;COUNT=2")
		override := recurringOverride("20260302T090000Z", "20260302T150000Z", "20260302T170000Z")
		evaluator := mustEvaluator(t, calendarWithZones(master, override), nil)
		result := evaluator.Occurrences(master, Window{})
		requireResultStatus(t, result, StatusResolved)
		moved := result.Instances[1]
		requireInstant(t, moved.End, "2026-03-02T17:00:00Z")
		if got := moved.End.Sub(moved.Start); got != 2*time.Hour {
			t.Fatalf("custom duration = %s, expected two hours", got)
		}
	})
}

func TestOverrideRangeAndDuplicateAreNotAuthoritative(t *testing.T) {
	t.Run("this and future", func(t *testing.T) {
		master := testEvent(temporalProp("20260301T090000Z", ""))
		testProperty(master, ical.PropRecurrenceRule, "FREQ=DAILY;COUNT=2")
		override := recurringOverride("20260302T090000Z", "20260302T150000Z", "")
		override.Props[ical.PropRecurrenceID][0].Params.Set(ical.ParamRange, "THISANDFUTURE")
		evaluator := mustEvaluator(t, calendarWithZones(master, override), nil)
		result := evaluator.Occurrences(master, Window{})
		requireResultStatus(t, result, StatusUnsupported)
		if len(result.Instances) != 0 {
			t.Fatalf("unsupported override returned partial instances: %+v", result.Instances)
		}
	})
	t.Run("duplicate", func(t *testing.T) {
		master := testEvent(temporalProp("20260301T090000Z", ""))
		testProperty(master, ical.PropRecurrenceRule, "FREQ=DAILY;COUNT=2")
		first := recurringOverride("20260302T090000Z", "20260302T150000Z", "")
		second := recurringOverride("20260302T090000Z", "20260302T160000Z", "")
		evaluator := mustEvaluator(t, calendarWithZones(master, first, second), nil)
		result := evaluator.Occurrences(master, Window{})
		requireResultStatus(t, result, StatusInvalidValue)
	})
}

func TestOverrideFormMismatchIsInvalid(t *testing.T) {
	master := testEvent(temporalProp("20260701T120000", "America/New_York"))
	testProperty(master, ical.PropRecurrenceRule, "FREQ=DAILY;COUNT=1")
	override := recurringOverride("20260701T160000Z", "20260701T180000Z", "")
	evaluator := mustEvaluator(t, calendarWithZones(master, override), nil)
	result := evaluator.Occurrences(master, Window{})
	requireResultStatus(t, result, StatusInvalidValue)
}

func TestSingleOverrideEvaluation(t *testing.T) {
	master := testEvent(temporalProp("20260301T090000Z", ""))
	testProperty(master, ical.PropRecurrenceRule, "FREQ=DAILY;COUNT=2")
	override := recurringOverride("20260302T090000Z", "20260302T150000Z", "20260302T160000Z")
	evaluator := mustEvaluator(t, calendarWithZones(master, override), nil)
	result := evaluator.Occurrences(override, Window{})
	requireResultStatus(t, result, StatusResolved)
	requireResultStarts(t, result, "2026-03-02T15:00:00Z")
	if result.Instances[0].RecurrenceID.String() != "20260302T090000Z" {
		t.Fatalf("single override lost original identity: %s", result.Instances[0].RecurrenceID.String())
	}
}
