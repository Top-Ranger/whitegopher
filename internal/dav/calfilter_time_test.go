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
	} {
		t.Run(test.name, func(t *testing.T) {
			data := filterTestCalendar(test.event)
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
