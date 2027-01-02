package icaltime

import (
	"testing"
	"time"

	"github.com/emersion/go-ical"
)

// matchTestComponent builds a component with the given properties for
// MatchComponent/MatchProperty/MatchAlarm unit tests.
func matchTestComponent(name string, props ...[2]string) *ical.Component {
	component := ical.NewComponent(name)
	for _, prop := range props {
		component.Props[prop[0]] = append(component.Props[prop[0]], ical.Prop{Name: prop[0], Value: prop[1], Params: ical.Params{}})
	}
	return component
}

func matchTestWindow(start, end string) Window {
	parse := func(value string) time.Time {
		if value == "" {
			return time.Time{}
		}
		parsed, err := time.Parse("20060102T150405Z", value)
		if err != nil {
			panic(err)
		}
		return parsed
	}
	return Window{Start: parse(start), End: parse(end)}
}

func requireMatch(t *testing.T, got bool, err error, want bool) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != want {
		t.Fatalf("match = %v, want %v", got, want)
	}
}

func requireMatchStatus(t *testing.T, got bool, err error, want bool, status Status) {
	t.Helper()
	if StatusOf(err) != status {
		t.Fatalf("status = %v (err %v), want %v", StatusOf(err), err, status)
	}
	if got != want {
		t.Fatalf("match = %v, want %v", got, want)
	}
}

func TestMatchComponentUnsupported(t *testing.T) {
	evaluator := mustEvaluator(t, nil, nil)
	got, err := evaluator.MatchComponent(matchTestComponent("VLOCATION"), matchTestWindow("20260601T000000Z", "20260602T000000Z"))
	requireMatchStatus(t, got, err, false, StatusUnsupported)
}

func TestMatchComponentInvalidWindow(t *testing.T) {
	evaluator := mustEvaluator(t, nil, nil)
	component := matchTestComponent(ical.CompEvent, [2]string{ical.PropDateTimeStart, "20260601T090000Z"})
	got, err := evaluator.MatchComponent(component, Window{Start: time.Unix(200, 0), End: time.Unix(100, 0)})
	requireMatchStatus(t, got, err, false, StatusInvalidValue)
}

func TestMatchToDoInvalidCombination(t *testing.T) {
	evaluator := mustEvaluator(t, nil, nil)
	window := matchTestWindow("20260605T000000Z", "20260606T000000Z")
	for _, test := range []struct {
		name  string
		props [][2]string
	}{
		{name: "dtstart-due-duration", props: [][2]string{{ical.PropDateTimeStart, "20260605T090000Z"}, {ical.PropDue, "20260605T110000Z"}, {ical.PropDuration, "PT2H"}}},
		{name: "duration-without-dtstart", props: [][2]string{{ical.PropDuration, "PT2H"}}},
		{name: "due-and-duration-without-dtstart", props: [][2]string{{ical.PropDue, "20260605T110000Z"}, {ical.PropDuration, "PT2H"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := evaluator.MatchComponent(matchTestComponent(ical.CompToDo, test.props...), window)
			requireMatchStatus(t, got, err, false, StatusInvalidValue)
		})
	}
}

func TestMatchToDoUnknownZoneStatus(t *testing.T) {
	evaluator := mustEvaluator(t, nil, nil)
	component := matchTestComponent(ical.CompToDo,
		[2]string{ical.PropDateTimeStart, "20260605T090000"},
		[2]string{ical.PropDue, "20260605T110000"},
	)
	component.Props[ical.PropDateTimeStart][0].Params.Set(ical.ParamTimezoneID, "Custom/Unknown")
	component.Props[ical.PropDue][0].Params.Set(ical.ParamTimezoneID, "Custom/Unknown")
	got, err := evaluator.MatchComponent(component, matchTestWindow("20260605T000000Z", "20260606T000000Z"))
	requireMatchStatus(t, got, err, false, StatusUnknownZone)
}

func TestMatchToDoRecurringInclusiveBoundary(t *testing.T) {
	evaluator := mustEvaluator(t, nil, nil)
	component := matchTestComponent(ical.CompToDo,
		[2]string{ical.PropDateTimeStart, "20260605T090000Z"},
		[2]string{ical.PropDuration, "PT2H"},
		[2]string{ical.PropRecurrenceRule, "FREQ=DAILY;COUNT=3"},
	)
	// The second instance spans [2026-06-06T09:00Z, 2026-06-06T11:00Z);
	// a range starting exactly at its effective DUE must match.
	got, err := evaluator.MatchComponent(component, matchTestWindow("20260606T110000Z", "20260606T120000Z"))
	requireMatch(t, got, err, true)
	got, err = evaluator.MatchComponent(component, matchTestWindow("20260606T110001Z", "20260606T120000Z"))
	requireMatch(t, got, err, false)
}

func TestMatchJournalNoStartAuthoritative(t *testing.T) {
	evaluator := mustEvaluator(t, nil, nil)
	got, err := evaluator.MatchComponent(matchTestComponent(ical.CompJournal), matchTestWindow("20260601T000000Z", "20260602T000000Z"))
	requireMatch(t, got, err, false)
}

func TestMatchFreeBusyStatuses(t *testing.T) {
	evaluator := mustEvaluator(t, nil, nil)
	window := matchTestWindow("20260615T000000Z", "20260616T000000Z")
	t.Run("no-periods-authoritative", func(t *testing.T) {
		got, err := evaluator.MatchComponent(matchTestComponent(ical.CompFreeBusy), window)
		requireMatch(t, got, err, false)
	})
	t.Run("invalid-period-status", func(t *testing.T) {
		component := matchTestComponent(ical.CompFreeBusy, [2]string{ical.PropFreeBusy, "not-a-period"})
		got, err := evaluator.MatchComponent(component, window)
		requireMatchStatus(t, got, err, false, StatusInvalidValue)
	})
	t.Run("unknown-zone-period-status", func(t *testing.T) {
		component := matchTestComponent(ical.CompFreeBusy)
		prop := ical.Prop{Name: ical.PropFreeBusy, Value: "20260615T090000/20260615T100000", Params: ical.Params{}}
		prop.Params.Set(ical.ParamTimezoneID, "Custom/Unknown")
		component.Props[ical.PropFreeBusy] = []ical.Prop{prop}
		got, err := evaluator.MatchComponent(component, window)
		requireMatchStatus(t, got, err, false, StatusUnknownZone)
	})
	t.Run("dtstart-only-uses-periods", func(t *testing.T) {
		// Without both DTSTART and DTEND the table falls through to the
		// FREEBUSY periods; DTSTART alone does not match.
		component := matchTestComponent(ical.CompFreeBusy, [2]string{ical.PropDateTimeStart, "20260615T090000Z"})
		got, err := evaluator.MatchComponent(component, matchTestWindow("20260615T080000Z", "20260615T100000Z"))
		requireMatch(t, got, err, false)
	})
}

func TestMatchAlarmStatuses(t *testing.T) {
	evaluator := mustEvaluator(t, nil, nil)
	parent := matchTestComponent(ical.CompEvent,
		[2]string{ical.PropDateTimeStart, "20260618T090000Z"},
		[2]string{ical.PropDateTimeEnd, "20260618T100000Z"},
	)
	window := matchTestWindow("20260618T000000Z", "20260619T000000Z")
	t.Run("missing-trigger", func(t *testing.T) {
		got, err := evaluator.MatchAlarm(matchTestComponent(ical.CompAlarm), parent, window)
		requireMatchStatus(t, got, err, false, StatusInvalidValue)
	})
	t.Run("repeat-cap", func(t *testing.T) {
		alarm := matchTestComponent(ical.CompAlarm,
			[2]string{ical.PropTrigger, "-PT15M"},
			[2]string{ical.PropRepeat, "10001"},
			[2]string{ical.PropDuration, "PT1H"},
		)
		got, err := evaluator.MatchAlarm(alarm, parent, window)
		requireMatchStatus(t, got, err, false, StatusLimitExceeded)
	})
	t.Run("end-related-without-end", func(t *testing.T) {
		bare := matchTestComponent(ical.CompEvent, [2]string{ical.PropDateTimeStart, "20260618T090000Z"})
		alarm := matchTestComponent(ical.CompAlarm, [2]string{ical.PropTrigger, "PT15M"})
		alarm.Props[ical.PropTrigger][0].Params.Set(ical.ParamRelated, "END")
		got, err := evaluator.MatchAlarm(alarm, bare, window)
		requireMatchStatus(t, got, err, false, StatusInvalidValue)
	})
	t.Run("start-related-without-dtstart", func(t *testing.T) {
		bare := matchTestComponent(ical.CompToDo, [2]string{ical.PropDue, "20260618T100000Z"})
		alarm := matchTestComponent(ical.CompAlarm, [2]string{ical.PropTrigger, "-PT15M"})
		got, err := evaluator.MatchAlarm(alarm, bare, window)
		requireMatchStatus(t, got, err, false, StatusInvalidValue)
	})
	t.Run("invalid-related", func(t *testing.T) {
		alarm := matchTestComponent(ical.CompAlarm, [2]string{ical.PropTrigger, "-PT15M"})
		alarm.Props[ical.PropTrigger][0].Params.Set(ical.ParamRelated, "MIDDLE")
		got, err := evaluator.MatchAlarm(alarm, parent, window)
		requireMatchStatus(t, got, err, false, StatusInvalidValue)
	})
	t.Run("negative-repeat", func(t *testing.T) {
		alarm := matchTestComponent(ical.CompAlarm,
			[2]string{ical.PropTrigger, "-PT15M"},
			[2]string{ical.PropRepeat, "-1"},
			[2]string{ical.PropDuration, "PT1H"},
		)
		got, err := evaluator.MatchAlarm(alarm, parent, window)
		requireMatchStatus(t, got, err, false, StatusInvalidValue)
	})
}

func TestMatchAlarmRelativeEndWithDuration(t *testing.T) {
	evaluator := mustEvaluator(t, nil, nil)
	// VTODO parent with DTSTART+DURATION: the END-related trigger uses the
	// effective DUE (09:00 + PT2H = 11:00), +PT15M -> 11:15.
	parent := matchTestComponent(ical.CompToDo,
		[2]string{ical.PropDateTimeStart, "20260618T090000Z"},
		[2]string{ical.PropDuration, "PT2H"},
	)
	alarm := matchTestComponent(ical.CompAlarm, [2]string{ical.PropTrigger, "PT15M"})
	alarm.Props[ical.PropTrigger][0].Params.Set(ical.ParamRelated, "END")
	got, err := evaluator.MatchAlarm(alarm, parent, matchTestWindow("20260618T111500Z", "20260618T121500Z"))
	requireMatch(t, got, err, true)
	got, err = evaluator.MatchAlarm(alarm, parent, matchTestWindow("20260618T101500Z", "20260618T111500Z"))
	requireMatch(t, got, err, false)
}

func TestMatchAlarmNegativeRepeatDelay(t *testing.T) {
	evaluator := mustEvaluator(t, nil, nil)
	parent := matchTestComponent(ical.CompEvent,
		[2]string{ical.PropDateTimeStart, "20260618T090000Z"},
		[2]string{ical.PropDateTimeEnd, "20260618T100000Z"},
	)
	// TRIGGER at 09:00 with REPEAT:2 and a negative delay repeats backwards.
	alarm := matchTestComponent(ical.CompAlarm,
		[2]string{ical.PropTrigger, "PT0S"},
		[2]string{ical.PropRepeat, "2"},
		[2]string{ical.PropDuration, "-PT1H"},
	)
	got, err := evaluator.MatchAlarm(alarm, parent, matchTestWindow("20260618T070000Z", "20260618T080000Z"))
	requireMatch(t, got, err, true)
	got, err = evaluator.MatchAlarm(alarm, parent, matchTestWindow("20260618T040000Z", "20260618T050000Z"))
	requireMatch(t, got, err, false)
}

func TestMatchPropertyStatuses(t *testing.T) {
	evaluator := mustEvaluator(t, nil, nil)
	window := matchTestWindow("20260620T000000Z", "20260621T000000Z")
	t.Run("absent-authoritative", func(t *testing.T) {
		component := matchTestComponent(ical.CompEvent, [2]string{ical.PropDateTimeStart, "20260620T080000Z"})
		got, err := evaluator.MatchProperty(component, ical.PropDateTimeEnd, window)
		requireMatch(t, got, err, false)
	})
	t.Run("absent-unrelated-property", func(t *testing.T) {
		// An absent property that has no effective value stays false even
		// when the component carries DTSTART+DURATION.
		component := matchTestComponent(ical.CompEvent,
			[2]string{ical.PropDateTimeStart, "20260620T080000Z"},
			[2]string{ical.PropDuration, "PT4H"},
		)
		got, err := evaluator.MatchProperty(component, ical.PropLastModified, window)
		requireMatch(t, got, err, false)
	})
	t.Run("unknown-zone-status", func(t *testing.T) {
		component := matchTestComponent(ical.CompEvent)
		prop := ical.Prop{Name: ical.PropDateTimeStart, Value: "20260620T080000", Params: ical.Params{}}
		prop.Params.Set(ical.ParamTimezoneID, "Custom/Unknown")
		component.Props[ical.PropDateTimeStart] = []ical.Prop{prop}
		got, err := evaluator.MatchProperty(component, ical.PropDateTimeStart, window)
		requireMatchStatus(t, got, err, false, StatusUnknownZone)
	})
	t.Run("effective-due-on-vevent-is-not-derived", func(t *testing.T) {
		// RFC 4791 9.9 defines the effective value only for DTEND on a
		// VEVENT and DUE on a VTODO.
		component := matchTestComponent(ical.CompEvent,
			[2]string{ical.PropDateTimeStart, "20260620T080000Z"},
			[2]string{ical.PropDuration, "PT4H"},
		)
		got, err := evaluator.MatchProperty(component, ical.PropDue, matchTestWindow("20260620T110000Z", "20260620T130000Z"))
		requireMatch(t, got, err, false)
	})
	t.Run("open-window", func(t *testing.T) {
		component := matchTestComponent(ical.CompEvent, [2]string{ical.PropDateTimeStart, "20260620T100000Z"})
		got, err := evaluator.MatchProperty(component, ical.PropDateTimeStart, matchTestWindow("", "20260620T110000Z"))
		requireMatch(t, got, err, true)
		got, err = evaluator.MatchProperty(component, ical.PropDateTimeStart, matchTestWindow("20260620T110000Z", ""))
		requireMatch(t, got, err, false)
	})
}

func TestParseSignedDuration(t *testing.T) {
	for _, test := range []struct {
		value string
		want  time.Duration
		ok    bool
	}{
		{value: "-PT15M", want: -15 * time.Minute, ok: true},
		{value: "PT15M", want: 15 * time.Minute, ok: true},
		{value: "+PT1H30M", want: 90 * time.Minute, ok: true},
		{value: "PT0S", want: 0, ok: true},
		{value: "-P1D", want: -24 * time.Hour, ok: true},
		{value: "P2W", want: 14 * 24 * time.Hour, ok: true},
		{value: "PT", ok: false},
		{value: "P", ok: false},
		{value: "15M", ok: false},
		{value: "PT15X", ok: false},
	} {
		got, err := parseSignedDuration(test.value)
		if test.ok && (err != nil || got != test.want) {
			t.Errorf("parseSignedDuration(%q) = %v, %v; want %v", test.value, got, err, test.want)
		}
		if !test.ok && err == nil {
			t.Errorf("parseSignedDuration(%q) = %v, want error", test.value, got)
		}
	}
}
