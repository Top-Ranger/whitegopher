package dav

import (
	"testing"

	"github.com/emersion/go-ical"

	"github.com/Top-Ranger/whitegopher/internal/icaltime"
)

// The probes in this file mirror the component/property time-range matrix
// profiles (RFC 4791 9.9) so a stop-at-first-error external harness cannot
// hide unreviewed behavior. Times are UTC; windows are [start, end) with an
// inclusive start and a non-inclusive end unless a row says otherwise.

type matrixProbe struct {
	name       string
	start, end string
	want       bool
}

func matrixComponentFilter(component, start, end string) compFilter {
	return compFilter{
		Name: ical.CompCalendar,
		CompFilters: []compFilter{{
			Name:      component,
			TimeRange: &timeRange{Start: start, End: end},
		}},
	}
}

func matrixPropertyFilter(component, property, start, end string) compFilter {
	return compFilter{
		Name: ical.CompCalendar,
		CompFilters: []compFilter{{
			Name: component,
			PropFilters: []propFilter{{
				Name:      property,
				TimeRange: &timeRange{Start: start, End: end},
			}},
		}},
	}
}

func matrixAlarmFilter(component, start, end string) compFilter {
	return compFilter{
		Name: ical.CompCalendar,
		CompFilters: []compFilter{{
			Name: component,
			CompFilters: []compFilter{{
				Name:      ical.CompAlarm,
				TimeRange: &timeRange{Start: start, End: end},
			}},
		}},
	}
}

func runMatrixProbes(t *testing.T, data string, fallback *icaltime.Fallback, filter func(start, end string) compFilter, probes []matrixProbe) {
	t.Helper()
	for _, probe := range probes {
		t.Run(probe.name, func(t *testing.T) {
			if got := matchFilterTestCalendar(t, data, fallback, filter(probe.start, probe.end)); got != probe.want {
				t.Fatalf("match = %v, want %v", got, probe.want)
			}
		})
	}
}

func matrixComponent(body string) string {
	return "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\n" + body + "END:VCALENDAR\r\n"
}

func matrixToDo(extra string) string {
	return "BEGIN:VTODO\r\nUID:matrix\r\nDTSTAMP:20260101T000000Z\r\n" + extra + "END:VTODO\r\n"
}

func matrixJournal(extra string) string {
	return "BEGIN:VJOURNAL\r\nUID:matrix\r\nDTSTAMP:20260101T000000Z\r\n" + extra + "END:VJOURNAL\r\n"
}

func matrixFreeBusy(extra string) string {
	return "BEGIN:VFREEBUSY\r\nUID:matrix\r\nDTSTAMP:20260101T000000Z\r\n" + extra + "END:VFREEBUSY\r\n"
}

func matrixEvent(extra string) string {
	return filterTestEvent(":20260601T090000Z", ":20260601T100000Z", extra)
}

func TestMatrixVEventRows(t *testing.T) {
	component := func(start, end string) compFilter { return matrixComponentFilter(ical.CompEvent, start, end) }
	t.Run("dtend", func(t *testing.T) {
		data := matrixComponent(filterTestEvent(":20260601T090000Z", ":20260601T100000Z", ""))
		runMatrixProbes(t, data, nil, component, []matrixProbe{
			{name: "start-at-start", start: "20260601T090000Z", end: "20260601T100000Z", want: true},
			{name: "end-at-start", start: "20260601T080000Z", end: "20260601T090000Z", want: false},
			{name: "start-at-end", start: "20260601T100000Z", end: "20260601T110000Z", want: false},
			{name: "outside-after", start: "20260601T120000Z", end: "20260601T130000Z", want: false},
		})
	})
	t.Run("duration", func(t *testing.T) {
		data := matrixComponent(filterTestEvent(":20260601T090000Z", "", "DURATION:PT2H\r\n"))
		runMatrixProbes(t, data, nil, component, []matrixProbe{
			{name: "start-at-start", start: "20260601T090000Z", end: "20260601T100000Z", want: true},
			{name: "end-at-start", start: "20260601T080000Z", end: "20260601T090000Z", want: false},
			{name: "start-at-effective-end", start: "20260601T110000Z", end: "20260601T120000Z", want: false},
			{name: "end-at-effective-end", start: "20260601T090000Z", end: "20260601T110000Z", want: true},
		})
	})
	t.Run("date-time-no-end", func(t *testing.T) {
		data := matrixComponent(filterTestEvent(":20260601T090000Z", "", ""))
		runMatrixProbes(t, data, nil, component, []matrixProbe{
			{name: "start-at-value", start: "20260601T090000Z", end: "20260601T100000Z", want: true},
			{name: "end-at-value", start: "20260601T080000Z", end: "20260601T090000Z", want: false},
			{name: "outside-after", start: "20260601T110000Z", end: "20260601T120000Z", want: false},
			{name: "outside-before", start: "20260601T060000Z", end: "20260601T070000Z", want: false},
		})
	})
	t.Run("date-no-end", func(t *testing.T) {
		// DATE 2026-06-03 with a +0200 fallback is the day
		// [2026-06-02T22:00Z, 2026-06-03T22:00Z).
		fallback := filterTestFallback(t, contextTimezone("Query", "+0200"))
		data := matrixComponent("BEGIN:VEVENT\r\nUID:matrix\r\nDTSTAMP:20260101T000000Z\r\nDTSTART;VALUE=DATE:20260603\r\nEND:VEVENT\r\n")
		runMatrixProbes(t, data, fallback, component, []matrixProbe{
			{name: "start-at-start", start: "20260602T220000Z", end: "20260602T230000Z", want: true},
			{name: "end-at-start", start: "20260602T210000Z", end: "20260602T220000Z", want: false},
			{name: "start-at-end", start: "20260603T220000Z", end: "20260603T230000Z", want: false},
			{name: "outside-after", start: "20260604T000000Z", end: "20260604T010000Z", want: false},
		})
	})
}

func TestMatrixVToDoRows(t *testing.T) {
	component := func(start, end string) compFilter { return matrixComponentFilter(ical.CompToDo, start, end) }
	t.Run("start-duration", func(t *testing.T) {
		// DTSTART 09:00 + DURATION PT2H: effective DUE 11:00 with an
		// inclusive boundary at the range start.
		data := matrixComponent(matrixToDo("DTSTART:20260605T090000Z\r\nDURATION:PT2H\r\n"))
		runMatrixProbes(t, data, nil, component, []matrixProbe{
			{name: "start-at-start", start: "20260605T090000Z", end: "20260605T100000Z", want: true},
			{name: "end-at-start", start: "20260605T080000Z", end: "20260605T090000Z", want: false},
			{name: "start-at-effective-due", start: "20260605T110000Z", end: "20260605T120000Z", want: true},
			{name: "end-at-effective-due", start: "20260605T090000Z", end: "20260605T110000Z", want: true},
			{name: "outside-after", start: "20260605T130000Z", end: "20260605T140000Z", want: false},
		})
	})
	t.Run("start-due", func(t *testing.T) {
		// Explicit DUE: a range starting exactly at DUE does not match,
		// unlike the DURATION row.
		data := matrixComponent(matrixToDo("DTSTART:20260605T090000Z\r\nDUE:20260605T110000Z\r\n"))
		runMatrixProbes(t, data, nil, component, []matrixProbe{
			{name: "start-at-start", start: "20260605T090000Z", end: "20260605T100000Z", want: true},
			{name: "end-at-start", start: "20260605T080000Z", end: "20260605T090000Z", want: false},
			{name: "start-at-due", start: "20260605T110000Z", end: "20260605T120000Z", want: false},
			{name: "end-at-due", start: "20260605T090000Z", end: "20260605T110000Z", want: true},
			{name: "outside-after", start: "20260605T130000Z", end: "20260605T140000Z", want: false},
		})
	})
	t.Run("start-only", func(t *testing.T) {
		data := matrixComponent(matrixToDo("DTSTART:20260605T090000Z\r\n"))
		runMatrixProbes(t, data, nil, component, []matrixProbe{
			{name: "start-at-value", start: "20260605T090000Z", end: "20260605T100000Z", want: true},
			{name: "end-at-value", start: "20260605T080000Z", end: "20260605T090000Z", want: false},
			{name: "outside-after", start: "20260605T110000Z", end: "20260605T120000Z", want: false},
		})
	})
	t.Run("due-only", func(t *testing.T) {
		// (start < DUE) AND (end >= DUE): inclusive at the range end.
		data := matrixComponent(matrixToDo("DUE:20260610T110000Z\r\n"))
		runMatrixProbes(t, data, nil, component, []matrixProbe{
			{name: "around-due", start: "20260610T100000Z", end: "20260610T120000Z", want: true},
			{name: "start-at-due", start: "20260610T110000Z", end: "20260610T120000Z", want: false},
			{name: "end-at-due", start: "20260610T100000Z", end: "20260610T110000Z", want: true},
			{name: "before-due", start: "20260610T080000Z", end: "20260610T090000Z", want: false},
			{name: "after-due", start: "20260610T130000Z", end: "20260610T140000Z", want: false},
			{name: "open-end-at-due", start: "", end: "20260610T110000Z", want: true},
			{name: "open-start-at-due", start: "20260610T110000Z", end: "", want: false},
		})
	})
	t.Run("completed-created", func(t *testing.T) {
		data := matrixComponent(matrixToDo("COMPLETED:20260707T120000Z\r\nCREATED:20260707T100000Z\r\n"))
		runMatrixProbes(t, data, nil, component, []matrixProbe{
			{name: "start-at-completed", start: "20260707T120000Z", end: "20260707T130000Z", want: true},
			{name: "between-created-completed", start: "20260707T103000Z", end: "20260707T113000Z", want: true},
			{name: "start-after-both", start: "20260707T130000Z", end: "20260707T140000Z", want: false},
			{name: "end-at-created", start: "20260707T090000Z", end: "20260707T100000Z", want: true},
			{name: "end-before-created", start: "20260707T070000Z", end: "20260707T080000Z", want: false},
		})
	})
	t.Run("completed-only", func(t *testing.T) {
		// (start <= COMPLETED) AND (end >= COMPLETED): inclusive both sides.
		data := matrixComponent(matrixToDo("COMPLETED:20260708T120000Z\r\n"))
		runMatrixProbes(t, data, nil, component, []matrixProbe{
			{name: "start-at-value", start: "20260708T120000Z", end: "20260708T130000Z", want: true},
			{name: "end-at-value", start: "20260708T110000Z", end: "20260708T120000Z", want: true},
			{name: "outside-after", start: "20260708T140000Z", end: "20260708T150000Z", want: false},
			{name: "outside-before", start: "20260708T090000Z", end: "20260708T100000Z", want: false},
		})
	})
	t.Run("created-only", func(t *testing.T) {
		// (end > CREATED): any range ending after CREATED matches.
		data := matrixComponent(matrixToDo("CREATED:20260709T100000Z\r\n"))
		runMatrixProbes(t, data, nil, component, []matrixProbe{
			{name: "around-created", start: "20260709T090000Z", end: "20260709T110000Z", want: true},
			{name: "end-at-created", start: "20260709T090000Z", end: "20260709T100000Z", want: false},
			{name: "start-after-created", start: "20260709T120000Z", end: "20260709T130000Z", want: true},
			{name: "before-created", start: "20260709T070000Z", end: "20260709T080000Z", want: false},
		})
	})
	t.Run("no-temporal-properties", func(t *testing.T) {
		data := matrixComponent(matrixToDo("SUMMARY:No temporal properties\r\n"))
		runMatrixProbes(t, data, nil, component, []matrixProbe{
			{name: "far-past", start: "20260101T000000Z", end: "20260101T010000Z", want: true},
			{name: "far-future", start: "20260620T000000Z", end: "20260620T010000Z", want: true},
		})
	})
	t.Run("recurring-start-duration-inclusive-boundary", func(t *testing.T) {
		// The inclusive effective-DUE boundary must survive occurrence
		// generation for every recurrence instance, not just the master.
		data := matrixComponent(matrixToDo("DTSTART:20260605T090000Z\r\nDURATION:PT2H\r\nRRULE:FREQ=DAILY;COUNT=3\r\n"))
		runMatrixProbes(t, data, nil, component, []matrixProbe{
			{name: "second-instance-start-at-effective-due", start: "20260606T110000Z", end: "20260606T120000Z", want: true},
			{name: "second-instance-after-due", start: "20260606T113000Z", end: "20260606T123000Z", want: false},
			{name: "third-instance-start-at-effective-due", start: "20260607T110000Z", end: "20260607T120000Z", want: true},
			{name: "after-last-instance", start: "20260608T110000Z", end: "20260608T120000Z", want: false},
		})
	})
}

func TestMatrixVJournalRows(t *testing.T) {
	component := func(start, end string) compFilter { return matrixComponentFilter(ical.CompJournal, start, end) }
	t.Run("date-time", func(t *testing.T) {
		data := matrixComponent(matrixJournal("DTSTART:20260612T090000Z\r\n"))
		runMatrixProbes(t, data, nil, component, []matrixProbe{
			{name: "start-at-value", start: "20260612T090000Z", end: "20260612T100000Z", want: true},
			{name: "end-at-value", start: "20260612T080000Z", end: "20260612T090000Z", want: false},
			{name: "outside-after", start: "20260612T110000Z", end: "20260612T120000Z", want: false},
		})
	})
	t.Run("date", func(t *testing.T) {
		fallback := filterTestFallback(t, contextTimezone("Query", "+0200"))
		data := matrixComponent(matrixJournal("DTSTART;VALUE=DATE:20260613\r\n"))
		runMatrixProbes(t, data, fallback, component, []matrixProbe{
			{name: "start-at-start", start: "20260612T220000Z", end: "20260612T230000Z", want: true},
			{name: "end-at-start", start: "20260612T210000Z", end: "20260612T220000Z", want: false},
			{name: "start-at-end", start: "20260613T220000Z", end: "20260613T230000Z", want: false},
		})
	})
	t.Run("no-start", func(t *testing.T) {
		// Authoritative false, not a fail-open incomplete evaluation.
		data := matrixComponent(matrixJournal("SUMMARY:No DTSTART\r\n"))
		runMatrixProbes(t, data, nil, component, []matrixProbe{
			{name: "arbitrary-range", start: "20260612T090000Z", end: "20260612T100000Z", want: false},
			{name: "another-range", start: "20260613T090000Z", end: "20260613T100000Z", want: false},
		})
	})
}

func TestMatrixVFreeBusyRows(t *testing.T) {
	component := func(start, end string) compFilter { return matrixComponentFilter(ical.CompFreeBusy, start, end) }
	t.Run("start-end", func(t *testing.T) {
		// DTSTART+DTEND take priority with an inclusive DTEND boundary;
		// the FREEBUSY period must be ignored.
		data := matrixComponent(matrixFreeBusy("DTSTART:20260615T090000Z\r\nDTEND:20260615T100000Z\r\nFREEBUSY:20260616T140000Z/20260616T150000Z\r\n"))
		runMatrixProbes(t, data, nil, component, []matrixProbe{
			{name: "start-at-start", start: "20260615T090000Z", end: "20260615T100000Z", want: true},
			{name: "end-at-start", start: "20260615T080000Z", end: "20260615T090000Z", want: false},
			{name: "start-at-end", start: "20260615T100000Z", end: "20260615T110000Z", want: true},
			{name: "outside-after", start: "20260615T120000Z", end: "20260615T130000Z", want: false},
			{name: "freebusy-period-ignored", start: "20260616T140000Z", end: "20260616T150000Z", want: false},
		})
	})
	t.Run("periods", func(t *testing.T) {
		data := matrixComponent(matrixFreeBusy("FREEBUSY;FBTYPE=FREE:20260616T090000Z/20260616T100000Z\r\nFREEBUSY;FBTYPE=BUSY-TENTATIVE:20260616T140000Z/20260616T150000Z\r\n"))
		runMatrixProbes(t, data, nil, component, []matrixProbe{
			{name: "start-at-start", start: "20260616T090000Z", end: "20260616T100000Z", want: true},
			{name: "end-at-start", start: "20260616T080000Z", end: "20260616T090000Z", want: false},
			{name: "start-at-end", start: "20260616T100000Z", end: "20260616T110000Z", want: false},
			{name: "second-period", start: "20260616T140000Z", end: "20260616T150000Z", want: true},
			{name: "outside-after", start: "20260616T160000Z", end: "20260616T170000Z", want: false},
		})
	})
	t.Run("no-periods", func(t *testing.T) {
		data := matrixComponent(matrixFreeBusy("COMMENT:No periods\r\n"))
		runMatrixProbes(t, data, nil, component, []matrixProbe{
			{name: "arbitrary-range", start: "20260615T090000Z", end: "20260615T100000Z", want: false},
			{name: "another-range", start: "20260616T090000Z", end: "20260616T100000Z", want: false},
		})
	})
	t.Run("duration-ignored", func(t *testing.T) {
		data := matrixComponent(matrixFreeBusy("DTSTART:20260615T090000Z\r\nDTEND:20260615T100000Z\r\nDURATION:PT10H\r\n"))
		runMatrixProbes(t, data, nil, component, []matrixProbe{
			{name: "start-at-end", start: "20260615T100000Z", end: "20260615T110000Z", want: true},
			{name: "end-at-start", start: "20260615T080000Z", end: "20260615T090000Z", want: false},
			{name: "duration-span-ignored", start: "20260615T190000Z", end: "20260615T200000Z", want: false},
		})
	})
}

func TestMatrixVAlarmRows(t *testing.T) {
	alarm := func(trigger string, extra string) string {
		return "BEGIN:VALARM\r\nACTION:DISPLAY\r\nDESCRIPTION:Alarm\r\n" + trigger + extra + "END:VALARM\r\n"
	}
	t.Run("absolute", func(t *testing.T) {
		data := matrixComponent(matrixEvent(alarm("TRIGGER;VALUE=DATE-TIME:20260618T120000Z\r\n", "")))
		filter := func(start, end string) compFilter { return matrixAlarmFilter(ical.CompEvent, start, end) }
		runMatrixProbes(t, data, nil, filter, []matrixProbe{
			{name: "start-at-value", start: "20260618T120000Z", end: "20260618T130000Z", want: true},
			{name: "end-at-value", start: "20260618T110000Z", end: "20260618T120000Z", want: false},
			{name: "outside-after", start: "20260618T140000Z", end: "20260618T150000Z", want: false},
			{name: "outside-before", start: "20260618T090000Z", end: "20260618T100000Z", want: false},
		})
	})
	t.Run("relative-start", func(t *testing.T) {
		// Parent DTSTART 09:00, TRIGGER -PT15M -> 08:45.
		data := matrixComponent(matrixEvent(alarm("TRIGGER:-PT15M\r\n", "")))
		filter := func(start, end string) compFilter { return matrixAlarmFilter(ical.CompEvent, start, end) }
		runMatrixProbes(t, data, nil, filter, []matrixProbe{
			{name: "start-at-value", start: "20260601T084500Z", end: "20260601T094500Z", want: true},
			{name: "end-at-value", start: "20260601T074500Z", end: "20260601T084500Z", want: false},
			{name: "outside-after", start: "20260601T104500Z", end: "20260601T114500Z", want: false},
		})
	})
	t.Run("relative-end", func(t *testing.T) {
		// VTODO parent DTSTART 09:00 DUE 10:00, RELATED=END PT15M -> 10:15.
		data := matrixComponent(matrixToDo("DTSTART:20260618T090000Z\r\nDUE:20260618T100000Z\r\n" + alarm("TRIGGER;RELATED=END:PT15M\r\n", "")))
		filter := func(start, end string) compFilter { return matrixAlarmFilter(ical.CompToDo, start, end) }
		runMatrixProbes(t, data, nil, filter, []matrixProbe{
			{name: "start-at-value", start: "20260618T101500Z", end: "20260618T111500Z", want: true},
			{name: "end-at-value", start: "20260618T091500Z", end: "20260618T101500Z", want: false},
			{name: "outside-after", start: "20260618T121500Z", end: "20260618T131500Z", want: false},
		})
	})
	t.Run("repeat", func(t *testing.T) {
		// TRIGGER -PT15M with REPEAT:2 DURATION:PT1H -> 08:45, 09:45, 10:45.
		data := matrixComponent(matrixEvent(alarm("TRIGGER:-PT15M\r\n", "REPEAT:2\r\nDURATION:PT1H\r\n")))
		filter := func(start, end string) compFilter { return matrixAlarmFilter(ical.CompEvent, start, end) }
		runMatrixProbes(t, data, nil, filter, []matrixProbe{
			{name: "initial-trigger", start: "20260601T084500Z", end: "20260601T094500Z", want: true},
			{name: "second-trigger", start: "20260601T094500Z", end: "20260601T104500Z", want: true},
			{name: "third-trigger", start: "20260601T104500Z", end: "20260601T114500Z", want: true},
			{name: "after-repetitions", start: "20260601T124500Z", end: "20260601T134500Z", want: false},
		})
	})
	t.Run("repeat-without-duration-does-not-repeat", func(t *testing.T) {
		// RFC 5545 3.6.6: without DURATION the alarm does not repeat.
		data := matrixComponent(matrixEvent(alarm("TRIGGER:-PT15M\r\n", "REPEAT:2\r\n")))
		filter := func(start, end string) compFilter { return matrixAlarmFilter(ical.CompEvent, start, end) }
		runMatrixProbes(t, data, nil, filter, []matrixProbe{
			{name: "initial-trigger", start: "20260601T084500Z", end: "20260601T094500Z", want: true},
			{name: "would-be-second-trigger", start: "20260601T094500Z", end: "20260601T104500Z", want: false},
		})
	})
}

func TestMatrixPropertyRows(t *testing.T) {
	property := func(component, name string) func(start, end string) compFilter {
		return func(start, end string) compFilter { return matrixPropertyFilter(component, name, start, end) }
	}
	instantProbes := func(value string) []matrixProbe {
		return []matrixProbe{
			{name: "start-at-value", start: value, end: "20260620T110000Z", want: true},
			{name: "end-at-value", start: "20260620T090000Z", end: value, want: false},
			{name: "outside-after", start: "20260620T120000Z", end: "20260620T130000Z", want: false},
			{name: "outside-before", start: "20260620T060000Z", end: "20260620T070000Z", want: false},
		}
	}
	t.Run("dtstart", func(t *testing.T) {
		data := matrixComponent(filterTestEvent(":20260620T100000Z", ":20260620T120000Z", ""))
		runMatrixProbes(t, data, nil, property(ical.CompEvent, ical.PropDateTimeStart), instantProbes("20260620T100000Z"))
	})
	t.Run("dtend", func(t *testing.T) {
		data := matrixComponent(filterTestEvent(":20260620T080000Z", ":20260620T100000Z", ""))
		runMatrixProbes(t, data, nil, property(ical.CompEvent, ical.PropDateTimeEnd), instantProbes("20260620T100000Z"))
	})
	t.Run("dtend-effective", func(t *testing.T) {
		// No literal DTEND: the effective DTEND from DTSTART+DURATION
		// (08:00 + PT4H = 12:00) must match a DTEND prop-filter.
		data := matrixComponent(filterTestEvent(":20260620T080000Z", "", "DURATION:PT4H\r\n"))
		runMatrixProbes(t, data, nil, property(ical.CompEvent, ical.PropDateTimeEnd), []matrixProbe{
			{name: "start-at-effective-end", start: "20260620T120000Z", end: "20260620T130000Z", want: true},
			{name: "end-at-effective-end", start: "20260620T110000Z", end: "20260620T120000Z", want: false},
			{name: "outside-after", start: "20260620T130000Z", end: "20260620T140000Z", want: false},
			{name: "start-at-start", start: "20260620T080000Z", end: "20260620T090000Z", want: false},
		})
	})
	t.Run("due", func(t *testing.T) {
		data := matrixComponent(matrixToDo("DTSTART:20260620T080000Z\r\nDUE:20260620T100000Z\r\n"))
		runMatrixProbes(t, data, nil, property(ical.CompToDo, ical.PropDue), instantProbes("20260620T100000Z"))
	})
	t.Run("due-effective", func(t *testing.T) {
		data := matrixComponent(matrixToDo("DTSTART:20260620T080000Z\r\nDURATION:PT4H\r\n"))
		runMatrixProbes(t, data, nil, property(ical.CompToDo, ical.PropDue), []matrixProbe{
			{name: "start-at-effective-due", start: "20260620T120000Z", end: "20260620T130000Z", want: true},
			{name: "end-at-effective-due", start: "20260620T110000Z", end: "20260620T120000Z", want: false},
			{name: "outside-after", start: "20260620T130000Z", end: "20260620T140000Z", want: false},
		})
	})
	t.Run("dtstamp", func(t *testing.T) {
		data := matrixComponent(filterTestEvent(":20260620T080000Z", "", ""))
		runMatrixProbes(t, data, nil, property(ical.CompEvent, ical.PropDateTimeStamp), []matrixProbe{
			{name: "start-at-value", start: "20260101T000000Z", end: "20260101T010000Z", want: true},
			{name: "end-at-value", start: "20251231T230000Z", end: "20260101T000000Z", want: false},
			{name: "outside-after", start: "20260101T020000Z", end: "20260101T030000Z", want: false},
		})
	})
	t.Run("last-modified", func(t *testing.T) {
		data := matrixComponent(filterTestEvent(":20260620T080000Z", "", "LAST-MODIFIED:20260620T100000Z\r\n"))
		runMatrixProbes(t, data, nil, property(ical.CompEvent, ical.PropLastModified), instantProbes("20260620T100000Z"))
	})
	t.Run("completed", func(t *testing.T) {
		data := matrixComponent(matrixToDo("COMPLETED:20260620T100000Z\r\n"))
		runMatrixProbes(t, data, nil, property(ical.CompToDo, ical.PropCompleted), instantProbes("20260620T100000Z"))
	})
	t.Run("created", func(t *testing.T) {
		data := matrixComponent(matrixToDo("CREATED:20260620T100000Z\r\n"))
		runMatrixProbes(t, data, nil, property(ical.CompToDo, ical.PropCreated), instantProbes("20260620T100000Z"))
	})
	t.Run("absent", func(t *testing.T) {
		// An absent property with no effective value is authoritatively
		// false, not a fail-open match.
		data := matrixComponent(filterTestEvent(":20260620T080000Z", "", ""))
		runMatrixProbes(t, data, nil, property(ical.CompEvent, ical.PropDateTimeEnd), []matrixProbe{
			{name: "arbitrary-range", start: "20260620T100000Z", end: "20260620T110000Z", want: false},
			{name: "another-range", start: "20260621T100000Z", end: "20260621T110000Z", want: false},
		})
	})
}

func TestMatrixFailOpenPolicy(t *testing.T) {
	component := func(name string) func(start, end string) compFilter {
		return func(start, end string) compFilter { return matrixComponentFilter(name, start, end) }
	}
	t.Run("vtodo-unknown-zone-fails-open", func(t *testing.T) {
		data := matrixComponent(matrixToDo("DTSTART;TZID=Custom/Unknown:20260605T090000\r\nDUE;TZID=Custom/Unknown:20260605T110000\r\n"))
		if !matchFilterTestCalendar(t, data, nil, component(ical.CompToDo)("20270101T000000Z", "20270102T000000Z")) {
			t.Fatal("unknown-zone VTODO did not fail open")
		}
	})
	t.Run("vtodo-invalid-combination-fails-closed", func(t *testing.T) {
		// DTSTART+DUE+DURATION has no RFC 4791 9.9 row: invalid-value,
		// which is not a fail-open status.
		data := matrixComponent(matrixToDo("DTSTART:20260605T090000Z\r\nDUE:20260605T110000Z\r\nDURATION:PT2H\r\n"))
		if matchFilterTestCalendar(t, data, nil, component(ical.CompToDo)("20260605T090000Z", "20260605T120000Z")) {
			t.Fatal("invalid VTODO combination failed open")
		}
	})
	t.Run("vjournal-no-start-is-authoritative", func(t *testing.T) {
		data := matrixComponent(matrixJournal("SUMMARY:No DTSTART\r\n"))
		if matchFilterTestCalendar(t, data, nil, component(ical.CompJournal)("20260612T090000Z", "20260612T100000Z")) {
			t.Fatal("VJOURNAL without DTSTART failed open")
		}
	})
	t.Run("valarm-repeat-cap-fails-open", func(t *testing.T) {
		data := matrixComponent(matrixEvent("BEGIN:VALARM\r\nACTION:DISPLAY\r\nTRIGGER:-PT15M\r\nREPEAT:10001\r\nDURATION:PT1H\r\nEND:VALARM\r\n"))
		filter := matrixAlarmFilter(ical.CompEvent, "20270101T000000Z", "20270102T000000Z")
		if !matchFilterTestCalendar(t, data, nil, filter) {
			t.Fatal("VALARM over the repeat cap did not fail open")
		}
	})
	t.Run("valarm-unknown-zone-trigger-fails-open", func(t *testing.T) {
		data := matrixComponent(matrixEvent("BEGIN:VALARM\r\nACTION:DISPLAY\r\nTRIGGER;VALUE=DATE-TIME;TZID=Custom/Unknown:20260618T120000\r\nEND:VALARM\r\n"))
		filter := matrixAlarmFilter(ical.CompEvent, "20270101T000000Z", "20270102T000000Z")
		if !matchFilterTestCalendar(t, data, nil, filter) {
			t.Fatal("VALARM with unknown-zone trigger did not fail open")
		}
	})
	t.Run("property-effective-unknown-zone-fails-open", func(t *testing.T) {
		data := matrixComponent(filterTestEvent(";TZID=Custom/Unknown:20260620T080000", "", "DURATION:PT4H\r\n"))
		filter := matrixPropertyFilter(ical.CompEvent, ical.PropDateTimeEnd, "20270101T000000Z", "20270102T000000Z")
		if !matchFilterTestCalendar(t, data, nil, filter) {
			t.Fatal("effective DTEND with unknown zone did not fail open")
		}
	})
	t.Run("property-absent-is-authoritative", func(t *testing.T) {
		data := matrixComponent(filterTestEvent(":20260620T080000Z", "", ""))
		filter := matrixPropertyFilter(ical.CompEvent, ical.PropDateTimeEnd, "20260620T080000Z", "20260620T090000Z")
		if matchFilterTestCalendar(t, data, nil, filter) {
			t.Fatal("absent DTEND failed open")
		}
	})
}
