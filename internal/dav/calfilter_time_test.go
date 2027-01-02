package dav

import (
	"strings"
	"testing"

	"github.com/emersion/go-ical"

	"github.com/Top-Ranger/whitegopher/internal/icaltime"
	"github.com/Top-Ranger/whitegopher/internal/index"
)

func filterTestCalendar(components ...string) string {
	return "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\n" + strings.Join(components, "") + "END:VCALENDAR\r\n"
}

func filterTestEvent(start, end, extra string) string {
	data := "BEGIN:VEVENT\r\nUID:filter\r\nDTSTAMP:20260101T000000Z\r\nDTSTART" + start + "\r\n"
	if end != "" {
		data += "DTEND" + end + "\r\n"
	}
	return data + extra + "END:VEVENT\r\n"
}

func filterTestZone(tzid, offset string) string {
	return "BEGIN:VTIMEZONE\r\nTZID:" + tzid + "\r\nBEGIN:STANDARD\r\nDTSTART:19700101T000000\r\nTZOFFSETFROM:" + offset + "\r\nTZOFFSETTO:" + offset + "\r\nEND:STANDARD\r\nEND:VTIMEZONE\r\n"
}

// filterTestObservanceZone builds a single-observance embedded zone with a
// controllable onset and distinct from/to offsets.
func filterTestObservanceZone(tzid, kind, dtstart, from, to string) string {
	return "BEGIN:VTIMEZONE\r\nTZID:" + tzid + "\r\nBEGIN:" + kind + "\r\nDTSTART:" + dtstart +
		"\r\nTZOFFSETFROM:" + from + "\r\nTZOFFSETTO:" + to + "\r\nEND:" + kind + "\r\nEND:VTIMEZONE\r\n"
}

// filterTestDSTZone builds an embedded US-style DST zone: daylight from the
// second Sunday of March (-0500 -> -0400), standard from the first Sunday of
// November (-0400 -> -0500), both open-ended yearly rules.
func filterTestDSTZone(tzid string) string {
	return "BEGIN:VTIMEZONE\r\nTZID:" + tzid + "\r\n" +
		"BEGIN:DAYLIGHT\r\nDTSTART:20000312T020000\r\nTZOFFSETFROM:-0500\r\nTZOFFSETTO:-0400\r\nRRULE:FREQ=YEARLY;BYMONTH=3;BYDAY=2SU\r\nEND:DAYLIGHT\r\n" +
		"BEGIN:STANDARD\r\nDTSTART:20001105T020000\r\nTZOFFSETFROM:-0400\r\nTZOFFSETTO:-0500\r\nRRULE:FREQ=YEARLY;BYMONTH=11;BYDAY=1SU\r\nEND:STANDARD\r\n" +
		"END:VTIMEZONE\r\n"
}

func filterTestFallback(t *testing.T, data string) *icaltime.Fallback {
	t.Helper()
	calendar, err := index.Parse([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if len(calendar.Children) != 1 {
		t.Fatalf("fallback has %d components", len(calendar.Children))
	}
	return &icaltime.Fallback{Zone: calendar.Children[0], Source: icaltime.ZoneSourceQuery}
}

func filterTestRange(start, end string) compFilter {
	return compFilter{
		Name: ical.CompCalendar,
		CompFilters: []compFilter{{
			Name:      ical.CompEvent,
			TimeRange: &timeRange{Start: start, End: end},
		}},
	}
}

func matchFilterTestCalendar(t *testing.T, data string, fallback *icaltime.Fallback, filter compFilter) bool {
	t.Helper()
	calendar, err := index.Parse([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	evaluator, err := icaltime.NewEvaluator(calendar, fallback)
	if err != nil {
		t.Fatal(err)
	}
	return matchComp(calendar.Component, filter, evaluator)
}

func matchFilterTestRange(t *testing.T, data string, fallback *icaltime.Fallback, start, end string) bool {
	t.Helper()
	return matchFilterTestCalendar(t, data, fallback, filterTestRange(start, end))
}

func TestCalendarFilterResolvesTimeForms(t *testing.T) {
	queryPlusTwo := contextTimezone("Query", "+0200")
	for _, test := range []struct {
		name       string
		components []string
		fallback   string
		start      string
		end        string
		want       bool
	}{
		{
			name:       "floating UTC",
			components: []string{filterTestEvent(":20260701T120000", ":20260701T130000", "")},
			start:      "20260701T120000Z",
			end:        "20260701T130000Z",
			want:       true,
		},
		{
			name:       "floating UTC end exclusive",
			components: []string{filterTestEvent(":20260701T120000", ":20260701T130000", "")},
			start:      "20260701T110000Z",
			end:        "20260701T120000Z",
			want:       false,
		},
		{
			name:       "floating query fixed offset",
			components: []string{filterTestEvent(":20260701T120000", ":20260701T130000", "")},
			fallback:   queryPlusTwo,
			start:      "20260701T100000Z",
			end:        "20260701T110000Z",
			want:       true,
		},
		{
			name:       "floating query fixed offset rejects UTC reading",
			components: []string{filterTestEvent(":20260701T120000", ":20260701T130000", "")},
			fallback:   queryPlusTwo,
			start:      "20260701T120000Z",
			end:        "20260701T130000Z",
			want:       false,
		},
		{
			name:       "explicit UTC ignores fallback",
			components: []string{filterTestEvent(":20260701T120000Z", ":20260701T130000Z", "")},
			fallback:   queryPlusTwo,
			start:      "20260701T120000Z",
			end:        "20260701T130000Z",
			want:       true,
		},
		{
			name:       "IANA ignores fallback",
			components: []string{filterTestEvent(";TZID=America/New_York:20260701T120000", ";TZID=America/New_York:20260701T130000", "")},
			fallback:   queryPlusTwo,
			start:      "20260701T160000Z",
			end:        "20260701T170000Z",
			want:       true,
		},
		{
			name:       "Windows alias ignores fallback",
			components: []string{filterTestEvent(";TZID=Eastern Standard Time:20260701T120000", ";TZID=Eastern Standard Time:20260701T130000", "")},
			fallback:   queryPlusTwo,
			start:      "20260701T160000Z",
			end:        "20260701T170000Z",
			want:       true,
		},
		{
			name: "embedded fixed offset",
			components: []string{
				filterTestZone("Custom/Fixed", "+0530"),
				filterTestEvent(";TZID=Custom/Fixed:20260701T120000", ";TZID=Custom/Fixed:20260701T130000", ""),
			},
			start: "20260701T063000Z",
			end:   "20260701T073000Z",
			want:  true,
		},
		{
			name: "embedded fixed offset wins over IANA name",
			components: []string{
				filterTestZone("America/New_York", "+0200"),
				filterTestEvent(";TZID=America/New_York:20260701T120000", ";TZID=America/New_York:20260701T130000", ""),
			},
			start: "20260701T100000Z",
			end:   "20260701T110000Z",
			want:  true,
		},
		{
			name:       "DATE UTC",
			components: []string{filterTestEvent(";VALUE=DATE:20260701", ";VALUE=DATE:20260702", "")},
			start:      "20260701T000000Z",
			end:        "20260702T000000Z",
			want:       true,
		},
		{
			name:       "DATE query zone overlap",
			components: []string{filterTestEvent(";VALUE=DATE:20260701", ";VALUE=DATE:20260702", "")},
			fallback:   queryPlusTwo,
			start:      "20260701T000000Z",
			end:        "20260701T020000Z",
			want:       true,
		},
		{
			name:       "DATE query zone end exclusive",
			components: []string{filterTestEvent(";VALUE=DATE:20260701", ";VALUE=DATE:20260702", "")},
			fallback:   queryPlusTwo,
			start:      "20260701T220000Z",
			end:        "20260701T230000Z",
			want:       false,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var fallback *icaltime.Fallback
			if test.fallback != "" {
				fallback = filterTestFallback(t, test.fallback)
			}
			data := filterTestCalendar(test.components...)
			if got := matchFilterTestRange(t, data, fallback, test.start, test.end); got != test.want {
				t.Fatalf("match = %v, want %v", got, test.want)
			}
		})
	}
}

func TestCalendarFilterRecurrence(t *testing.T) {
	t.Run("IANA DST", func(t *testing.T) {
		data := filterTestCalendar(filterTestEvent(
			";TZID=America/New_York:20260307T090000",
			";TZID=America/New_York:20260307T100000",
			"RRULE:FREQ=DAILY;COUNT=3\r\n",
		))
		if !matchFilterTestRange(t, data, nil, "20260308T130000Z", "20260308T140000Z") {
			t.Fatal("DST-adjusted occurrence did not match")
		}
		if matchFilterTestRange(t, data, nil, "20260308T140000Z", "20260308T150000Z") {
			t.Fatal("fixed-UTC occurrence matched")
		}
	})
	t.Run("floating query IANA DST", func(t *testing.T) {
		data := filterTestCalendar(filterTestEvent(":20260307T090000", ":20260307T100000", "RRULE:FREQ=DAILY;COUNT=3\r\n"))
		fallback := filterTestFallback(t, contextZoneOnly("America/New_York"))
		if !matchFilterTestRange(t, data, fallback, "20260308T130000Z", "20260308T140000Z") {
			t.Fatal("floating DST-adjusted occurrence did not match")
		}
		if matchFilterTestRange(t, data, fallback, "20260308T140000Z", "20260308T150000Z") {
			t.Fatal("floating fixed-UTC occurrence matched")
		}
	})
	t.Run("Windows alias DST", func(t *testing.T) {
		data := filterTestCalendar(filterTestEvent(
			";TZID=W. Europe Standard Time:20260328T090000",
			";TZID=W. Europe Standard Time:20260328T100000",
			"RRULE:FREQ=DAILY;COUNT=3\r\n",
		))
		if !matchFilterTestRange(t, data, nil, "20260329T070000Z", "20260329T080000Z") {
			t.Fatal("Windows-alias DST occurrence did not match")
		}
		if matchFilterTestRange(t, data, nil, "20260329T080000Z", "20260329T090000Z") {
			t.Fatal("Windows-alias fixed-UTC occurrence matched")
		}
	})
}

func TestCalendarFilterRecurrenceOverrides(t *testing.T) {
	master := filterTestEvent(":20260301T090000Z", ":20260301T100000Z", "RRULE:FREQ=DAILY;COUNT=3\r\nSUMMARY:Master\r\n")
	moved := filterTestEvent(":20260302T150000Z", ":20260302T160000Z", "RECURRENCE-ID:20260302T090000Z\r\nSUMMARY:Override\r\n")
	data := filterTestCalendar(master, moved)
	if matchFilterTestRange(t, data, nil, "20260302T090000Z", "20260302T100000Z") {
		t.Fatal("moved override matched its original time")
	}
	if !matchFilterTestRange(t, data, nil, "20260302T150000Z", "20260302T160000Z") {
		t.Fatal("moved override did not match its new time")
	}
	if !matchFilterTestRange(t, data, nil, "20260301T090000Z", "20260301T100000Z") {
		t.Fatal("unaffected master occurrence did not match")
	}

	overrideOnly := filterTestRange("20260302T150000Z", "20260302T160000Z")
	overrideOnly.CompFilters[0].PropFilters = []propFilter{{
		Name:      ical.PropSummary,
		TextMatch: &textMatch{Text: "Override"},
	}}
	if !matchFilterTestCalendar(t, data, nil, overrideOnly) {
		t.Fatal("override property filter did not match its own instance")
	}
	masterOnly := filterTestRange("20260302T150000Z", "20260302T160000Z")
	masterOnly.CompFilters[0].PropFilters = []propFilter{{
		Name:      ical.PropSummary,
		TextMatch: &textMatch{Text: "Master"},
	}}
	if matchFilterTestCalendar(t, data, nil, masterOnly) {
		t.Fatal("master property filter matched an override instance")
	}
}

func TestCalendarFilterCancelledOverride(t *testing.T) {
	master := filterTestEvent(":20260301T090000Z", ":20260301T100000Z", "RRULE:FREQ=DAILY;COUNT=3\r\n")
	cancelled := filterTestEvent(":20260302T090000Z", ":20260302T100000Z", "RECURRENCE-ID:20260302T090000Z\r\nSTATUS:CANCELLED\r\n")
	data := filterTestCalendar(master, cancelled)
	if matchFilterTestRange(t, data, nil, "20260302T090000Z", "20260302T100000Z") {
		t.Fatal("cancelled override matched")
	}
	if !matchFilterTestRange(t, data, nil, "20260303T090000Z", "20260303T100000Z") {
		t.Fatal("occurrence after cancelled override did not match")
	}
}

func TestCalendarFilterFailsOpen(t *testing.T) {
	for _, test := range []struct {
		name  string
		zone  string
		event string
	}{
		{
			name:  "unknown zone",
			event: filterTestEvent(";TZID=Custom/Unknown:20260701T120000", ";TZID=Custom/Unknown:20260701T130000", ""),
		},
		{
			name:  "unsupported recurrence",
			event: filterTestEvent(":20260701T120000Z", ":20260701T130000Z", "RDATE;VALUE=PERIOD:20260702T120000Z/20260702T130000Z\r\n"),
		},
		{
			name:  "limit exceeded",
			event: filterTestEvent(":20260101T000000Z", ":20260101T010000Z", "RRULE:FREQ=DAILY;COUNT=10001\r\n"),
		},
		{
			name:  "zone coverage",
			zone:  filterTestObservanceZone("Custom/Late", "STANDARD", "20300101T000000", "+0900", "+1000"),
			event: filterTestEvent(";TZID=Custom/Late:20260701T120000", ";TZID=Custom/Late:20260701T130000", ""),
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			data := filterTestCalendar(test.zone + test.event)
			if !matchFilterTestRange(t, data, nil, "20270101T000000Z", "20270102T000000Z") {
				t.Fatal("incomplete evaluation did not fail open")
			}
		})
	}
	data := filterTestCalendar(filterTestEvent(":20260701T120000Z", ":20260701T130000Z", ""))
	if matchFilterTestRange(t, data, nil, "20270101T000000Z", "20270102T000000Z") {
		t.Fatal("complete non-matching evaluation failed open")
	}
}

func TestCalendarFilterPropertyTimeRange(t *testing.T) {
	fallback := filterTestFallback(t, contextTimezone("Query", "+0200"))
	for _, test := range []struct {
		name  string
		start string
		end   string
		want  bool
	}{
		{name: "floating uses fallback", start: "20260701T100000Z", end: "20260701T110000Z", want: true},
		{name: "floating rejects UTC reading", start: "20260701T120000Z", end: "20260701T130000Z", want: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			data := filterTestCalendar(filterTestEvent(":20260701T120000", ":20260701T130000", ""))
			calendar, err := index.Parse([]byte(data))
			if err != nil {
				t.Fatal(err)
			}
			evaluator, err := icaltime.NewEvaluator(calendar, fallback)
			if err != nil {
				t.Fatal(err)
			}
			filter := propFilter{Name: ical.PropDateTimeStart, TimeRange: &timeRange{Start: test.start, End: test.end}}
			if got := matchProp(calendar.Children[0], filter, evaluator); got != test.want {
				t.Fatalf("match = %v, want %v", got, test.want)
			}
		})
	}

	data := filterTestCalendar(filterTestEvent(";TZID=Custom/Unknown:20260701T120000", ";TZID=Custom/Unknown:20260701T130000", ""))
	calendar, err := index.Parse([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	evaluator, err := icaltime.NewEvaluator(calendar, nil)
	if err != nil {
		t.Fatal(err)
	}
	filter := propFilter{Name: ical.PropDateTimeStart, TimeRange: &timeRange{Start: "20270101T000000Z", End: "20270102T000000Z"}}
	if !matchProp(calendar.Children[0], filter, evaluator) {
		t.Fatal("unknown property zone did not fail open")
	}
}

// TestCalendarFilterEmbeddedZoneEvaluated proves that filtering evaluates an
// embedded custom zone's observances rather than treating the TZID as unknown
// (which would fail open and match every window) or as UTC. The event starts
// 2026-07-01 12:00 in a custom DST zone whose July offset is -0400, i.e.
// 16:00 UTC.
func TestCalendarFilterEmbeddedZoneEvaluated(t *testing.T) {
	data := filterTestCalendar(
		filterTestDSTZone("Custom/DST"),
		filterTestEvent(";TZID=Custom/DST:20260701T120000", ";TZID=Custom/DST:20260701T130000", ""),
	)
	// 16:00-17:00 UTC contains the event; 11:00-13:00 UTC does not. An
	// unknown zone would fail open and match both; a UTC reading would match
	// only the second.
	if !matchFilterTestRange(t, data, nil, "20260701T150000Z", "20260701T170000Z") {
		t.Fatal("embedded-zone event did not match its resolved UTC window")
	}
	if matchFilterTestRange(t, data, nil, "20260701T110000Z", "20260701T130000Z") {
		t.Fatal("embedded-zone event matched a window that only a UTC/unknown reading would match")
	}
	// Winter offset is -0500: 2026-01-15 12:00 local = 17:00 UTC.
	winter := filterTestCalendar(
		filterTestDSTZone("Custom/DST"),
		filterTestEvent(";TZID=Custom/DST:20260115T120000", ";TZID=Custom/DST:20260115T130000", ""),
	)
	if !matchFilterTestRange(t, winter, nil, "20260115T160000Z", "20260115T180000Z") {
		t.Fatal("embedded-zone winter event did not match its resolved UTC window")
	}
	if matchFilterTestRange(t, winter, nil, "20260115T150000Z", "20260115T160000Z") {
		t.Fatal("embedded-zone winter event matched the daylight-offset window")
	}
}

// TestCalendarFilterEmbeddedZonePrecedesIANA proves that an embedded
// definition wins over an IANA name. The zone is named America/New_York but
// its embedded observances specify +0900/+1000, deliberately diverging from
// the vendored IANA rules (-0500/-0400).
func TestCalendarFilterEmbeddedZonePrecedesIANA(t *testing.T) {
	zone := "BEGIN:VTIMEZONE\r\nTZID:America/New_York\r\n" +
		"BEGIN:STANDARD\r\nDTSTART:20260101T000000\r\nTZOFFSETFROM:+0900\r\nTZOFFSETTO:+0900\r\nEND:STANDARD\r\n" +
		"BEGIN:DAYLIGHT\r\nDTSTART:20260401T000000\r\nTZOFFSETFROM:+0900\r\nTZOFFSETTO:+1000\r\nEND:DAYLIGHT\r\n" +
		"END:VTIMEZONE\r\n"
	data := filterTestCalendar(
		zone,
		filterTestEvent(";TZID=America/New_York:20260701T120000", ";TZID=America/New_York:20260701T130000", ""),
	)
	// Embedded July offset +1000: 12:00 local = 02:00 UTC. The IANA
	// approximation would give 16:00 UTC.
	if !matchFilterTestRange(t, data, nil, "20260701T010000Z", "20260701T030000Z") {
		t.Fatal("embedded definition did not take precedence over the IANA name")
	}
	if matchFilterTestRange(t, data, nil, "20260701T150000Z", "20260701T170000Z") {
		t.Fatal("IANA approximation was used despite the embedded definition")
	}
}

// TestCalendarFilterPropertyZoneCoverageFailsOpen proves that a property
// time-range filter fails open when the embedded zone does not cover the
// value's instant (lookup before the first onset). This is the property-level
// path; the component-level path already fails open for any incomplete result.
func TestCalendarFilterPropertyZoneCoverageFailsOpen(t *testing.T) {
	data := filterTestCalendar(
		filterTestObservanceZone("Custom/Late", "STANDARD", "20300101T000000", "+0900", "+1000"),
		filterTestEvent(";TZID=Custom/Late:20260701T120000", ";TZID=Custom/Late:20260701T130000", ""),
	)
	calendar, err := index.Parse([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	evaluator, err := icaltime.NewEvaluator(calendar, nil)
	if err != nil {
		t.Fatal(err)
	}
	var event *ical.Component
	for _, child := range calendar.Children {
		if child.Name == ical.CompEvent {
			event = child
			break
		}
	}
	if event == nil {
		t.Fatal("no VEVENT in test calendar")
	}
	// Sanity: the value genuinely lies before the zone's first onset.
	if _, err := evaluator.DateTime(event.Props.Get(ical.PropDateTimeStart)); icaltime.StatusOf(err) != icaltime.StatusZoneCoverage {
		t.Fatalf("DateTime status = %s, want zone-coverage (error %v)", icaltime.StatusOf(err), err)
	}
	// A property time-range that cannot be evaluated must fail open (match),
	// not silently drop the event.
	filter := propFilter{Name: ical.PropDateTimeStart, TimeRange: &timeRange{Start: "20270101T000000Z", End: "20270102T000000Z"}}
	if !matchProp(event, filter, evaluator) {
		t.Fatal("zone-coverage property evaluation did not fail open")
	}
	// The failure is recorded under the fixed zone-coverage label, not error.
	stats := &filterStats{}
	matchPropObserved(event, filter, evaluator, stats)
	if stats.incomplete[string(icaltime.StatusZoneCoverage)] != 1 {
		t.Fatalf("incomplete metrics = %v, want one zone-coverage", stats.incomplete)
	}
	if stats.incomplete[string(icaltime.StatusError)] != 0 {
		t.Fatalf("zone-coverage was misrecorded as error: %v", stats.incomplete)
	}
}
