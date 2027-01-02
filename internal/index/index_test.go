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
	// An embedded zone whose first onset lies after the event leaves the
	// value outside the zone's covered interval (zone-coverage).
	lateZone := "BEGIN:VTIMEZONE\r\nTZID:Custom/Late\r\nBEGIN:STANDARD\r\nDTSTART:20300101T000000\r\nTZOFFSETFROM:+0900\r\nTZOFFSETTO:+1000\r\nEND:STANDARD\r\nEND:VTIMEZONE\r\n"
	coverage := strings.Replace(string(zonedEvent("Custom/Late", "20260301T100000", "20260301T110000", "")), "BEGIN:VEVENT", lateZone+"BEGIN:VEVENT", 1)
	tests := []struct {
		name string
		data []byte
	}{
		{"floating", []byte(floating)},
		{"date", []byte(date)},
		{"unknown zone", []byte(unknown)},
		{"zone coverage", []byte(coverage)},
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

// indexTestDSTZone is an embedded US-style DST zone: daylight from the second
// Sunday of March (-0500 -> -0400), standard from the first Sunday of
// November (-0400 -> -0500), both open-ended yearly rules.
func indexTestDSTZone(tzid string) string {
	return "BEGIN:VTIMEZONE\r\nTZID:" + tzid + "\r\n" +
		"BEGIN:DAYLIGHT\r\nDTSTART:20000312T020000\r\nTZOFFSETFROM:-0500\r\nTZOFFSETTO:-0400\r\nRRULE:FREQ=YEARLY;BYMONTH=3;BYDAY=2SU\r\nEND:DAYLIGHT\r\n" +
		"BEGIN:STANDARD\r\nDTSTART:20001105T020000\r\nTZOFFSETFROM:-0400\r\nTZOFFSETTO:-0500\r\nRRULE:FREQ=YEARLY;BYMONTH=11;BYDAY=1SU\r\nEND:STANDARD\r\n" +
		"END:VTIMEZONE\r\n"
}

// TestOccurrenceBoundsEmbeddedZone proves that occurrence bounds are computed
// from an embedded custom zone's observances. Before WP10.3 a custom TZID was
// unknown and the object received NULL bounds; it now receives authoritative
// bounds derived from the embedded rules.
func TestOccurrenceBoundsEmbeddedZone(t *testing.T) {
	data := strings.Replace(string(zonedEvent("Custom/DST", "20260307T090000", "20260307T100000", "RRULE:FREQ=DAILY;COUNT=4\r\n")),
		"BEGIN:VEVENT", indexTestDSTZone("Custom/DST")+"BEGIN:VEVENT", 1)
	p, bad := Calendar([]byte(data), []string{"VEVENT"})
	if bad != "" {
		t.Fatal(bad)
	}
	if p.TimeIndexVersion != CurrentIndexVersion {
		t.Fatalf("version = %d, want %d", p.TimeIndexVersion, CurrentIndexVersion)
	}
	// 2026-03-07 is before the 2026-03-08 spring transition (standard -0500);
	// 03-08 through 03-10 are daylight (-0400). Starts: 03-07 14:00 UTC,
	// 03-08..10 13:00 UTC. The last end is 03-10 10:00 local = 14:00 UTC.
	requireBounds(t, p,
		time.Date(2026, 3, 7, 14, 0, 0, 0, time.UTC),
		time.Date(2026, 3, 10, 14, 0, 0, 0, time.UTC))
}

// TestOccurrenceBoundsEmbeddedPrecedesIANA proves that bounds follow the
// embedded definition even when the TZID is a well-known IANA name whose
// vendored rules disagree. The embedded rules here specify a fixed +0900.
func TestOccurrenceBoundsEmbeddedPrecedesIANA(t *testing.T) {
	zone := "BEGIN:VTIMEZONE\r\nTZID:America/New_York\r\nBEGIN:STANDARD\r\nDTSTART:20200101T000000\r\nTZOFFSETFROM:+0900\r\nTZOFFSETTO:+0900\r\nEND:STANDARD\r\nEND:VTIMEZONE\r\n"
	data := strings.Replace(string(zonedEvent("America/New_York", "20260301T100000", "20260301T110000", "")),
		"BEGIN:VEVENT", zone+"BEGIN:VEVENT", 1)
	p, bad := Calendar([]byte(data), []string{"VEVENT"})
	if bad != "" {
		t.Fatal(bad)
	}
	// Embedded +0900: 10:00-11:00 local = 01:00-02:00 UTC. The vendored IANA
	// rules would give 15:00-16:00 UTC (standard -0500 in March).
	requireBounds(t, p,
		time.Date(2026, 3, 1, 1, 0, 0, 0, time.UTC),
		time.Date(2026, 3, 1, 2, 0, 0, 0, time.UTC))
}
