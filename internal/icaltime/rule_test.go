package icaltime

import (
	"testing"
	"time"

	"github.com/emersion/go-ical"
)

func TestOccurrencesDailyCountAndWindow(t *testing.T) {
	master := testEvent(temporalProp("20260301T090000Z", ""))
	testTemporalProperty(master, ical.PropDateTimeEnd, "20260301T100000Z", "")
	testProperty(master, ical.PropRecurrenceRule, "FREQ=DAILY;COUNT=3")
	evaluator := mustEvaluator(t, calendarWithZones(master), nil)
	result := evaluator.Occurrences(master, Window{})
	requireResultStatus(t, result, StatusResolved)
	requireResultStarts(t, result,
		"2026-03-01T09:00:00Z",
		"2026-03-02T09:00:00Z",
		"2026-03-03T09:00:00Z",
	)
	for _, instance := range result.Instances {
		if got := instance.End.Sub(instance.Start); got != time.Hour {
			t.Fatalf("duration = %s, expected one hour", got)
		}
	}
	windowed := evaluator.Occurrences(master, utcWindow("2026-03-02T00:00:00Z", "2026-03-03T00:00:00Z"))
	requireResultStatus(t, windowed, StatusResolved)
	requireResultStarts(t, windowed, "2026-03-02T09:00:00Z")
}

func TestOccurrencesMonthlySkipsInvalidCalendarDates(t *testing.T) {
	master := testEvent(temporalProp("20260131T090000Z", ""))
	testProperty(master, ical.PropRecurrenceRule, "FREQ=MONTHLY;COUNT=3")
	evaluator := mustEvaluator(t, calendarWithZones(master), nil)
	result := evaluator.Occurrences(master, Window{})
	requireResultStatus(t, result, StatusResolved)
	requireResultStarts(t, result,
		"2026-01-31T09:00:00Z",
		"2026-03-31T09:00:00Z",
		"2026-05-31T09:00:00Z",
	)
}

func TestOccurrencesCountSkipsDSTGapBeforeCount(t *testing.T) {
	master := testEvent(temporalProp("20260307T023000", "America/New_York"))
	testTemporalProperty(master, ical.PropDateTimeEnd, "20260307T033000", "America/New_York")
	testProperty(master, ical.PropRecurrenceRule, "FREQ=DAILY;COUNT=3")
	evaluator := mustEvaluator(t, calendarWithZones(master), nil)
	result := evaluator.Occurrences(master, Window{})
	requireResultStatus(t, result, StatusResolved)
	requireResultStarts(t, result,
		"2026-03-07T07:30:00Z",
		"2026-03-09T06:30:00Z",
		"2026-03-10T06:30:00Z",
	)
}

func TestOccurrencesNonRecurringGapUsesPreTransitionOffset(t *testing.T) {
	master := testEvent(temporalProp("20260308T023000", "America/New_York"))
	evaluator := mustEvaluator(t, calendarWithZones(master), nil)
	result := evaluator.Occurrences(master, Window{})
	requireResultStatus(t, result, StatusResolved)
	requireResultStarts(t, result, "2026-03-08T07:30:00Z")
}

func TestOccurrencesExplicitRDATEGapUsesPreTransitionOffset(t *testing.T) {
	master := testEvent(temporalProp("20260307T023000", "America/New_York"))
	rdate := temporalProp("20260308T023000", "America/New_York")
	rdate.Name = ical.PropRecurrenceDates
	master.Props[ical.PropRecurrenceDates] = []ical.Prop{*rdate}
	evaluator := mustEvaluator(t, calendarWithZones(master), nil)
	result := evaluator.Occurrences(master, Window{})
	requireResultStatus(t, result, StatusResolved)
	requireResultStarts(t, result, "2026-03-07T07:30:00Z", "2026-03-08T07:30:00Z")
}

func TestOccurrencesHourlyFoldUsesFirstOccurrence(t *testing.T) {
	master := testEvent(temporalProp("20261101T003000", "America/New_York"))
	testProperty(master, ical.PropRecurrenceRule, "FREQ=HOURLY;COUNT=3")
	evaluator := mustEvaluator(t, calendarWithZones(master), nil)
	result := evaluator.Occurrences(master, Window{})
	requireResultStatus(t, result, StatusResolved)
	requireResultStarts(t, result,
		"2026-11-01T04:30:00Z",
		"2026-11-01T05:30:00Z",
		"2026-11-01T07:30:00Z",
	)
}

func TestOccurrencesUntilUTCInclusive(t *testing.T) {
	master := testEvent(temporalProp("20260301T090000Z", ""))
	testProperty(master, ical.PropRecurrenceRule, "FREQ=DAILY;UNTIL=20260303T090000Z")
	evaluator := mustEvaluator(t, calendarWithZones(master), nil)
	result := evaluator.Occurrences(master, Window{})
	requireResultStatus(t, result, StatusResolved)
	requireResultStarts(t, result,
		"2026-03-01T09:00:00Z",
		"2026-03-02T09:00:00Z",
		"2026-03-03T09:00:00Z",
	)
}

func TestOccurrencesUntilFloatingUsesWallTime(t *testing.T) {
	master := testEvent(temporalProp("20260301T090000", ""))
	testProperty(master, ical.PropRecurrenceRule, "FREQ=DAILY;UNTIL=20260303T090000")
	fallback := &Fallback{Zone: fixedZone("Fallback", "+0200"), Source: ZoneSourceCollection}
	evaluator := mustEvaluator(t, calendarWithZones(master), fallback)
	result := evaluator.Occurrences(master, Window{})
	requireResultStatus(t, result, StatusResolved)
	requireResultStarts(t, result,
		"2026-03-01T07:00:00Z",
		"2026-03-02T07:00:00Z",
		"2026-03-03T07:00:00Z",
	)
}

func TestOccurrencesUntilZonedUsesInstants(t *testing.T) {
	master := testEvent(temporalProp("20260307T090000", "America/New_York"))
	testProperty(master, ical.PropRecurrenceRule, "FREQ=DAILY;UNTIL=20260309T130000Z")
	evaluator := mustEvaluator(t, calendarWithZones(master), nil)
	result := evaluator.Occurrences(master, Window{})
	requireResultStatus(t, result, StatusResolved)
	requireResultStarts(t, result,
		"2026-03-07T14:00:00Z",
		"2026-03-08T13:00:00Z",
		"2026-03-09T13:00:00Z",
	)
}

func TestOccurrencesUntilDateInclusive(t *testing.T) {
	master := testEvent(dateProp("20260301"))
	testProperty(master, ical.PropRecurrenceRule, "FREQ=DAILY;UNTIL=20260303")
	evaluator := mustEvaluator(t, calendarWithZones(master), nil)
	result := evaluator.Occurrences(master, Window{})
	requireResultStatus(t, result, StatusResolved)
	requireResultStarts(t, result,
		"2026-03-01T00:00:00Z",
		"2026-03-02T00:00:00Z",
		"2026-03-03T00:00:00Z",
	)
}

func TestOccurrencesRejectsInvalidRuleCombinations(t *testing.T) {
	tests := []struct {
		name  string
		start *ical.Prop
		rule  string
	}{
		{"count and until", temporalProp("20260301T090000Z", ""), "FREQ=DAILY;COUNT=2;UNTIL=20260303T090000Z"},
		{"zoned floating until", temporalProp("20260301T090000", "America/New_York"), "FREQ=DAILY;UNTIL=20260303T090000"},
		{"until before start", temporalProp("20260301T090000Z", ""), "FREQ=DAILY;UNTIL=20260228T090000Z"},
		{"zero count", temporalProp("20260301T090000Z", ""), "FREQ=DAILY;COUNT=0"},
		{"duplicate count", temporalProp("20260301T090000Z", ""), "FREQ=DAILY;COUNT=2;COUNT=3"},
		{"missing freq first", temporalProp("20260301T090000Z", ""), "COUNT=2;FREQ=DAILY"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			master := testEvent(test.start)
			testProperty(master, ical.PropRecurrenceRule, test.rule)
			evaluator := mustEvaluator(t, calendarWithZones(master), nil)
			result := evaluator.Occurrences(master, Window{})
			requireResultStatus(t, result, StatusInvalidValue)
			if len(result.Instances) != 0 {
				t.Fatalf("invalid rule returned instances: %+v", result.Instances)
			}
		})
	}
}

func TestOccurrencesRejectsMultipleRules(t *testing.T) {
	master := testEvent(temporalProp("20260301T090000Z", ""))
	master.Props[ical.PropRecurrenceRule] = []ical.Prop{
		{Name: ical.PropRecurrenceRule, Value: "FREQ=DAILY;COUNT=2", Params: make(ical.Params)},
		{Name: ical.PropRecurrenceRule, Value: "FREQ=WEEKLY;COUNT=2", Params: make(ical.Params)},
	}
	evaluator := mustEvaluator(t, calendarWithZones(master), nil)
	result := evaluator.Occurrences(master, Window{})
	requireResultStatus(t, result, StatusInvalidValue)
	if len(result.Instances) != 0 {
		t.Fatalf("multiple rules returned instances: %+v", result.Instances)
	}
}

func TestOccurrencesRDATEAndDTSTART(t *testing.T) {
	master := testEvent(temporalProp("20260301T090000Z", ""))
	testProperty(master, ical.PropRecurrenceDates, "20260302T090000Z,20260303T090000Z")
	testProperty(master, ical.PropExceptionDates, "20260302T090000Z")
	evaluator := mustEvaluator(t, calendarWithZones(master), nil)
	result := evaluator.Occurrences(master, Window{})
	requireResultStatus(t, result, StatusResolved)
	requireResultStarts(t, result, "2026-03-01T09:00:00Z", "2026-03-03T09:00:00Z")
}

func TestOccurrencesEXDATEDoesNotConsumeCount(t *testing.T) {
	master := testEvent(temporalProp("20260301T090000Z", ""))
	testProperty(master, ical.PropRecurrenceRule, "FREQ=DAILY;COUNT=3")
	testProperty(master, ical.PropExceptionDates, "20260302T090000Z")
	evaluator := mustEvaluator(t, calendarWithZones(master), nil)
	result := evaluator.Occurrences(master, Window{})
	requireResultStatus(t, result, StatusResolved)
	requireResultStarts(t, result, "2026-03-01T09:00:00Z", "2026-03-03T09:00:00Z")
}

func TestOccurrencesRDATEDeduplicatesIdentity(t *testing.T) {
	master := testEvent(temporalProp("20260301T090000Z", ""))
	testProperty(master, ical.PropRecurrenceRule, "FREQ=DAILY;COUNT=2")
	testProperty(master, ical.PropRecurrenceDates, "20260302T090000Z,20260303T090000Z")
	evaluator := mustEvaluator(t, calendarWithZones(master), nil)
	result := evaluator.Occurrences(master, Window{})
	requireResultStatus(t, result, StatusResolved)
	requireResultStarts(t, result,
		"2026-03-01T09:00:00Z",
		"2026-03-02T09:00:00Z",
		"2026-03-03T09:00:00Z",
	)
}

func TestOccurrencesIdentityIsNotUnixSeconds(t *testing.T) {
	master := testEvent(temporalProp("20260701T120000", "America/New_York"))
	utcRDATE := temporalProp("20260701T160000Z", "")
	utcRDATE.Name = ical.PropRecurrenceDates
	zonedRDATE := temporalProp("20260701T120000", "America/New_York")
	zonedRDATE.Name = ical.PropRecurrenceDates
	master.Props[ical.PropRecurrenceDates] = []ical.Prop{*utcRDATE, *zonedRDATE}
	evaluator := mustEvaluator(t, calendarWithZones(master), nil)
	result := evaluator.Occurrences(master, Window{})
	requireResultStatus(t, result, StatusResolved)
	if len(result.Instances) != 2 {
		t.Fatalf("got %d instances, expected separate wall identities: %+v", len(result.Instances), result.Instances)
	}
	if !result.Instances[0].Start.Equal(result.Instances[1].Start) {
		t.Fatalf("test values do not represent the same instant: %+v", result.Instances)
	}
	testProperty(master, ical.PropExceptionDates, "20260701T160000Z")
	result = evaluator.Occurrences(master, Window{})
	requireResultStatus(t, result, StatusResolved)
	requireResultStarts(t, result, "2026-07-01T16:00:00Z")
	if result.Instances[0].RecurrenceID.Wall.Form != FormZoned {
		t.Fatalf("EXDATE removed the wrong identity: %+v", result.Instances[0].RecurrenceID)
	}
}

func TestOccurrencesCapAndWindowStop(t *testing.T) {
	master := testEvent(temporalProp("20260101T000000Z", ""))
	testProperty(master, ical.PropRecurrenceRule, "FREQ=SECONDLY")
	evaluator := mustEvaluator(t, calendarWithZones(master), nil)
	windowed := evaluator.Occurrences(master, utcWindow("2026-01-01T00:00:00Z", "2026-01-01T00:00:02Z"))
	requireResultStatus(t, windowed, StatusResolved)
	requireResultStarts(t, windowed, "2026-01-01T00:00:00Z", "2026-01-01T00:00:01Z")
	result := evaluator.Occurrences(master, Window{})
	requireResultStatus(t, result, StatusLimitExceeded)
	if len(result.Instances) != MaxRecurrenceInstances {
		t.Fatalf("got %d partial instances, expected %d", len(result.Instances), MaxRecurrenceInstances)
	}
}

func TestOccurrencesExactCapCanComplete(t *testing.T) {
	master := testEvent(temporalProp("20260101T000000Z", ""))
	testProperty(master, ical.PropRecurrenceRule, "FREQ=SECONDLY;COUNT=10000")
	evaluator := mustEvaluator(t, calendarWithZones(master), nil)
	result := evaluator.Occurrences(master, Window{})
	requireResultStatus(t, result, StatusResolved)
	if len(result.Instances) != MaxRecurrenceInstances {
		t.Fatalf("got %d instances, expected %d", len(result.Instances), MaxRecurrenceInstances)
	}
}

func TestOccurrencesPerObjectCapLimitsTotalWork(t *testing.T) {
	// Create enough components with unbounded SECONDLY rules that their
	// combined per-component caps would exceed the per-object cap.
	components := make([]*ical.Component, 0, 20)
	for i := 0; i < 20; i++ {
		master := testEvent(temporalProp("20260101T000000Z", ""))
		testProperty(master, ical.PropRecurrenceRule, "FREQ=SECONDLY")
		components = append(components, master)
	}
	evaluator := mustEvaluator(t, calendarWithZones(components...), nil)

	totalInstances := 0
	for _, c := range components {
		result := evaluator.Occurrences(c, Window{})
		totalInstances += len(result.Instances)
	}

	// Without the per-object cap, 20 components could each produce up to
	// MaxRecurrenceInstances (10000) for a total of 200000. The per-object
	// cap limits the total to MaxRecurrenceWorkPerObject (100000).
	if totalInstances > MaxRecurrenceWorkPerObject {
		t.Fatalf("total instances = %d, exceeds per-object cap %d", totalInstances, MaxRecurrenceWorkPerObject)
	}
	if evaluator.workCount > MaxRecurrenceWorkPerObject {
		t.Fatalf("workCount = %d, exceeds per-object cap %d", evaluator.workCount, MaxRecurrenceWorkPerObject)
	}
	// The cap should actually have been hit (20 * 10000 > 100000).
	if evaluator.workCount != MaxRecurrenceWorkPerObject {
		t.Fatalf("workCount = %d, expected exactly %d (cap should be reached)", evaluator.workCount, MaxRecurrenceWorkPerObject)
	}
}

func TestOccurrencesPerObjectCapAccumulatesAcrossCalls(t *testing.T) {
	master := testEvent(temporalProp("20260101T000000Z", ""))
	testProperty(master, ical.PropRecurrenceRule, "FREQ=SECONDLY")
	evaluator := mustEvaluator(t, calendarWithZones(master), nil)

	// First call uses a small window and consumes a few work units.
	windowed := evaluator.Occurrences(master, utcWindow("2026-01-01T00:00:00Z", "2026-01-01T00:00:02Z"))
	requireResultStatus(t, windowed, StatusResolved)
	firstWork := evaluator.workCount
	if firstWork == 0 {
		t.Fatal("workCount should be non-zero after first call")
	}

	// Second call draws from the same evaluator-level counter.
	result := evaluator.Occurrences(master, Window{})
	requireResultStatus(t, result, StatusLimitExceeded)
	if evaluator.workCount <= firstWork {
		t.Fatalf("workCount did not increase: before=%d after=%d", firstWork, evaluator.workCount)
	}
	// The per-component cap (10000) is hit before the per-object cap (100000)
	// for a single component, so workCount should be firstWork + 10000.
	if evaluator.workCount != firstWork+MaxRecurrenceInstances {
		t.Fatalf("workCount = %d, expected %d + %d", evaluator.workCount, firstWork, MaxRecurrenceInstances)
	}
}

func TestOccurrencesPerComponentCapStillEnforced(t *testing.T) {
	// Verify the per-component cap is independent of the per-object cap.
	// A single component hits the per-component cap (10000) long before
	// the per-object cap (100000).
	master := testEvent(temporalProp("20260101T000000Z", ""))
	testProperty(master, ical.PropRecurrenceRule, "FREQ=SECONDLY")
	evaluator := mustEvaluator(t, calendarWithZones(master), nil)

	result := evaluator.Occurrences(master, Window{})
	requireResultStatus(t, result, StatusLimitExceeded)
	if len(result.Instances) != MaxRecurrenceInstances {
		t.Fatalf("got %d instances, expected per-component cap %d", len(result.Instances), MaxRecurrenceInstances)
	}
	if evaluator.workCount != MaxRecurrenceInstances {
		t.Fatalf("workCount = %d, expected %d (per-component cap hit first)", evaluator.workCount, MaxRecurrenceInstances)
	}
}

func TestOccurrencesUnsupportedAndUnknownResults(t *testing.T) {
	t.Run("RDATE period", func(t *testing.T) {
		master := testEvent(temporalProp("20260301T090000Z", ""))
		rdate := temporalProp("20260301T090000Z/20260301T100000Z", "")
		rdate.Name = ical.PropRecurrenceDates
		rdate.SetValueType(ical.ValuePeriod)
		master.Props[ical.PropRecurrenceDates] = []ical.Prop{*rdate}
		evaluator := mustEvaluator(t, calendarWithZones(master), nil)
		result := evaluator.Occurrences(master, Window{})
		requireResultStatus(t, result, StatusUnsupported)
	})
	t.Run("unknown zone", func(t *testing.T) {
		master := testEvent(temporalProp("20260301T090000", "Custom/Unknown"))
		testProperty(master, ical.PropRecurrenceRule, "FREQ=DAILY;COUNT=2")
		evaluator := mustEvaluator(t, calendarWithZones(master), nil)
		result := evaluator.Occurrences(master, Window{})
		requireResultStatus(t, result, StatusUnknownZone)
		if len(result.Instances) != 0 {
			t.Fatalf("unknown zone returned instances: %+v", result.Instances)
		}
	})
	t.Run("free busy", func(t *testing.T) {
		component := ical.NewComponent(ical.CompFreeBusy)
		evaluator := mustEvaluator(t, nil, nil)
		result := evaluator.Occurrences(component, Window{})
		requireResultStatus(t, result, StatusUnsupported)
	})
}
