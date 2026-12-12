package index

import (
	"strings"
	"testing"
)

func TestCalendarValidationEncoding(t *testing.T) {
	// A leading UTF-8 BOM is tolerated (real clients send it).
	if _, bad := Calendar(append([]byte{0xEF, 0xBB, 0xBF}, ev("")...), []string{"VEVENT"}); bad != "" {
		t.Fatalf("BOM rejected: %s", bad)
	}
	// Non-UTF-8 content is rejected per RFC 5545 3.1.
	badData := strings.Replace(string(ev("")), "UID:u", "UID:caf\xe9", 1)
	if _, bad := Calendar([]byte(badData), []string{"VEVENT"}); bad != "<C:valid-calendar-data/>" {
		t.Fatalf("non-UTF-8: got %q", bad)
	}
	// Garbage is rejected.
	if _, bad := Calendar([]byte("not icalendar at all"), []string{"VEVENT"}); bad != "<C:valid-calendar-data/>" {
		t.Fatalf("garbage: got %q", bad)
	}
	// Wrong component for the collection.
	if _, bad := Calendar(ev(""), []string{"VTODO"}); bad != "<C:supported-calendar-component/>" {
		t.Fatalf("wrong component: got %q", bad)
	}
}

func TestCardValidation(t *testing.T) {
	card := "BEGIN:VCARD\r\nVERSION:3.0\r\nUID:c1\r\nFN:Bob\r\nEND:VCARD\r\n"
	if _, bad := Card([]byte(card)); bad != "" {
		t.Fatalf("valid card rejected: %s", bad)
	}
	// BOM tolerated.
	if _, bad := Card(append([]byte{0xEF, 0xBB, 0xBF}, []byte(card)...)); bad != "" {
		t.Fatalf("BOM rejected: %s", bad)
	}
	// Non-UTF-8 rejected per RFC 6350 3.2.
	if _, bad := Card([]byte("BEGIN:VCARD\r\nVERSION:3.0\r\nFN:caf\xe9\r\nEND:VCARD\r\n")); bad != "<A:valid-address-data/>" {
		t.Fatalf("non-UTF-8: got %q", bad)
	}
	// More than one card in one resource.
	if _, bad := Card([]byte(card + card)); bad != "<A:valid-address-data/>" {
		t.Fatalf("two cards: got %q", bad)
	}
	// Unsupported version.
	if _, bad := Card([]byte("BEGIN:VCARD\r\nVERSION:9.9\r\nUID:c\r\nFN:x\r\nEND:VCARD\r\n")); bad != "<A:valid-address-data/>" {
		t.Fatalf("bad version: got %q", bad)
	}
	// RFC 6352 5.1: a card without a UID is invalid data.
	if _, bad := Card([]byte("BEGIN:VCARD\r\nVERSION:4.0\r\nFN:x\r\nEND:VCARD\r\n")); bad != "<A:valid-address-data/>" {
		t.Fatalf("missing uid: %q", bad)
	}
	// RFC 6350 6.1.1: FN is mandatory.
	if _, bad := Card([]byte("BEGIN:VCARD\r\nVERSION:4.0\r\nUID:x\r\nN:;x;;;\r\nEND:VCARD\r\n")); bad != "<A:valid-address-data/>" {
		t.Fatalf("missing fn: %q", bad)
	}
	// RFC 5545 3.7: PRODID is mandatory.
	noProd := strings.Replace(string(ev("")), "PRODID:-//t//EN\r\n", "", 1)
	if _, bad := Calendar([]byte(noProd), []string{"VEVENT"}); bad != "<C:valid-calendar-data/>" {
		t.Fatalf("missing prodid: %q", bad)
	}
}

func TestCalendarContentLineGrammar(t *testing.T) {
	base := string(ev(""))
	replace := func(old, new string) []byte {
		return []byte(strings.Replace(base, old, new, 1))
	}
	cases := []struct {
		name string
		data []byte
		want string // expected error, empty means accepted
	}{
		{"valid", []byte(base), ""},
		{"no colon in line", replace("DTSTAMP:20260101T000000Z", "DTSTAMP-20260101T000000Z"), "<C:valid-calendar-data/>"},
		{"empty line name", replace("DTSTAMP:20260101T000000Z", ":20260101T000000Z"), "<C:valid-calendar-data/>"},
		{"bad char in name", replace("DTSTAMP:20260101T000000Z", "DTSTAMP!:20260101T000000Z"), "<C:valid-calendar-data/>"},
		{"unclosed quoted param", replace("DTEND:20260301T110000Z", `ATTENDEE;CN="unclosed:mailto:a@b`), "<C:valid-calendar-data/>"},
		{"param with colon ok", replace("DTEND:20260301T110000Z", "ATTENDEE;CN=Bob:mailto:bob@x"), ""},
		{"param with quoted colon", replace("DTEND:20260301T110000Z", `ATTENDEE;CN="a:b":mailto:bob@x`), ""},
		{"folded line ok", replace("DTEND:20260301T110000Z", "SUMMARY:Hi\r\n there"), ""},
		{"folded continuation of bad line", replace("DTSTAMP:20260101T000000Z", "DTSTAMP!\r\n :20260101T000000Z"), "<C:valid-calendar-data/>"},
	}
	for _, c := range cases {
		_, bad := Calendar(c.data, []string{"VEVENT"})
		if bad != c.want {
			t.Errorf("%s: got %q, want %q", c.name, bad, c.want)
		}
	}
}

func TestCalendarDateTimeGrammar(t *testing.T) {
	base := string(ev(""))
	replace := func(old, new string) []byte {
		return []byte(strings.Replace(base, old, new, 1))
	}
	cases := []struct {
		name string
		data []byte
		want string
	}{
		{"valid dtstart", []byte(base), ""},
		{"bad dtstart", replace("DTSTART:20260301T100000Z", "DTSTART:notadate"), "<C:valid-calendar-data/>"},
		{"bad dtend", replace("DTEND:20260301T110000Z", "DTEND:2026-03-01"), "<C:valid-calendar-data/>"},
		{"bad dtstamp", replace("DTSTAMP:20260101T000000Z", "DTSTAMP:20260101"), "<C:valid-calendar-data/>"},
		{"date-only dtstart ok", replace("DTSTART:20260301T100000Z", "DTSTART;VALUE=DATE:20260301"), ""},
		{"tzid dtstart ok", replace("DTSTART:20260301T100000Z", "DTSTART;TZID=Europe/Berlin:20260301T100000"), ""},
		{"tzid dtstart bad grammar", replace("DTSTART:20260301T100000Z", "DTSTART;TZID=Europe/Berlin:notadate"), "<C:valid-calendar-data/>"},
	}
	for _, c := range cases {
		_, bad := Calendar(c.data, []string{"VEVENT"})
		if bad != c.want {
			t.Errorf("%s: got %q, want %q", c.name, bad, c.want)
		}
	}
}

func TestCalendarDurationValidation(t *testing.T) {
	base := string(ev(""))
	// DURATION on VEVENT with DTEND is not checked for mutual exclusion here
	// (that is the outbox layer); here we only check grammar.
	withDur := strings.Replace(base, "DTEND:20260301T110000Z\r\n", "DURATION:PT1H\r\n", 1)
	if _, bad := Calendar([]byte(withDur), []string{"VEVENT"}); bad != "" {
		t.Fatalf("valid DURATION rejected: %s", bad)
	}
	badDur := strings.Replace(base, "DTEND:20260301T110000Z\r\n", "DURATION:notaduration\r\n", 1)
	if _, bad := Calendar([]byte(badDur), []string{"VEVENT"}); bad != "<C:valid-calendar-data/>" {
		t.Fatalf("bad DURATION: got %q", bad)
	}
}

func TestOrphanRecurrenceID(t *testing.T) {
	// An override (RECURRENCE-ID) without a master component is invalid
	// (RFC 5545 3.8.4.4).
	orphan := []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VEVENT\r\nUID:o\r\nDTSTAMP:20260101T000000Z\r\n" +
		"RECURRENCE-ID:20260301T100000Z\r\nDTSTART:20260301T100000Z\r\nDTEND:20260301T110000Z\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
	if _, bad := Calendar(orphan, []string{"VEVENT"}); bad != "<C:valid-calendar-object-resource/>" {
		t.Fatalf("orphan override: got %q", bad)
	}
	// With a master present, the override is accepted.
	master := string(ev("RRULE:FREQ=DAILY;COUNT=2\r\n"))
	withOverride := strings.Replace(master, "END:VCALENDAR",
		"BEGIN:VEVENT\r\nUID:u\r\nDTSTAMP:20260101T000000Z\r\nRECURRENCE-ID:20260302T100000Z\r\nDTSTART:20260302T150000Z\r\nDTEND:20260302T160000Z\r\nEND:VEVENT\r\nEND:VCALENDAR", 1)
	if _, bad := Calendar([]byte(withOverride), []string{"VEVENT"}); bad != "" {
		t.Fatalf("valid override rejected: %s", bad)
	}
}

func TestCardContentLineGrammar(t *testing.T) {
	base := "BEGIN:VCARD\r\nVERSION:4.0\r\nUID:c1\r\nFN:Bob\r\nEND:VCARD\r\n"
	if _, bad := Card([]byte(base)); bad != "" {
		t.Fatalf("valid card rejected: %s", bad)
	}
	// A line without a colon is invalid per RFC 6350 3.3.
	badLine := strings.Replace(base, "FN:Bob\r\n", "FN-Bob\r\n", 1)
	if _, bad := Card([]byte(badLine)); bad != "<A:valid-address-data/>" {
		t.Fatalf("bad line: got %q", bad)
	}
	// Unclosed quoted parameter value.
	badParam := strings.Replace(base, "FN:Bob\r\n", `TEL;TYPE="unclosed:123\r\nEND:VCARD`, 1)
	if _, bad := Card([]byte(badParam)); bad != "<A:valid-address-data/>" {
		t.Fatalf("unclosed quote: got %q", bad)
	}
}
