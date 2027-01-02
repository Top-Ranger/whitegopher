package sched

import (
	"testing"
	"time"

	"github.com/Top-Ranger/whitegopher/internal/icaltime"
)

func freeBusyTestTime(value string) time.Time {
	parsed, err := time.Parse("20060102T150405Z", value)
	if err != nil {
		panic(err)
	}
	return parsed
}

func requireBusyPeriods(t *testing.T, got, want []Period) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("periods = %v, want %v", got, want)
	}
	for i := range want {
		if !got[i].Start.Equal(want[i].Start) || !got[i].End.Equal(want[i].End) || got[i].Tentative != want[i].Tentative {
			t.Errorf("period %d = %v, want %v", i, got[i], want[i])
		}
	}
}

func TestBusyCalendarMatchesExpansionAcrossDST(t *testing.T) {
	cal := mustCal(t,
		"BEGIN:VEVENT",
		"UID:dst",
		"DTSTAMP:20260101T000000Z",
		"DTSTART;TZID=America/New_York:20260307T090000",
		"DURATION:P1D",
		"RRULE:FREQ=DAILY;COUNT=2",
		"END:VEVENT",
	)
	got := busyCalendar(cal, freeBusyTestTime("20260307T000000Z"), freeBusyTestTime("20260310T000000Z"), never, nil)
	requireBusyPeriods(t, got, []Period{
		{Start: freeBusyTestTime("20260307T140000Z"), End: freeBusyTestTime("20260308T130000Z")},
		{Start: freeBusyTestTime("20260308T130000Z"), End: freeBusyTestTime("20260309T130000Z")},
	})
}

func TestBusyCalendarFloatingAndDateFallback(t *testing.T) {
	zoneCalendar := mustCal(t,
		"BEGIN:VTIMEZONE",
		"TZID:Fallback",
		"BEGIN:STANDARD",
		"DTSTART:19700101T000000",
		"TZOFFSETFROM:+0200",
		"TZOFFSETTO:+0200",
		"END:STANDARD",
		"END:VTIMEZONE",
	)
	fallback := &icaltime.Fallback{Zone: zoneCalendar.Children[0], Source: icaltime.ZoneSourceCollection}
	floating := mustCal(t,
		"BEGIN:VEVENT",
		"UID:floating",
		"DTSTAMP:20260101T000000Z",
		"DTSTART:20260101T120000",
		"DTEND:20260101T130000",
		"RRULE:FREQ=DAILY;COUNT=1",
		"END:VEVENT",
	)
	got := busyCalendar(floating, freeBusyTestTime("20260101T103000Z"), freeBusyTestTime("20260101T113000Z"), never, fallback)
	requireBusyPeriods(t, got, []Period{{Start: freeBusyTestTime("20260101T100000Z"), End: freeBusyTestTime("20260101T110000Z")}})

	newYork := mustCal(t, "BEGIN:VTIMEZONE", "TZID:America/New_York", "END:VTIMEZONE")
	dateFallback := &icaltime.Fallback{Zone: newYork.Children[0], Source: icaltime.ZoneSourceCollection}
	date := mustCal(t,
		"BEGIN:VEVENT",
		"UID:date",
		"DTSTAMP:20260101T000000Z",
		"DTSTART;VALUE=DATE:20260308",
		"DTEND;VALUE=DATE:20260309",
		"END:VEVENT",
	)
	got = busyCalendar(date, freeBusyTestTime("20260308T000000Z"), freeBusyTestTime("20260310T000000Z"), never, dateFallback)
	requireBusyPeriods(t, got, []Period{{Start: freeBusyTestTime("20260308T050000Z"), End: freeBusyTestTime("20260309T040000Z")}})
}

func TestBusyCalendarIncompleteIsConservative(t *testing.T) {
	start := freeBusyTestTime("20260101T000000Z")
	end := freeBusyTestTime("20260102T000000Z")
	for _, test := range []struct {
		name     string
		extra    string
		wantBusy bool
	}{
		{"unknown zone", "", true},
		{"transparent", "TRANSP:TRANSPARENT\r\n", false},
		{"cancelled", "STATUS:CANCELLED\r\n", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			cal := mustCal(t,
				"BEGIN:VEVENT",
				"UID:unknown",
				"DTSTAMP:20260101T000000Z",
				"DTSTART;TZID=Custom/Unknown:20260101T120000",
				"DTEND;TZID=Custom/Unknown:20260101T130000",
				"RRULE:FREQ=DAILY;COUNT=2",
				test.extra+"END:VEVENT",
			)
			got := busyCalendar(cal, start, end, never, nil)
			if !test.wantBusy {
				requireBusyPeriods(t, got, nil)
				return
			}
			requireBusyPeriods(t, got, []Period{{Start: start, End: end}})
		})
	}
}

// TestBusyCalendarEmbeddedZone proves that free/busy evaluates an embedded
// custom zone's observances across a DST transition, computing busy periods
// from the embedded rules rather than treating the TZID as unknown.
func TestBusyCalendarEmbeddedZone(t *testing.T) {
	cal := mustCal(t,
		"BEGIN:VTIMEZONE",
		"TZID:Custom/DST",
		"BEGIN:DAYLIGHT",
		"DTSTART:20000312T020000",
		"TZOFFSETFROM:-0500",
		"TZOFFSETTO:-0400",
		"RRULE:FREQ=YEARLY;BYMONTH=3;BYDAY=2SU",
		"END:DAYLIGHT",
		"BEGIN:STANDARD",
		"DTSTART:20001105T020000",
		"TZOFFSETFROM:-0400",
		"TZOFFSETTO:-0500",
		"RRULE:FREQ=YEARLY;BYMONTH=11;BYDAY=1SU",
		"END:STANDARD",
		"END:VTIMEZONE",
		"BEGIN:VEVENT",
		"UID:embedded",
		"DTSTAMP:20260101T000000Z",
		"DTSTART;TZID=Custom/DST:20260307T090000",
		"DTEND;TZID=Custom/DST:20260307T100000",
		"RRULE:FREQ=DAILY;COUNT=3",
		"END:VEVENT",
	)
	// 2026-03-07 is standard (-0500); 03-08 and 03-09 are daylight (-0400)
	// after the 03-08 spring transition.
	got := busyCalendar(cal, freeBusyTestTime("20260307T000000Z"), freeBusyTestTime("20260310T000000Z"), never, nil)
	requireBusyPeriods(t, got, []Period{
		{Start: freeBusyTestTime("20260307T140000Z"), End: freeBusyTestTime("20260307T150000Z")},
		{Start: freeBusyTestTime("20260308T130000Z"), End: freeBusyTestTime("20260308T140000Z")},
		{Start: freeBusyTestTime("20260309T130000Z"), End: freeBusyTestTime("20260309T140000Z")},
	})
}

// TestBusyCalendarEmbeddedZoneCoverageConservative proves that an embedded
// zone whose covered interval does not include the event marks the request
// window busy (conservative fail-open), matching the other incomplete
// evaluations.
func TestBusyCalendarEmbeddedZoneCoverageConservative(t *testing.T) {
	start := freeBusyTestTime("20260101T000000Z")
	end := freeBusyTestTime("20260102T000000Z")
	cal := mustCal(t,
		"BEGIN:VTIMEZONE",
		"TZID:Custom/Late",
		"BEGIN:STANDARD",
		"DTSTART:20300101T000000",
		"TZOFFSETFROM:+0900",
		"TZOFFSETTO:+1000",
		"END:STANDARD",
		"END:VTIMEZONE",
		"BEGIN:VEVENT",
		"UID:coverage",
		"DTSTAMP:20260101T000000Z",
		"DTSTART;TZID=Custom/Late:20260101T120000",
		"DTEND;TZID=Custom/Late:20260101T130000",
		"END:VEVENT",
	)
	got := busyCalendar(cal, start, end, never, nil)
	requireBusyPeriods(t, got, []Period{{Start: start, End: end}})
}

func TestBusyCalendarUsesOverrideTransparency(t *testing.T) {
	cal := mustCal(t,
		"BEGIN:VEVENT",
		"UID:series",
		"DTSTAMP:20260101T000000Z",
		"DTSTART:20260301T090000Z",
		"DTEND:20260301T100000Z",
		"RRULE:FREQ=DAILY;COUNT=2",
		"END:VEVENT",
		"BEGIN:VEVENT",
		"UID:series",
		"DTSTAMP:20260101T000000Z",
		"RECURRENCE-ID:20260302T090000Z",
		"DTSTART:20260302T090000Z",
		"DTEND:20260302T100000Z",
		"TRANSP:TRANSPARENT",
		"END:VEVENT",
	)
	got := busyCalendar(cal, freeBusyTestTime("20260301T000000Z"), freeBusyTestTime("20260303T000000Z"), never, nil)
	requireBusyPeriods(t, got, []Period{{Start: freeBusyTestTime("20260301T090000Z"), End: freeBusyTestTime("20260301T100000Z")}})
}
