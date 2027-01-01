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
		first, last time.Time
	}{
		{"single", "", start, start.Add(time.Hour)},
		{"count", "RRULE:FREQ=DAILY;COUNT=3\r\n", start, start.AddDate(0, 0, 2).Add(time.Hour)},
		{"until", "RRULE:FREQ=DAILY;UNTIL=20260310T100000Z\r\n", start, time.Date(2026, 3, 10, 11, 0, 0, 0, time.UTC)},
		{"forever", "RRULE:FREQ=WEEKLY\r\n", time.Time{}, time.Time{}},
	}
	for _, c := range cases {
		p, bad := Calendar(ev(c.extra), []string{"VEVENT"})
		if bad != "" {
			t.Fatalf("%s: %s", c.name, bad)
		}
		if p.TimeIndexVersion != CurrentIndexVersion {
			t.Errorf("%s: version %d, want %d", c.name, p.TimeIndexVersion, CurrentIndexVersion)
		}
		if c.first.IsZero() == p.First.Valid || (p.First.Valid && p.First.Int64 != c.first.Unix()) {
			t.Errorf("%s: first %+v, want %v", c.name, p.First, c.first)
		}
		if c.last.IsZero() == p.Last.Valid || (p.Last.Valid && p.Last.Int64 != c.last.Unix()) {
			t.Errorf("%s: last %+v, want %v", c.name, p.Last, c.last)
		}
	}
	if _, bad := Calendar([]byte(strings.Replace(string(ev("")), "VERSION:2.0", "VERSION:1.0", 1)), []string{"VEVENT"}); bad == "" {
		t.Error("bad version accepted")
	}
}

func requireBounds(t *testing.T, p Parsed, first, last time.Time) {
	t.Helper()
	if first.IsZero() == p.First.Valid || (p.First.Valid && p.First.Int64 != first.Unix()) {
		t.Errorf("first = %+v, want %v", p.First, first)
	}
	if last.IsZero() == p.Last.Valid || (p.Last.Valid && p.Last.Int64 != last.Unix()) {
		t.Errorf("last = %+v, want %v", p.Last, last)
	}
}

func zonedEvent(tzid, start, end, extra string) []byte {
	data := strings.Replace(string(ev(extra)), "DTSTART:20260301T100000Z", "DTSTART;TZID="+tzid+":"+start, 1)
	data = strings.Replace(data, "DTEND:20260301T110000Z", "DTEND;TZID="+tzid+":"+end, 1)
	return []byte(data)
}

func TestOccurrenceBoundsNamedZones(t *testing.T) {
	for _, zone := range []string{"America/New_York", "Eastern Standard Time"} {
		t.Run(zone, func(t *testing.T) {
			p, bad := Calendar(zonedEvent(zone, "20260307T090000", "20260307T100000", "RRULE:FREQ=DAILY;COUNT=3\r\n"), []string{"VEVENT"})
			if bad != "" {
				t.Fatal(bad)
			}
			requireBounds(t, p,
				time.Date(2026, 3, 7, 14, 0, 0, 0, time.UTC),
				time.Date(2026, 3, 9, 14, 0, 0, 0, time.UTC))
		})
	}
}

func TestOccurrenceBoundsFixedOffsetZone(t *testing.T) {
	zone := "BEGIN:VTIMEZONE\r\nTZID:Custom/Fixed\r\nBEGIN:STANDARD\r\nDTSTART:19700101T000000\r\nTZOFFSETFROM:+0530\r\nTZOFFSETTO:+0530\r\nEND:STANDARD\r\nEND:VTIMEZONE\r\n"
	data := strings.Replace(string(zonedEvent("Custom/Fixed", "20260301T100000", "20260301T110000", "")), "BEGIN:VEVENT", zone+"BEGIN:VEVENT", 1)
	p, bad := Calendar([]byte(data), []string{"VEVENT"})
	if bad != "" {
		t.Fatal(bad)
	}
	requireBounds(t, p,
		time.Date(2026, 3, 1, 4, 30, 0, 0, time.UTC),
		time.Date(2026, 3, 1, 5, 30, 0, 0, time.UTC))
}

func TestOccurrenceBoundsConservativeNulls(t *testing.T) {
	base := string(ev(""))
	floating := strings.NewReplacer(
		"DTSTART:20260301T100000Z", "DTSTART:20260301T100000",
		"DTEND:20260301T110000Z", "DTEND:20260301T110000").Replace(base)
	date := strings.NewReplacer(
		"DTSTART:20260301T100000Z", "DTSTART;VALUE=DATE:20260301",
		"DTEND:20260301T110000Z", "DTEND;VALUE=DATE:20260302").Replace(base)
	unknown := string(zonedEvent("Custom/Unknown", "20260301T100000", "20260301T110000", ""))
	tests := []struct {
		name string
		data []byte
	}{
		{"floating", []byte(floating)},
		{"date", []byte(date)},
		{"unknown zone", []byte(unknown)},
		{"unsupported period", ev("RDATE;VALUE=PERIOD:20260302T100000Z/20260302T110000Z\r\n")},
		{"cap exceeded", ev("RRULE:FREQ=DAILY;COUNT=10001\r\n")},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			p, bad := Calendar(test.data, []string{"VEVENT"})
			if bad != "" {
				t.Fatal(bad)
			}
			if p.TimeIndexVersion != CurrentIndexVersion {
				t.Fatalf("version = %d, want %d", p.TimeIndexVersion, CurrentIndexVersion)
			}
			requireBounds(t, p, time.Time{}, time.Time{})
		})
	}
}

func TestOccurrenceBoundsUnknownRecurrenceIDRemainsNull(t *testing.T) {
	master := string(zonedEvent("America/New_York", "20260301T090000", "20260301T100000", "RRULE:FREQ=DAILY;COUNT=2\r\n"))
	data := strings.Replace(master, "END:VCALENDAR",
		"BEGIN:VEVENT\r\nUID:u\r\nDTSTAMP:20260101T000000Z\r\nRECURRENCE-ID;TZID=Custom/Unknown:20260302T090000\r\nDTSTART;TZID=America/New_York:20260305T150000\r\nDTEND;TZID=America/New_York:20260305T160000\r\nEND:VEVENT\r\nEND:VCALENDAR", 1)
	p, bad := Calendar([]byte(data), []string{"VEVENT"})
	if bad != "" {
		t.Fatal(bad)
	}
	requireBounds(t, p, time.Time{}, time.Time{})
}

func TestOccurrenceBoundsIncludeOverrides(t *testing.T) {
	data := strings.Replace(string(ev("RRULE:FREQ=DAILY;COUNT=3\r\n")), "END:VCALENDAR",
		"BEGIN:VEVENT\r\nUID:u\r\nDTSTAMP:20260101T000000Z\r\nRECURRENCE-ID:20260302T100000Z\r\nDTSTART:20260305T150000Z\r\nDTEND:20260305T160000Z\r\nEND:VEVENT\r\n"+
			"BEGIN:VEVENT\r\nUID:u\r\nDTSTAMP:20260101T000000Z\r\nRECURRENCE-ID:20260303T100000Z\r\nDTSTART:20260303T100000Z\r\nDTEND:20260303T110000Z\r\nSTATUS:CANCELLED\r\nEND:VEVENT\r\nEND:VCALENDAR", 1)
	p, bad := Calendar([]byte(data), []string{"VEVENT"})
	if bad != "" {
		t.Fatal(bad)
	}
	requireBounds(t, p,
		time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC),
		time.Date(2026, 3, 5, 16, 0, 0, 0, time.UTC))
}

func TestFreeBusyBoundsRemainConservative(t *testing.T) {
	data := []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VFREEBUSY\r\nUID:fb\r\nDTSTAMP:20260101T000000Z\r\nFREEBUSY:20260301T100000Z/20260301T110000Z\r\nEND:VFREEBUSY\r\nEND:VCALENDAR\r\n")
	p, bad := Calendar(data, []string{"VFREEBUSY"})
	if bad != "" {
		t.Fatal(bad)
	}
	requireBounds(t, p, time.Time{}, time.Time{})
}

func TestCardTimeIndexVersion(t *testing.T) {
	p, bad := Card([]byte("BEGIN:VCARD\r\nVERSION:4.0\r\nUID:c1\r\nFN:Bob\r\nEND:VCARD\r\n"))
	if bad != "" {
		t.Fatal(bad)
	}
	if p.TimeIndexVersion != CurrentIndexVersion || p.First.Valid || p.Last.Valid {
		t.Fatalf("card metadata = %+v", p)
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
