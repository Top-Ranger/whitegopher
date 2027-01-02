package icaltime

import (
	"strings"
	"testing"

	"github.com/emersion/go-ical"
)

func timezoneDocument(components ...string) string {
	return "BEGIN:VCALENDAR\r\nVERSION:2.0\r\n" + strings.Join(components, "\r\n") + "\r\nEND:VCALENDAR\r\n"
}

func TestParseTimezone(t *testing.T) {
	zone := "BEGIN:VTIMEZONE\r\nTZID:Europe/Berlin\r\nEND:VTIMEZONE"
	parsed, err := ParseTimezone([]byte("\xef\xbb\xbf" + timezoneDocument(zone)))
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Name != ical.CompTimezone {
		t.Fatalf("component = %s, expected VTIMEZONE", parsed.Name)
	}
	if tzid, _ := parsed.Props.Text(ical.PropTimezoneID); tzid != "Europe/Berlin" {
		t.Fatalf("TZID = %q", tzid)
	}
}

func TestParseTimezoneRejectsInvalidDocuments(t *testing.T) {
	zone := "BEGIN:VTIMEZONE\r\nTZID:Europe/Berlin\r\nEND:VTIMEZONE"
	event := "BEGIN:VEVENT\r\nUID:event\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260101T120000Z\r\nEND:VEVENT"
	tests := []struct {
		name string
		data string
	}{
		{"malformed", "not a calendar"},
		{"wrong version", strings.Replace(timezoneDocument(zone), "VERSION:2.0", "VERSION:1.0", 1)},
		{"missing zone", timezoneDocument()},
		{"duplicate zone", timezoneDocument(zone, zone)},
		{"other component", timezoneDocument(zone, event)},
		{"missing TZID", timezoneDocument("BEGIN:VTIMEZONE\r\nEND:VTIMEZONE")},
		{"empty TZID", timezoneDocument("BEGIN:VTIMEZONE\r\nTZID: \r\nEND:VTIMEZONE")},
		{"duplicate TZID", timezoneDocument("BEGIN:VTIMEZONE\r\nTZID:One\r\nTZID:Two\r\nEND:VTIMEZONE")},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := ParseTimezone([]byte(test.data)); StatusOf(err) != StatusInvalidValue {
				t.Fatalf("status = %s, expected invalid-value (error %v)", StatusOf(err), err)
			}
		})
	}
}
