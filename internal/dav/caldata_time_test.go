package dav

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-ical"

	"github.com/Top-Ranger/whitegopher/internal/icaltime"
	"github.com/Top-Ranger/whitegopher/internal/index"
)

func testCalendar(t *testing.T, lines ...string) []byte {
	t.Helper()
	data := []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\n" + strings.Join(lines, "\r\n") + "\r\nEND:VCALENDAR\r\n")
	if _, err := index.Parse(data); err != nil {
		t.Fatal(err)
	}
	return data
}

func testSpan(start, end string) timeSpan {
	parse := func(value string) time.Time {
		parsed, err := time.Parse("20060102T150405Z", value)
		if err != nil {
			panic(err)
		}
		return parsed
	}
	return timeSpan{start: parse(start), end: parse(end)}
}

func testZone(tzid, offset string) *ical.Component {
	zone := ical.NewComponent(ical.CompTimezone)
	zone.Props[ical.PropTimezoneID] = []ical.Prop{{Name: ical.PropTimezoneID, Value: tzid}}
	observance := ical.NewComponent(ical.CompTimezoneStandard)
	observance.Props[ical.PropDateTimeStart] = []ical.Prop{{Name: ical.PropDateTimeStart, Value: "19700101T000000"}}
	observance.Props[ical.PropTimezoneOffsetFrom] = []ical.Prop{{Name: ical.PropTimezoneOffsetFrom, Value: offset}}
	observance.Props[ical.PropTimezoneOffsetTo] = []ical.Prop{{Name: ical.PropTimezoneOffsetTo, Value: offset}}
	zone.Children = []*ical.Component{observance}
	return zone
}

func renderTestData(t *testing.T, data []byte, spec *calDataSpec, fallback *icaltime.Fallback) string {
	t.Helper()
	return string(spec.render(data, fallback))
}

func TestExpandUsesResolvedNominalDurationAcrossDST(t *testing.T) {
	data := testCalendar(t,
		"BEGIN:VEVENT",
		"UID:dst",
		"DTSTAMP:20260101T000000Z",
		"DTSTART;TZID=America/New_York:20260307T090000",
		"DURATION:P1D",
		"RRULE:FREQ=DAILY;COUNT=2",
		"END:VEVENT",
	)
	spec := &calDataSpec{expand: testSpanPointer(testSpan("20260307T000000Z", "20260310T000000Z"))}
	out := renderTestData(t, data, spec, nil)
	for _, want := range []string{
		"DTSTART:20260307T140000Z",
		"DTEND:20260308T130000Z",
		"DTSTART:20260308T130000Z",
		"DTEND:20260309T130000Z",
		"RECURRENCE-ID:20260308T130000Z",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	for _, unwanted := range []string{"TZID", "VTIMEZONE", "DURATION", "RRULE"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("unexpected %q in\n%s", unwanted, out)
		}
	}
	if strings.Count(out, "BEGIN:VEVENT") != 2 {
		t.Fatalf("component count in\n%s", out)
	}
}

func testSpanPointer(span timeSpan) *timeSpan { return &span }

func TestExpandFloatingUsesQueryFallbackAndConvertsToUTC(t *testing.T) {
	data := testCalendar(t,
		"BEGIN:VEVENT",
		"UID:floating",
		"DTSTAMP:20260101T000000Z",
		"DTSTART:20260101T120000",
		"DTEND:20260101T130000",
		"RRULE:FREQ=DAILY;COUNT=1",
		"END:VEVENT",
	)
	query := &icaltime.Fallback{Zone: testZone("Query", "+0200"), Source: icaltime.ZoneSourceQuery}
	collection := &icaltime.Fallback{Zone: testZone("Collection", "+0300"), Source: icaltime.ZoneSourceCollection}
	spec := &calDataSpec{expand: testSpanPointer(testSpan("20260101T103000Z", "20260101T113000Z"))}
	// RFC 4791 9.6.5: floating values resolve through the selected fallback
	// and are emitted as UTC DATE-TIME values without zone references.
	out := renderTestData(t, data, spec, icaltime.SelectFallback(query, collection))
	for _, want := range []string{"DTSTART:20260101T100000Z", "DTEND:20260101T110000Z"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	for _, unwanted := range []string{"DTSTART:20260101T120000", "TZID", "BEGIN:VTIMEZONE", "RRULE", "RECURRENCE-ID"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("unexpected %q in\n%s", unwanted, out)
		}
	}
	// With the collection fallback the instance falls outside the window.
	out = renderTestData(t, data, spec, collection)
	if strings.Contains(out, "BEGIN:VEVENT") {
		t.Fatalf("collection fallback unexpectedly matched:\n%s", out)
	}
}

func TestExpandIncompleteReturnsOriginalData(t *testing.T) {
	data := testCalendar(t,
		"BEGIN:VEVENT",
		"UID:unknown",
		"DTSTAMP:20260101T000000Z",
		"DTSTART;TZID=Custom/Unknown:20260101T120000",
		"DTEND;TZID=Custom/Unknown:20260101T130000",
		"RRULE:FREQ=DAILY;COUNT=2",
		"DESCRIPTION:keep me",
		"END:VEVENT",
	)
	spec := &calDataSpec{
		expand: testSpanPointer(testSpan("20260101T000000Z", "20260103T000000Z")),
		comp:   &compSpec{name: ical.CompCalendar, allProp: true, props: map[string]bool{}, novalue: map[string]bool{}},
	}
	if out := spec.render(data, nil); !bytes.Equal(out, data) {
		t.Fatalf("incomplete expansion changed original data:\n%s", out)
	}
}

func TestLimitRecurrencesAcceptsOriginalOrCurrentOverlap(t *testing.T) {
	data := testCalendar(t,
		"BEGIN:VEVENT",
		"UID:series",
		"DTSTAMP:20260101T000000Z",
		"DTSTART:20260301T090000Z",
		"DTEND:20260301T100000Z",
		"RRULE:FREQ=DAILY;COUNT=4",
		"END:VEVENT",
		"BEGIN:VEVENT",
		"UID:series",
		"DTSTAMP:20260101T000000Z",
		"RECURRENCE-ID:20260302T090000Z",
		"DTSTART:20260305T120000Z",
		"DTEND:20260305T130000Z",
		"END:VEVENT",
	)
	for _, test := range []struct {
		name         string
		span         timeSpan
		wantOverride bool
	}{
		{"original", testSpan("20260302T090000Z", "20260302T100000Z"), true},
		{"current", testSpan("20260305T120000Z", "20260305T130000Z"), true},
		{"ordinary", testSpan("20260303T090000Z", "20260303T100000Z"), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			out := renderTestData(t, data, &calDataSpec{limit: testSpanPointer(test.span)}, nil)
			if got := strings.Contains(out, "RECURRENCE-ID"); got != test.wantOverride {
				t.Fatalf("override presence = %t, expected %t:\n%s", got, test.wantOverride, out)
			}
			if !strings.Contains(out, "RRULE:FREQ=DAILY;COUNT=4") {
				t.Fatalf("master was not preserved:\n%s", out)
			}
		})
	}
}

func TestFreeBusyPeriodFilteringAndLimitingUseEvaluator(t *testing.T) {
	data := testCalendar(t,
		"BEGIN:VFREEBUSY",
		"UID:freebusy",
		"DTSTAMP:20260101T000000Z",
		"FREEBUSY;TZID=America/New_York:20260307T090000/P1D,20260301T090000/20260301T100000",
		"END:VFREEBUSY",
	)
	parsed, err := index.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	evaluator, err := icaltime.NewEvaluator(parsed, nil)
	if err != nil {
		t.Fatal(err)
	}
	component := parsed.Children[0]
	start := testSpan("20260308T120000Z", "20260308T140000Z")
	if !overlapsObserved(component, start.start, start.end, evaluator, nil) {
		t.Fatal("DST-spanning FREEBUSY period did not match")
	}
	out := renderTestData(t, data, &calDataSpec{limitFreeBusy: testSpanPointer(start)}, nil)
	if !strings.Contains(out, "20260307T090000/P1D") || strings.Contains(out, "20260301T090000") {
		t.Fatalf("FREEBUSY limiting used the wrong instants:\n%s", out)
	}

	unknown := testCalendar(t,
		"BEGIN:VFREEBUSY",
		"UID:unknown",
		"DTSTAMP:20260101T000000Z",
		"FREEBUSY;TZID=Custom/Unknown:20260307T090000/P1D",
		"END:VFREEBUSY",
	)
	parsed, err = index.Parse(unknown)
	if err != nil {
		t.Fatal(err)
	}
	evaluator, err = icaltime.NewEvaluator(parsed, nil)
	if err != nil {
		t.Fatal(err)
	}
	stats := &filterStats{}
	if !overlapsObserved(parsed.Children[0], start.start, start.end, evaluator, stats) || stats.unknownZones != 1 {
		t.Fatalf("unknown-zone FREEBUSY did not fail open: stats %+v", stats)
	}
	out = renderTestData(t, unknown, &calDataSpec{limitFreeBusy: testSpanPointer(start)}, nil)
	if !strings.Contains(out, "FREEBUSY;TZID=Custom/Unknown:20260307T090000/P1D") {
		t.Fatalf("unknown-zone period was dropped:\n%s", out)
	}
}

func TestExpandDropsZoneAndConvertsEveryComponent(t *testing.T) {
	zone := "BEGIN:VTIMEZONE\r\nTZID:Custom/Fixed\r\nBEGIN:STANDARD\r\nDTSTART:19700101T000000\r\nTZOFFSETFROM:+0200\r\nTZOFFSETTO:+0200\r\nEND:STANDARD\r\nEND:VTIMEZONE"
	data := testCalendar(t,
		zone,
		"BEGIN:VEVENT",
		"UID:recurring",
		"DTSTAMP:20260101T000000Z",
		"DTSTART;TZID=Custom/Fixed:20260101T120000",
		"DTEND;TZID=Custom/Fixed:20260101T130000",
		"RRULE:FREQ=DAILY;COUNT=1",
		"END:VEVENT",
		"BEGIN:VEVENT",
		"UID:original",
		"DTSTAMP:20260101T000000Z",
		"DTSTART;TZID=Custom/Fixed:20260102T120000",
		"DTEND;TZID=Custom/Fixed:20260102T130000",
		"END:VEVENT",
		"BEGIN:VEVENT",
		"UID:outside",
		"DTSTAMP:20260101T000000Z",
		"DTSTART;TZID=Custom/Fixed:20260105T120000",
		"DTEND;TZID=Custom/Fixed:20260105T130000",
		"END:VEVENT",
	)
	out := renderTestData(t, data, &calDataSpec{expand: testSpanPointer(testSpan("20260101T000000Z", "20260103T000000Z"))}, nil)
	// RFC 4791 9.6.5: no VTIMEZONE components or TZID references remain, and
	// every returned component carries UTC values.
	for _, unwanted := range []string{"BEGIN:VTIMEZONE", "TZID"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("unexpected %q in\n%s", unwanted, out)
		}
	}
	for _, want := range []string{
		"DTSTART:20260101T100000Z",
		"DTSTART:20260102T100000Z",
		"DTEND:20260102T110000Z",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	// The non-recurring component outside the expand window is not returned.
	if strings.Contains(out, "UID:outside") {
		t.Errorf("component outside the expand window was returned:\n%s", out)
	}
}

// calDataTestDSTZone returns the lines of an embedded US-style DST zone.
func calDataTestDSTZone(tzid string) []string {
	return []string{
		"BEGIN:VTIMEZONE",
		"TZID:" + tzid,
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
	}
}

// TestExpandEmbeddedZone proves that expansion evaluates an embedded custom
// zone's observances and converts the resulting local times to UTC across a
// DST transition.
func TestExpandEmbeddedZone(t *testing.T) {
	lines := append(calDataTestDSTZone("Custom/DST"),
		"BEGIN:VEVENT",
		"UID:embedded",
		"DTSTAMP:20260101T000000Z",
		"DTSTART;TZID=Custom/DST:20260307T090000",
		"DTEND;TZID=Custom/DST:20260307T100000",
		"RRULE:FREQ=DAILY;COUNT=3",
		"END:VEVENT",
	)
	data := testCalendar(t, lines...)
	spec := &calDataSpec{expand: testSpanPointer(testSpan("20260307T000000Z", "20260310T000000Z"))}
	out := renderTestData(t, data, spec, nil)
	// 03-07 is standard (-0500); 03-08 and 03-09 are daylight (-0400).
	for _, want := range []string{
		"DTSTART:20260307T140000Z",
		"DTEND:20260307T150000Z",
		"DTSTART:20260308T130000Z",
		"DTEND:20260308T140000Z",
		"DTSTART:20260309T130000Z",
		"DTEND:20260309T140000Z",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	for _, unwanted := range []string{"TZID", "VTIMEZONE", "RRULE"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("unexpected %q in\n%s", unwanted, out)
		}
	}
	if strings.Count(out, "BEGIN:VEVENT") != 3 {
		t.Fatalf("component count in\n%s", out)
	}
}

// TestExpandEmbeddedZoneCoverageReturnsOriginal proves that an embedded zone
// outside its covered interval makes expansion incomplete, returning the
// original object bytes rather than synthesized partial output.
func TestExpandEmbeddedZoneCoverageReturnsOriginal(t *testing.T) {
	data := testCalendar(t,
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
		"RRULE:FREQ=DAILY;COUNT=2",
		"DESCRIPTION:keep me",
		"END:VEVENT",
	)
	spec := &calDataSpec{expand: testSpanPointer(testSpan("20260101T000000Z", "20260103T000000Z"))}
	if out := spec.render(data, nil); !bytes.Equal(out, data) {
		t.Fatalf("zone-coverage expansion changed original data:\n%s", out)
	}
}

// TestLimitRecurrencesEmbeddedZone proves that recurrence limiting evaluates
// an embedded custom zone when deciding whether an override's current or
// original scheduled time overlaps the window. The master is always preserved
// in its original form; only overrides are filtered.
func TestLimitRecurrencesEmbeddedZone(t *testing.T) {
	lines := append(calDataTestDSTZone("Custom/DST"),
		"BEGIN:VEVENT",
		"UID:embedded",
		"DTSTAMP:20260101T000000Z",
		"DTSTART;TZID=Custom/DST:20260307T090000",
		"DTEND;TZID=Custom/DST:20260307T100000",
		"RRULE:FREQ=DAILY;COUNT=3",
		"END:VEVENT",
		"BEGIN:VEVENT",
		"UID:embedded",
		"DTSTAMP:20260101T000000Z",
		"RECURRENCE-ID;TZID=Custom/DST:20260308T090000",
		"DTSTART;TZID=Custom/DST:20260310T150000",
		"DTEND;TZID=Custom/DST:20260310T160000",
		"END:VEVENT",
	)
	data := testCalendar(t, lines...)
	// The override's original time is 03-08 09:00 local (daylight -0400) =
	// 13:00 UTC; its moved current time is 03-10 15:00 local = 19:00 UTC.
	for _, test := range []struct {
		name         string
		span         timeSpan
		wantOverride bool
	}{
		{"original", testSpan("20260308T130000Z", "20260308T140000Z"), true},
		{"current", testSpan("20260310T190000Z", "20260310T200000Z"), true},
		{"ordinary", testSpan("20260309T130000Z", "20260309T140000Z"), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			out := renderTestData(t, data, &calDataSpec{limit: testSpanPointer(test.span)}, nil)
			if got := strings.Contains(out, "RECURRENCE-ID"); got != test.wantOverride {
				t.Fatalf("override presence = %t, expected %t:\n%s", got, test.wantOverride, out)
			}
			if !strings.Contains(out, "RRULE:FREQ=DAILY;COUNT=3") || !strings.Contains(out, "TZID=Custom/DST") {
				t.Fatalf("limiting did not preserve the original embedded-zone master:\n%s", out)
			}
		})
	}
}
