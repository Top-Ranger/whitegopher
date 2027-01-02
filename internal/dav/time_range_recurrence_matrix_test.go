package dav

import (
	"bytes"
	"strings"
	"testing"

	"github.com/emersion/go-ical"

	"github.com/Top-Ranger/whitegopher/internal/index"
)

// Recurrence matrix profiles (RFC 4791 9.9 preamble, 9.6.5, 9.6.6) with the
// master and its overrides in ONE calendar object resource, as RFC 4791 4.1
// requires. Times are UTC; windows are [start, end).

func recurrenceMatrixCalendar(component string, components ...[]string) string {
	var b strings.Builder
	b.WriteString("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\n")
	for _, lines := range components {
		if lines == nil {
			continue
		}
		b.WriteString("BEGIN:" + component + "\r\nUID:matrix-recurrence\r\nDTSTAMP:20260101T000000Z\r\n")
		for _, line := range lines {
			b.WriteString(line + "\r\n")
		}
		b.WriteString("END:" + component + "\r\n")
	}
	b.WriteString("END:VCALENDAR\r\n")
	return b.String()
}

func recurrenceRenderData(t *testing.T, data string) []byte {
	t.Helper()
	b := []byte(data)
	if _, err := index.Parse(b); err != nil {
		t.Fatalf("invalid recurrence matrix data: %v", err)
	}
	return b
}

func recurrenceEventData() string {
	return recurrenceMatrixCalendar("VEVENT",
		[]string{
			"DTSTART:20260601T090000Z",
			"DTEND:20260601T100000Z",
			"RRULE:FREQ=DAILY;COUNT=4",
			"EXDATE:20260603T090000Z",
			"SUMMARY:Recurrence master",
		},
		[]string{
			"RECURRENCE-ID:20260602T090000Z",
			"DTSTART:20260605T120000Z",
			"DTEND:20260605T130000Z",
			"SUMMARY:Moved override",
		})
}

func recurrenceToDoData() string {
	return recurrenceMatrixCalendar("VTODO",
		[]string{
			"DTSTART:20260601T090000Z",
			"DURATION:PT2H",
			"RRULE:FREQ=DAILY;COUNT=3",
			"SUMMARY:Todo recurrence master",
		},
		[]string{
			"RECURRENCE-ID:20260602T090000Z",
			"DTSTART:20260604T120000Z",
			"DURATION:PT1H",
			"SUMMARY:Todo moved override",
		})
}

func recurrenceJournalData() string {
	return recurrenceMatrixCalendar("VJOURNAL",
		[]string{
			"DTSTART:20260601T090000Z",
			"RRULE:FREQ=DAILY;COUNT=3",
			"SUMMARY:Journal recurrence master",
		},
		[]string{
			"RECURRENCE-ID:20260602T090000Z",
			"DTSTART:20260604T120000Z",
			"SUMMARY:Journal moved override",
		})
}

func recurrenceRangeData() string {
	return recurrenceMatrixCalendar("VEVENT",
		[]string{
			"DTSTART:20260601T090000Z",
			"DTEND:20260601T100000Z",
			"RRULE:FREQ=DAILY;COUNT=4",
			"SUMMARY:Range recurrence master",
		},
		[]string{
			"RECURRENCE-ID;RANGE=THISANDFUTURE:20260602T090000Z",
			"DTSTART:20260605T120000Z",
			"DTEND:20260605T130000Z",
			"SUMMARY:Range moved override",
		})
}

func TestRecurrenceMatrixComponentFilters(t *testing.T) {
	component := func(name string) func(start, end string) compFilter {
		return func(start, end string) compFilter { return matrixComponentFilter(name, start, end) }
	}
	t.Run("vevent-recurrence", func(t *testing.T) {
		runMatrixProbes(t, recurrenceEventData(), nil, component(ical.CompEvent), []matrixProbe{
			{name: "initial", start: "20260601T090000Z", end: "20260601T100000Z", want: true},
			{name: "original-override", start: "20260602T090000Z", end: "20260602T100000Z", want: false},
			{name: "excluded", start: "20260603T090000Z", end: "20260603T100000Z", want: false},
			{name: "ordinary", start: "20260604T090000Z", end: "20260604T100000Z", want: true},
			{name: "moved", start: "20260605T120000Z", end: "20260605T130000Z", want: true},
		})
	})
	t.Run("vtodo-recurrence", func(t *testing.T) {
		runMatrixProbes(t, recurrenceToDoData(), nil, component(ical.CompToDo), []matrixProbe{
			{name: "initial", start: "20260601T090000Z", end: "20260601T100000Z", want: true},
			{name: "original-override", start: "20260602T090000Z", end: "20260602T100000Z", want: false},
			{name: "ordinary", start: "20260603T090000Z", end: "20260603T100000Z", want: true},
			{name: "moved", start: "20260604T120000Z", end: "20260604T130000Z", want: true},
			{name: "start-at-effective-due", start: "20260601T110000Z", end: "20260601T120000Z", want: true},
		})
	})
	t.Run("vjournal-recurrence", func(t *testing.T) {
		runMatrixProbes(t, recurrenceJournalData(), nil, component(ical.CompJournal), []matrixProbe{
			{name: "initial", start: "20260601T090000Z", end: "20260601T100000Z", want: true},
			{name: "original-override", start: "20260602T090000Z", end: "20260602T100000Z", want: false},
			{name: "ordinary", start: "20260603T090000Z", end: "20260603T100000Z", want: true},
			{name: "moved", start: "20260604T120000Z", end: "20260604T130000Z", want: true},
		})
	})
}

func TestRecurrenceMatrixEffectivePropertyFilters(t *testing.T) {
	property := func(component, name string) func(start, end string) compFilter {
		return func(start, end string) compFilter { return matrixPropertyFilter(component, name, start, end) }
	}
	t.Run("vevent-recurrence-effective-end", func(t *testing.T) {
		runMatrixProbes(t, recurrenceEventData(), nil, property(ical.CompEvent, ical.PropDateTimeEnd), []matrixProbe{
			{name: "initial-end", start: "20260601T100000Z", end: "20260601T110000Z", want: true},
			{name: "original-end", start: "20260602T100000Z", end: "20260602T110000Z", want: false},
			{name: "excluded-end", start: "20260603T100000Z", end: "20260603T110000Z", want: false},
			{name: "ordinary-end", start: "20260604T100000Z", end: "20260604T110000Z", want: true},
			{name: "moved-end", start: "20260605T130000Z", end: "20260605T140000Z", want: true},
		})
	})
	t.Run("vtodo-recurrence-effective-due", func(t *testing.T) {
		runMatrixProbes(t, recurrenceToDoData(), nil, property(ical.CompToDo, ical.PropDue), []matrixProbe{
			{name: "initial-due", start: "20260601T110000Z", end: "20260601T120000Z", want: true},
			{name: "original-due", start: "20260602T110000Z", end: "20260602T120000Z", want: false},
			{name: "ordinary-due", start: "20260603T110000Z", end: "20260603T120000Z", want: true},
			{name: "moved-due", start: "20260604T130000Z", end: "20260604T140000Z", want: true},
		})
	})
	t.Run("vevent-recurrence-dtstart", func(t *testing.T) {
		runMatrixProbes(t, recurrenceEventData(), nil, property(ical.CompEvent, ical.PropDateTimeStart), []matrixProbe{
			{name: "initial-start", start: "20260601T090000Z", end: "20260601T100000Z", want: true},
			{name: "original-start", start: "20260602T090000Z", end: "20260602T100000Z", want: false},
			{name: "ordinary-start", start: "20260604T090000Z", end: "20260604T100000Z", want: true},
			{name: "moved-start", start: "20260605T120000Z", end: "20260605T130000Z", want: true},
		})
	})
}

// requireExpandedComponents asserts the strict RFC 4791 9.6.5 output shape:
// no recurrence properties, no VTIMEZONE or TZID references, and exactly the
// wanted components in emission order with UTC values. An empty expected
// value asserts the property is absent.
func requireExpandedComponents(t *testing.T, out string, component string, want []map[string]string) {
	t.Helper()
	for _, unwanted := range []string{"RRULE", "RDATE", "EXDATE", "EXRULE", "TZID", "BEGIN:VTIMEZONE", "DURATION"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("unexpected %q in expanded output:\n%s", unwanted, out)
		}
	}
	frames := strings.Split(out, "BEGIN:"+component)
	if len(frames)-1 != len(want) {
		t.Fatalf("component count = %d, want %d:\n%s", len(frames)-1, len(want), out)
	}
	for i, expected := range want {
		frame := frames[i+1]
		for name, value := range expected {
			if value == "" {
				if strings.Contains(frame, name+":") || strings.Contains(frame, name+";") {
					t.Errorf("component %d unexpectedly carries %s:\n%s", i, name, frame)
				}
				continue
			}
			if !strings.Contains(frame, name+":"+value+"\r\n") && !strings.Contains(frame, name+";VALUE=DATE:"+value+"\r\n") {
				t.Errorf("component %d missing %s %q:\n%s", i, name, value, frame)
			}
		}
	}
}

func TestRecurrenceMatrixExpansion(t *testing.T) {
	expand := func(start, end string) *calDataSpec {
		return &calDataSpec{expand: testSpanPointer(testSpan(start, end))}
	}
	t.Run("vevent expand-all", func(t *testing.T) {
		out := renderTestData(t, recurrenceRenderData(t, recurrenceEventData()), expand("20260601T000000Z", "20260606T000000Z"), nil)
		requireExpandedComponents(t, out, "VEVENT", []map[string]string{
			{"DTSTART": "20260601T090000Z", "DTEND": "20260601T100000Z", "RECURRENCE-ID": "", "SUMMARY": "Recurrence master"},
			{"DTSTART": "20260604T090000Z", "DTEND": "20260604T100000Z", "RECURRENCE-ID": "20260604T090000Z", "SUMMARY": "Recurrence master"},
			{"DTSTART": "20260605T120000Z", "DTEND": "20260605T130000Z", "RECURRENCE-ID": "20260602T090000Z", "SUMMARY": "Moved override"},
		})
	})
	t.Run("vevent expand-ordinary", func(t *testing.T) {
		out := renderTestData(t, recurrenceRenderData(t, recurrenceEventData()), expand("20260604T090000Z", "20260604T100000Z"), nil)
		requireExpandedComponents(t, out, "VEVENT", []map[string]string{
			{"DTSTART": "20260604T090000Z", "DTEND": "20260604T100000Z", "RECURRENCE-ID": "20260604T090000Z"},
		})
	})
	t.Run("vevent expand-moved", func(t *testing.T) {
		out := renderTestData(t, recurrenceRenderData(t, recurrenceEventData()), expand("20260605T120000Z", "20260605T130000Z"), nil)
		requireExpandedComponents(t, out, "VEVENT", []map[string]string{
			{"DTSTART": "20260605T120000Z", "DTEND": "20260605T130000Z", "RECURRENCE-ID": "20260602T090000Z", "SUMMARY": "Moved override"},
		})
	})
	t.Run("vevent expand-original-is-empty", func(t *testing.T) {
		out := renderTestData(t, recurrenceRenderData(t, recurrenceEventData()), expand("20260602T090000Z", "20260602T100000Z"), nil)
		if strings.Contains(out, "BEGIN:VEVENT") {
			t.Fatalf("moved-away original instance was expanded:\n%s", out)
		}
	})
	t.Run("vtodo expand-all", func(t *testing.T) {
		out := renderTestData(t, recurrenceRenderData(t, recurrenceToDoData()), expand("20260601T000000Z", "20260605T000000Z"), nil)
		requireExpandedComponents(t, out, "VTODO", []map[string]string{
			{"DTSTART": "20260601T090000Z", "DUE": "20260601T110000Z", "RECURRENCE-ID": "", "SUMMARY": "Todo recurrence master"},
			{"DTSTART": "20260603T090000Z", "DUE": "20260603T110000Z", "RECURRENCE-ID": "20260603T090000Z", "SUMMARY": "Todo recurrence master"},
			{"DTSTART": "20260604T120000Z", "DUE": "20260604T130000Z", "RECURRENCE-ID": "20260602T090000Z", "SUMMARY": "Todo moved override"},
		})
	})
	t.Run("vjournal expand-all", func(t *testing.T) {
		out := renderTestData(t, recurrenceRenderData(t, recurrenceJournalData()), expand("20260601T000000Z", "20260605T000000Z"), nil)
		requireExpandedComponents(t, out, "VJOURNAL", []map[string]string{
			{"DTSTART": "20260601T090000Z", "RECURRENCE-ID": "", "SUMMARY": "Journal recurrence master"},
			{"DTSTART": "20260603T090000Z", "RECURRENCE-ID": "20260603T090000Z", "SUMMARY": "Journal recurrence master"},
			{"DTSTART": "20260604T120000Z", "RECURRENCE-ID": "20260602T090000Z", "SUMMARY": "Journal moved override"},
		})
	})
	t.Run("zoned series expands to UTC without zone references", func(t *testing.T) {
		data := testCalendar(t,
			"BEGIN:VTIMEZONE",
			"TZID:Custom/Fixed",
			"BEGIN:STANDARD",
			"DTSTART:19700101T000000",
			"TZOFFSETFROM:+0200",
			"TZOFFSETTO:+0200",
			"END:STANDARD",
			"END:VTIMEZONE",
			"BEGIN:VEVENT",
			"UID:matrix-recurrence",
			"DTSTAMP:20260101T000000Z",
			"DTSTART;TZID=Custom/Fixed:20260601T090000",
			"DTEND;TZID=Custom/Fixed:20260601T100000",
			"RRULE:FREQ=DAILY;COUNT=2",
			"END:VEVENT",
			"BEGIN:VEVENT",
			"UID:matrix-recurrence",
			"DTSTAMP:20260101T000000Z",
			"RECURRENCE-ID;TZID=Custom/Fixed:20260602T090000",
			"DTSTART;TZID=Custom/Fixed:20260602T120000",
			"DTEND;TZID=Custom/Fixed:20260602T130000",
			"END:VEVENT",
		)
		out := renderTestData(t, data, expand("20260601T000000Z", "20260603T000000Z"), nil)
		requireExpandedComponents(t, out, "VEVENT", []map[string]string{
			{"DTSTART": "20260601T070000Z", "DTEND": "20260601T080000Z", "RECURRENCE-ID": ""},
			{"DTSTART": "20260602T100000Z", "DTEND": "20260602T110000Z", "RECURRENCE-ID": "20260602T070000Z"},
		})
	})
}

func TestRecurrenceMatrixLimiting(t *testing.T) {
	limit := func(start, end string) *calDataSpec {
		return &calDataSpec{limit: testSpanPointer(testSpan(start, end))}
	}
	t.Run("vevent limit-original retains override by original time", func(t *testing.T) {
		out := renderTestData(t, recurrenceRenderData(t, recurrenceEventData()), limit("20260602T090000Z", "20260602T100000Z"), nil)
		if got := strings.Count(out, "BEGIN:VEVENT"); got != 2 {
			t.Fatalf("component count = %d, want master + override:\n%s", got, out)
		}
		if !strings.Contains(out, "RRULE:FREQ=DAILY;COUNT=4") {
			t.Errorf("master lost its RRULE:\n%s", out)
		}
		if !strings.Contains(out, "RECURRENCE-ID:20260602T090000Z") {
			t.Errorf("override lost its original RECURRENCE-ID:\n%s", out)
		}
	})
	t.Run("vevent limit-current retains override by current time", func(t *testing.T) {
		out := renderTestData(t, recurrenceRenderData(t, recurrenceEventData()), limit("20260605T120000Z", "20260605T130000Z"), nil)
		if got := strings.Count(out, "BEGIN:VEVENT"); got != 2 {
			t.Fatalf("component count = %d, want master + override:\n%s", got, out)
		}
	})
	t.Run("vevent limit-ordinary drops override", func(t *testing.T) {
		out := renderTestData(t, recurrenceRenderData(t, recurrenceEventData()), limit("20260604T090000Z", "20260604T100000Z"), nil)
		if got := strings.Count(out, "BEGIN:VEVENT"); got != 1 {
			t.Fatalf("component count = %d, want master only:\n%s", got, out)
		}
		if !strings.Contains(out, "RRULE:FREQ=DAILY;COUNT=4") {
			t.Errorf("master lost its RRULE:\n%s", out)
		}
	})
	t.Run("vevent limit-outside retains master only", func(t *testing.T) {
		out := renderTestData(t, recurrenceRenderData(t, recurrenceEventData()), limit("20260610T090000Z", "20260610T100000Z"), nil)
		if got := strings.Count(out, "BEGIN:VEVENT"); got != 1 {
			t.Fatalf("component count = %d, want master only:\n%s", got, out)
		}
	})
	t.Run("thisandfuture limit-before-range drops override", func(t *testing.T) {
		out := renderTestData(t, recurrenceRenderData(t, recurrenceRangeData()), limit("20260601T090000Z", "20260601T100000Z"), nil)
		if got := strings.Count(out, "BEGIN:VEVENT"); got != 1 {
			t.Fatalf("component count = %d, want master only:\n%s", got, out)
		}
		if strings.Contains(out, "RANGE=THISANDFUTURE") {
			t.Errorf("range override retained before its range:\n%s", out)
		}
	})
	t.Run("thisandfuture limit-later-original retains override with RANGE", func(t *testing.T) {
		out := renderTestData(t, recurrenceRenderData(t, recurrenceRangeData()), limit("20260604T090000Z", "20260604T100000Z"), nil)
		if got := strings.Count(out, "BEGIN:VEVENT"); got != 2 {
			t.Fatalf("component count = %d, want master + range override:\n%s", got, out)
		}
		if !strings.Contains(out, "RECURRENCE-ID;RANGE=THISANDFUTURE:20260602T090000Z") {
			t.Errorf("range override lost its RECURRENCE-ID or RANGE parameter:\n%s", out)
		}
		if !strings.Contains(out, "RRULE:FREQ=DAILY;COUNT=4") {
			t.Errorf("master lost its RRULE:\n%s", out)
		}
	})
	t.Run("thisandfuture limit-shifted retains override", func(t *testing.T) {
		// The affected 2026-06-03 identity shifts by +75h to 2026-06-06T12:00Z.
		out := renderTestData(t, recurrenceRenderData(t, recurrenceRangeData()), limit("20260606T120000Z", "20260606T130000Z"), nil)
		if got := strings.Count(out, "BEGIN:VEVENT"); got != 2 {
			t.Fatalf("component count = %d, want master + range override:\n%s", got, out)
		}
	})
}

// TestRecurrenceMatrixUnsupportedRangeFormsRetained proves that unsupported
// complex range forms (multiple RANGE=THISANDFUTURE overrides) stay incomplete
// and retained rather than silently misexpanded: expansion returns the
// original bytes and limiting keeps every override with its RANGE parameter.
func TestRecurrenceMatrixUnsupportedRangeFormsRetained(t *testing.T) {
	data := recurrenceMatrixCalendar("VEVENT",
		[]string{
			"DTSTART:20260601T090000Z",
			"DTEND:20260601T100000Z",
			"RRULE:FREQ=DAILY;COUNT=4",
			"SUMMARY:Range master",
		},
		[]string{
			"RECURRENCE-ID;RANGE=THISANDFUTURE:20260602T090000Z",
			"DTSTART:20260605T120000Z",
			"DTEND:20260605T130000Z",
		},
		[]string{
			"RECURRENCE-ID;RANGE=THISANDFUTURE:20260603T090000Z",
			"DTSTART:20260606T120000Z",
			"DTEND:20260606T130000Z",
		})
	raw := recurrenceRenderData(t, data)
	expand := &calDataSpec{expand: testSpanPointer(testSpan("20260601T000000Z", "20260607T000000Z"))}
	if out := expand.render(raw, nil); !bytes.Equal(out, raw) {
		t.Fatalf("unsupported range expansion changed the original data:\n%s", out)
	}
	limit := &calDataSpec{limit: testSpanPointer(testSpan("20260601T090000Z", "20260601T100000Z"))}
	out := renderTestData(t, raw, limit, nil)
	if got := strings.Count(out, "BEGIN:VEVENT"); got != 3 {
		t.Fatalf("limiting dropped unsupported range overrides: %d components:\n%s", got, out)
	}
	if got := strings.Count(out, "RANGE=THISANDFUTURE"); got != 2 {
		t.Fatalf("limiting lost RANGE parameters: %d:\n%s", got, out)
	}
}

// TestRecurrenceMatrixThisAndFutureFiltering verifies that filtering tests
// affected instances at their shifted scheduled times while identities stay
// original (RFC 5545 3.8.4.4).
func TestRecurrenceMatrixThisAndFutureFiltering(t *testing.T) {
	component := func(start, end string) compFilter {
		return matrixComponentFilter(ical.CompEvent, start, end)
	}
	// Master daily 09:00-10:00 from 2026-06-01, COUNT=4; the range override
	// moves the 2026-06-02 identity to 2026-06-05T12:00Z (+3d3h) with the same
	// one-hour duration, so the 06-03 and 06-04 identities shift to 06-06 and
	// 06-07 at 12:00Z.
	runMatrixProbes(t, recurrenceRangeData(), nil, component, []matrixProbe{
		{name: "before-range", start: "20260601T090000Z", end: "20260601T100000Z", want: true},
		{name: "range-identity-original-slot", start: "20260602T090000Z", end: "20260602T100000Z", want: false},
		{name: "affected-original-slot", start: "20260603T090000Z", end: "20260603T100000Z", want: false},
		{name: "range-identity-shifted", start: "20260605T120000Z", end: "20260605T130000Z", want: true},
		{name: "affected-shifted", start: "20260606T120000Z", end: "20260606T130000Z", want: true},
		{name: "last-affected-shifted", start: "20260607T120000Z", end: "20260607T130000Z", want: true},
		{name: "after-series", start: "20260608T120000Z", end: "20260608T130000Z", want: false},
	})
}
