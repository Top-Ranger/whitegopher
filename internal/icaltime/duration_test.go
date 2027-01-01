package icaltime

import (
	"testing"
	"time"

	"github.com/emersion/go-ical"
)

func TestOccurrencesExactDurationAcrossDST(t *testing.T) {
	master := testEvent(temporalProp("20260307T120000", "America/New_York"))
	testTemporalProperty(master, ical.PropDateTimeEnd, "20260308T120000", "America/New_York")
	testProperty(master, ical.PropRecurrenceRule, "FREQ=DAILY;COUNT=2")
	evaluator := mustEvaluator(t, calendarWithZones(master), nil)
	result := evaluator.Occurrences(master, Window{})
	requireResultStatus(t, result, StatusResolved)
	requireResultStarts(t, result, "2026-03-07T17:00:00Z", "2026-03-08T16:00:00Z")
	requireInstant(t, result.Instances[0].End, "2026-03-08T16:00:00Z")
	requireInstant(t, result.Instances[1].End, "2026-03-09T15:00:00Z")
	for _, instance := range result.Instances {
		if got := instance.End.Sub(instance.Start); got != 23*time.Hour {
			t.Fatalf("exact duration = %s, expected 23 hours", got)
		}
	}
}

func TestOccurrencesNominalDurationAcrossDST(t *testing.T) {
	master := testEvent(temporalProp("20260307T120000", "America/New_York"))
	testProperty(master, ical.PropDuration, "P1D")
	testProperty(master, ical.PropRecurrenceRule, "FREQ=DAILY;COUNT=2")
	evaluator := mustEvaluator(t, calendarWithZones(master), nil)
	result := evaluator.Occurrences(master, Window{})
	requireResultStatus(t, result, StatusResolved)
	requireResultStarts(t, result, "2026-03-07T17:00:00Z", "2026-03-08T16:00:00Z")
	requireInstant(t, result.Instances[0].End, "2026-03-08T16:00:00Z")
	requireInstant(t, result.Instances[1].End, "2026-03-09T16:00:00Z")
	if got := result.Instances[0].End.Sub(result.Instances[0].Start); got != 23*time.Hour {
		t.Fatalf("first nominal duration = %s, expected 23 hours", got)
	}
	if got := result.Instances[1].End.Sub(result.Instances[1].Start); got != 24*time.Hour {
		t.Fatalf("second nominal duration = %s, expected 24 hours", got)
	}
}

func TestOccurrencesNominalDaysThenClock(t *testing.T) {
	master := testEvent(temporalProp("20260307T120000", "America/New_York"))
	testProperty(master, ical.PropDuration, "P1DT2H")
	evaluator := mustEvaluator(t, calendarWithZones(master), nil)
	result := evaluator.Occurrences(master, Window{})
	requireResultStatus(t, result, StatusResolved)
	requireResultStarts(t, result, "2026-03-07T17:00:00Z")
	requireInstant(t, result.Instances[0].End, "2026-03-08T18:00:00Z")
	if got := result.Instances[0].End.Sub(result.Instances[0].Start); got != 25*time.Hour {
		t.Fatalf("duration = %s, expected 25 hours", got)
	}
}

func TestParsePositiveDuration(t *testing.T) {
	tests := []struct {
		value string
		days  int
		clock time.Duration
	}{
		{"P1W", 7, 0},
		{"P2D", 2, 0},
		{"PT1H30M", 0, 90 * time.Minute},
		{"P1DT2H3M4S", 1, 2*time.Hour + 3*time.Minute + 4*time.Second},
		{"+P1D", 1, 0},
	}
	for _, test := range tests {
		t.Run(test.value, func(t *testing.T) {
			days, clock, err := parsePositiveDuration(test.value)
			if err != nil {
				t.Fatal(err)
			}
			if days != test.days || clock != test.clock {
				t.Fatalf("got %d days/%s, expected %d days/%s", days, clock, test.days, test.clock)
			}
		})
	}
	for _, value := range []string{"P0D", "PT0S", "-P1D", "P1DT", "PT", "P1W2D", "PT1M2H", "P1H", "not-a-duration"} {
		t.Run("invalid_"+value, func(t *testing.T) {
			if _, _, err := parsePositiveDuration(value); StatusOf(err) != StatusInvalidValue {
				t.Fatalf("status = %s, expected invalid value (error %v)", StatusOf(err), err)
			}
		})
	}
}

func TestOccurrencesDateDurationAndExclusiveEnd(t *testing.T) {
	fallback := &Fallback{Zone: zoneComponent("America/New_York"), Source: ZoneSourceCollection}
	t.Run("default and DURATION days", func(t *testing.T) {
		master := testEvent(dateProp("20260308"))
		testProperty(master, ical.PropDuration, "P1D")
		evaluator := mustEvaluator(t, calendarWithZones(master), fallback)
		result := evaluator.Occurrences(master, Window{})
		requireResultStatus(t, result, StatusResolved)
		requireResultStarts(t, result, "2026-03-08T05:00:00Z")
		requireInstant(t, result.Instances[0].End, "2026-03-09T04:00:00Z")
		if got := result.Instances[0].End.Sub(result.Instances[0].Start); got != 23*time.Hour {
			t.Fatalf("DATE duration = %s, expected 23 hours", got)
		}
	})
	t.Run("explicit end recurs by calendar days", func(t *testing.T) {
		master := testEvent(dateProp("20260307"))
		testDateProperty(master, ical.PropDateTimeEnd, "20260309")
		testProperty(master, ical.PropRecurrenceRule, "FREQ=DAILY;COUNT=2")
		evaluator := mustEvaluator(t, calendarWithZones(master), fallback)
		result := evaluator.Occurrences(master, Window{})
		requireResultStatus(t, result, StatusResolved)
		requireResultStarts(t, result, "2026-03-07T05:00:00Z", "2026-03-08T05:00:00Z")
		requireInstant(t, result.Instances[0].End, "2026-03-09T04:00:00Z")
		requireInstant(t, result.Instances[1].End, "2026-03-10T04:00:00Z")
	})
	t.Run("clock duration rejected", func(t *testing.T) {
		master := testEvent(dateProp("20260308"))
		testProperty(master, ical.PropDuration, "PT1H")
		evaluator := mustEvaluator(t, calendarWithZones(master), fallback)
		result := evaluator.Occurrences(master, Window{})
		requireResultStatus(t, result, StatusInvalidValue)
	})
}

func TestOccurrencesToDoDueAndDueOnly(t *testing.T) {
	todo := ical.NewComponent(ical.CompToDo)
	todo.Props.SetText(ical.PropUID, "u")
	todo.Props[ical.PropDateTimeStart] = []ical.Prop{*temporalProp("20260301T090000Z", "")}
	todo.Props[ical.PropDue] = []ical.Prop{*temporalProp("20260301T100000Z", "")}
	todo.Props[ical.PropRecurrenceRule] = []ical.Prop{{Name: ical.PropRecurrenceRule, Value: "FREQ=DAILY;COUNT=2", Params: make(ical.Params)}}
	evaluator := mustEvaluator(t, calendarWithZones(todo), nil)
	result := evaluator.Occurrences(todo, Window{})
	requireResultStatus(t, result, StatusResolved)
	requireResultStarts(t, result, "2026-03-01T09:00:00Z", "2026-03-02T09:00:00Z")
	for _, instance := range result.Instances {
		if got := instance.End.Sub(instance.Start); got != time.Hour {
			t.Fatalf("DUE duration = %s, expected one hour", got)
		}
	}
	dueOnly := ical.NewComponent(ical.CompToDo)
	dueOnly.Props.SetText(ical.PropUID, "u")
	dueOnly.Props[ical.PropDue] = []ical.Prop{*temporalProp("20260301T090000Z", "")}
	result = evaluator.Occurrences(dueOnly, Window{})
	requireResultStatus(t, result, StatusResolved)
	requireResultStarts(t, result, "2026-03-01T09:00:00Z")
	if !result.Instances[0].Start.Equal(result.Instances[0].End) {
		t.Fatalf("DUE-only VTODO is not zero length: %+v", result.Instances[0])
	}
}

func TestOccurrencesZeroLengthWindowSemantics(t *testing.T) {
	master := testEvent(temporalProp("20260301T090000Z", ""))
	evaluator := mustEvaluator(t, calendarWithZones(master), nil)
	inside := evaluator.Occurrences(master, utcWindow("2026-03-01T09:00:00Z", "2026-03-01T10:00:00Z"))
	requireResultStatus(t, inside, StatusResolved)
	requireResultStarts(t, inside, "2026-03-01T09:00:00Z")
	endingAtStart := evaluator.Occurrences(master, utcWindow("2026-03-01T08:00:00Z", "2026-03-01T09:00:00Z"))
	requireResultStatus(t, endingAtStart, StatusResolved)
	requireResultStarts(t, endingAtStart)
	if result := evaluator.Occurrences(master, utcWindow("2026-03-01T10:00:00Z", "2026-03-01T09:00:00Z")); result.Status != StatusInvalidValue {
		t.Fatalf("invalid window status = %s", result.Status)
	}
}

func TestOccurrencesRejectsEndOutsideYearRange(t *testing.T) {
	master := testEvent(temporalProp("99991231T230000Z", ""))
	testProperty(master, ical.PropDuration, "PT2H")
	evaluator := mustEvaluator(t, calendarWithZones(master), nil)
	result := evaluator.Occurrences(master, Window{})
	requireResultStatus(t, result, StatusInvalidValue)
}

func TestOccurrencesRejectsEndDurationCombinations(t *testing.T) {
	master := testEvent(temporalProp("20260301T090000Z", ""))
	testTemporalProperty(master, ical.PropDateTimeEnd, "20260301T100000Z", "")
	testProperty(master, ical.PropDuration, "PT1H")
	evaluator := mustEvaluator(t, calendarWithZones(master), nil)
	result := evaluator.Occurrences(master, Window{})
	requireResultStatus(t, result, StatusInvalidValue)
}
