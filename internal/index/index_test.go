package index

import (
	"strings"
	"testing"
	"time"
)

func ev(extra string) []byte {
	return []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VEVENT\r\nUID:u\r\nDTSTAMP:20260101T000000Z\r\n" +
		"DTSTART:20260301T100000Z\r\nDTEND:20260301T110000Z\r\n" + extra + "END:VEVENT\r\nEND:VCALENDAR\r\n")
}

func TestOccurrenceBounds(t *testing.T) {
	start := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		name, extra string
		last        time.Time // zero = unbounded
	}{
		{"single", "", start.Add(time.Hour)},
		{"count", "RRULE:FREQ=DAILY;COUNT=3\r\n", start.AddDate(0, 0, 2).Add(time.Hour)},
		{"until", "RRULE:FREQ=DAILY;UNTIL=20260310T100000Z\r\n", time.Date(2026, 3, 10, 11, 0, 0, 0, time.UTC)},
		{"forever", "RRULE:FREQ=WEEKLY\r\n", time.Time{}},
	}
	for _, c := range cases {
		p, bad := Calendar(ev(c.extra), []string{"VEVENT"})
		if bad != "" {
			t.Fatalf("%s: %s", c.name, bad)
		}
		if p.First.Int64 != start.Unix() {
			t.Errorf("%s: first %d", c.name, p.First.Int64)
		}
		if c.last.IsZero() == p.Last.Valid || (p.Last.Valid && p.Last.Int64 != c.last.Unix()) {
			t.Errorf("%s: last %+v, want %v", c.name, p.Last, c.last)
		}
	}
	if _, bad := Calendar([]byte(strings.Replace(string(ev("")), "VERSION:2.0", "VERSION:1.0", 1)), []string{"VEVENT"}); bad == "" {
		t.Error("bad version accepted")
	}
}

func TestCalendarXComponentIdentity(t *testing.T) {
	// RFC 4791 5.3.3: an X- component as the sole component is accepted
	// without a UID; the object is stored unindexed under the X- name.
	sole := []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:X-CALDAVTEST-EXT-COMPONENT\r\nX-PROP:value\r\nEND:X-CALDAVTEST-EXT-COMPONENT\r\nEND:VCALENDAR\r\n")
	p, bad := Calendar(sole, []string{"VEVENT", "VTODO"})
	if bad != "" {
		t.Fatalf("x-component sole rejected: %s", bad)
	}
	if p.Component != "X-CALDAVTEST-EXT-COMPONENT" {
		t.Errorf("component = %q, want X-CALDAVTEST-EXT-COMPONENT", p.Component)
	}
	if p.UID != "" {
		t.Errorf("uid = %q, want empty", p.UID)
	}

	// When an X- component precedes the VEVENT, identity still comes from
	// the first standard component, not from document order.
	mixed := []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:X-WR-CALNAME\r\nEND:X-WR-CALNAME\r\nBEGIN:VEVENT\r\nUID:u\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260301T100000Z\r\nDTEND:20260301T110000Z\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
	p, bad = Calendar(mixed, []string{"VEVENT"})
	if bad != "" {
		t.Fatalf("x-component before vevent rejected: %s", bad)
	}
	if p.Component != "VEVENT" {
		t.Errorf("component = %q, want VEVENT", p.Component)
	}
	if p.UID != "u" {
		t.Errorf("uid = %q, want u", p.UID)
	}

	// A standard component without a UID is still rejected.
	noUID := []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VEVENT\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260301T100000Z\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
	if _, bad := Calendar(noUID, []string{"VEVENT"}); bad != "<C:valid-calendar-data/>" {
		t.Errorf("vevent without uid: got %q, want <C:valid-calendar-data/>", bad)
	}
}
