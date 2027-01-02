package index

import (
	"strings"
	"testing"
	"time"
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
	card := "BEGIN:VCARD\r\nVERSION:3.0\r\nUID:c1\r\nFN:Bob\r\nN:Bob;;;\r\nEND:VCARD\r\n"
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

func TestCardStructuredValues(t *testing.T) {
	wrap := func(version, props string) []byte {
		return []byte("BEGIN:VCARD\r\nVERSION:" + version + "\r\nUID:c1\r\nFN:Bob\r\n" + props + "END:VCARD\r\n")
	}
	cases := []struct {
		name  string
		data  []byte
		valid bool
	}{
		{"3.0 N one component", wrap("3.0", "N:Bob\r\n"), true},
		{"3.0 N four components", wrap("3.0", "N:Too;Few;;\r\n"), true},
		{"3.0 N five components", wrap("3.0", "N:A;B;C;D;E\r\n"), true},
		{"3.0 N six components", wrap("3.0", "N:A;B;C;D;E;F\r\n"), false},
		{"3.0 N missing", wrap("3.0", ""), false},
		{"3.0 N escaped semicolon", wrap("3.0", "N:A\\;B;C;;\r\n"), true},
		{"3.0 N grouped", wrap("3.0", "item1.N:A;B;C;D;E\r\n"), true},
		{"3.0 ADR six components", wrap("3.0", "N:Bob;;;\r\nADR:;;Street;Town;Region;12345\r\n"), true},
		{"3.0 ADR seven components", wrap("3.0", "N:Bob;;;\r\nADR:;;Street;Town;Region;12345;Country\r\n"), true},
		{"3.0 ADR eight components", wrap("3.0", "N:Bob;;;\r\nADR:;;Street;Town;Region;12345;Country;Extra\r\n"), false},
		{"4.0 N missing optional", wrap("4.0", ""), true},
		{"4.0 N five components", wrap("4.0", "N:A;B;C;D;E\r\n"), true},
		{"4.0 N four components", wrap("4.0", "N:Too;Few;;\r\n"), false},
		{"4.0 N six components", wrap("4.0", "N:A;B;C;D;E;F\r\n"), false},
		{"4.0 ADR seven components", wrap("4.0", "ADR:;;Street;Town;Region;12345;Country\r\n"), true},
		{"4.0 ADR six components", wrap("4.0", "ADR:;;Street;Town;Region;12345\r\n"), false},
		{"4.0 ADR eight components", wrap("4.0", "ADR:;;Street;Town;Region;12345;Country;Extra\r\n"), false},
		{"2.1 unchanged", wrap("2.1", "N:A;B;C;D;E;F;G\r\n"), true},
	}
	for _, tc := range cases {
		_, bad := Card(tc.data)
		if tc.valid && bad != "" {
			t.Errorf("%s: rejected: %s", tc.name, bad)
		}
		if !tc.valid && bad != "<A:valid-address-data/>" {
			t.Errorf("%s: got %q, want valid-address-data", tc.name, bad)
		}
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
		{"date-only dtstart ok", []byte(strings.Replace(strings.Replace(base, "DTSTART:20260301T100000Z", "DTSTART;VALUE=DATE:20260301", 1), "DTEND:20260301T110000Z", "DTEND;VALUE=DATE:20260302", 1)), ""},
		{"tzid dtstart ok", []byte(strings.Replace(strings.Replace(base, "DTSTART:20260301T100000Z", "DTSTART;TZID=Europe/Berlin:20260301T100000", 1), "DTEND:20260301T110000Z", "DTEND;TZID=Europe/Berlin:20260301T110000", 1)), ""},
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
	// RFC 4791 4.2: "It is possible for a calendar object resource to just
	// contain components that represent "overridden" instances ... without
	// also including the "master" recurring component", so an override
	// (RECURRENCE-ID) without a master is accepted.
	orphan := []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VEVENT\r\nUID:o\r\nDTSTAMP:20260101T000000Z\r\n" +
		"RECURRENCE-ID:20260301T100000Z\r\nDTSTART:20260301T100000Z\r\nDTEND:20260301T110000Z\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
	if _, bad := Calendar(orphan, []string{"VEVENT"}); bad != "" {
		t.Fatalf("orphan override: got %q, want accepted", bad)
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

func TestCalendarRFC5545CardinalityAndStructure(t *testing.T) {
	base := string(ev(""))
	replace := func(old, new string) []byte {
		return []byte(strings.Replace(base, old, new, 1))
	}
	cases := []struct {
		name string
		data []byte
		want string
	}{
		// RFC 5545 3.7.1/3.7.2: PRODID and VERSION MUST NOT occur twice.
		{"duplicate prodid", replace("PRODID:-//t//EN\r\n", "PRODID:-//t//EN\r\nPRODID:-//t2//EN\r\n"), "<C:valid-calendar-data/>"},
		{"duplicate version", replace("VERSION:2.0\r\n", "VERSION:2.0\r\nVERSION:2.0\r\n"), "<C:valid-calendar-data/>"},
		// RFC 5545 3.8.4.7/3.8.7.2: UID and DTSTAMP occur at most once.
		{"duplicate uid", replace("UID:u\r\n", "UID:u\r\nUID:u2\r\n"), "<C:valid-calendar-data/>"},
		{"duplicate dtstamp", replace("DTSTAMP:20260101T000000Z\r\n", "DTSTAMP:20260101T000000Z\r\nDTSTAMP:20260101T000000Z\r\n"), "<C:valid-calendar-data/>"},
		// RFC 5545 3.8.2.2/3.8.2.5: DTEND and DURATION are mutually exclusive.
		{"dtend with duration", replace("DTEND:20260301T110000Z\r\n", "DTEND:20260301T110000Z\r\nDURATION:PT1H\r\n"), "<C:valid-calendar-data/>"},
		// RFC 4791 9.9: DTEND MUST be later than DTSTART.
		{"dtend equal dtstart", replace("DTEND:20260301T110000Z", "DTEND:20260301T100000Z"), "<C:valid-calendar-data/>"},
		{"dtend before dtstart", replace("DTEND:20260301T110000Z", "DTEND:20260301T090000Z"), "<C:valid-calendar-data/>"},
		// RFC 5545 3.6.6: VALARM only inside VEVENT/VTODO, with one ACTION
		// and one TRIGGER.
		{"valarm at root", []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VALARM\r\nACTION:DISPLAY\r\nTRIGGER:-PT15M\r\nEND:VALARM\r\n" + strings.TrimPrefix(base, "BEGIN:VCALENDAR\r\n")), "<C:valid-calendar-data/>"},
		{"valarm nested", replace("END:VEVENT", "BEGIN:VALARM\r\nACTION:DISPLAY\r\nTRIGGER:-PT15M\r\nBEGIN:VALARM\r\nACTION:DISPLAY\r\nTRIGGER:-PT15M\r\nEND:VALARM\r\nEND:VALARM\r\nEND:VEVENT"), "<C:valid-calendar-data/>"},
		{"valarm missing action", replace("END:VEVENT", "BEGIN:VALARM\r\nTRIGGER:-PT15M\r\nEND:VALARM\r\nEND:VEVENT"), "<C:valid-calendar-data/>"},
		{"valarm missing trigger", replace("END:VEVENT", "BEGIN:VALARM\r\nACTION:DISPLAY\r\nEND:VALARM\r\nEND:VEVENT"), "<C:valid-calendar-data/>"},
		{"valarm ok", replace("END:VEVENT", "BEGIN:VALARM\r\nACTION:DISPLAY\r\nDESCRIPTION:Reminder\r\nTRIGGER:-PT15M\r\nEND:VALARM\r\nEND:VEVENT"), ""},
		// RFC 4791 5.3.3: non-standard (X-) components must be accepted.
		{"x-component ok", replace("END:VEVENT", "END:VEVENT\r\nBEGIN:X-WR-CALNAME\r\nEND:X-WR-CALNAME"), ""},
		{"x-property ok", replace("DTEND:20260301T110000Z\r\n", "DTEND:20260301T110000Z\r\nX-CUSTOM-PROP;X-PARAM=1:value\r\n"), ""},
		// RFC 4791 5.3.3: an X- component as the sole component carries no
		// UID requirement and must be accepted unindexed.
		{"x-component sole", []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:X-CALDAVTEST-EXT-COMPONENT\r\nX-PROP;X-PARAM=1:value\r\nEND:X-CALDAVTEST-EXT-COMPONENT\r\nEND:VCALENDAR\r\n"), ""},
		// An X- component listed before the VEVENT must not hide the VEVENT's
		// identity: the component and UID come from the first standard component.
		{"x-component before vevent", []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:X-WR-CALNAME\r\nEND:X-WR-CALNAME\r\nBEGIN:VEVENT\r\nUID:u\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260301T100000Z\r\nDTEND:20260301T110000Z\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"), ""},
	}
	for _, c := range cases {
		_, bad := Calendar(c.data, []string{"VEVENT"})
		if bad != c.want {
			t.Errorf("%s: got %q, want %q", c.name, bad, c.want)
		}
	}
}

func TestCalendarTimezoneValidation(t *testing.T) {
	base := string(ev(""))
	zone := "BEGIN:VTIMEZONE\r\nTZID:Test/Zone\r\nBEGIN:STANDARD\r\nDTSTART:20260101T000000\r\nTZOFFSETFROM:+0100\r\nTZOFFSETTO:+0100\r\nEND:STANDARD\r\nEND:VTIMEZONE\r\n"
	withZone := func(tzid string) []byte {
		return []byte(strings.Replace(base, "BEGIN:VEVENT", zone+"BEGIN:VEVENT", 1))
	}
	_ = withZone
	// Bare TZID without any VTIMEZONE stays accepted (interop, features.md).
	bare := strings.Replace(base, "DTSTART:20260301T100000Z", "DTSTART;TZID=Europe/Berlin:20260301T100000", 1)
	bare = strings.Replace(bare, "DTEND:20260301T110000Z", "DTEND;TZID=Europe/Berlin:20260301T110000", 1)
	if _, bad := Calendar([]byte(bare), []string{"VEVENT"}); bad != "" {
		t.Fatalf("bare tzid: got %q", bad)
	}
	// An object that defines VTIMEZONEs but uses an undefined TZID is
	// internally inconsistent (RFC 5545 3.2.19).
	mismatched := strings.Replace(base, "BEGIN:VEVENT", zone+"BEGIN:VEVENT", 1)
	mismatched = strings.Replace(mismatched, "DTSTART:20260301T100000Z", "DTSTART;TZID=Other/Zone:20260301T100000", 1)
	if _, bad := Calendar([]byte(mismatched), []string{"VEVENT"}); bad != "<C:valid-calendar-object-resource/>" {
		t.Fatalf("mismatched tzid: got %q", bad)
	}
	// Matching TZID is accepted.
	matching := strings.Replace(base, "BEGIN:VEVENT", zone+"BEGIN:VEVENT", 1)
	matching = strings.Replace(matching, "DTSTART:20260301T100000Z", "DTSTART;TZID=Test/Zone:20260301T100000", 1)
	matching = strings.Replace(matching, "DTEND:20260301T110000Z", "DTEND;TZID=Test/Zone:20260301T110000", 1)
	if _, bad := Calendar([]byte(matching), []string{"VEVENT"}); bad != "" {
		t.Fatalf("matching tzid: got %q", bad)
	}
	// Duplicate VTIMEZONE TZID is invalid (RFC 5545 3.6.5).
	dup := strings.Replace(base, "BEGIN:VEVENT", zone+zone+"BEGIN:VEVENT", 1)
	if _, bad := Calendar([]byte(dup), []string{"VEVENT"}); bad != "<C:valid-calendar-data/>" {
		t.Fatalf("duplicate vtimezone: got %q", bad)
	}
	// Observance without TZOFFSETTO is malformed.
	malformed := strings.Replace(zone, "TZOFFSETTO:+0100\r\n", "", 1)
	bad2 := strings.Replace(base, "BEGIN:VEVENT", malformed+"BEGIN:VEVENT", 1)
	if _, bad := Calendar([]byte(bad2), []string{"VEVENT"}); bad != "<C:valid-calendar-data/>" {
		t.Fatalf("malformed vtimezone: got %q", bad)
	}
	// Solidus-prefixed globally registered TZID needs no local definition.
	global := strings.Replace(base, "DTSTART:20260301T100000Z", "DTSTART;TZID=/freeassociation.sourceforge.net/Tzfile/America/New_York:20260301T100000", 1)
	global = strings.Replace(base, "BEGIN:VEVENT", zone+"BEGIN:VEVENT", 1)
	global = strings.Replace(global, "DTSTART:20260301T100000Z", "DTSTART;TZID=/freeassociation.sourceforge.net/Tzfile/America/New_York:20260301T100000", 1)
	if _, bad := Calendar([]byte(global), []string{"VEVENT"}); bad != "" {
		t.Fatalf("global tzid: got %q", bad)
	}
}

func TestSplitUTF8FoldAccepted(t *testing.T) {
	// RFC 5545 3.1: implementations must unfold so a multi-octet sequence
	// split by a fold is restored; such input is valid.
	base := string(ev(""))
	// "é" is 0xC3 0xA9; split it across a fold inside SUMMARY.
	split := strings.Replace(base, "DTEND:20260301T110000Z\r\n", "SUMMARY:caf\xc3\r\n \xa9 au lait\r\nDTEND:20260301T110000Z\r\n", 1)
	if _, bad := Calendar([]byte(split), []string{"VEVENT"}); bad != "" {
		t.Fatalf("split utf-8 fold: got %q", bad)
	}
	// The same split in a vCard is valid too (RFC 6350 3.2/3.3).
	card := "BEGIN:VCARD\r\nVERSION:3.0\r\nUID:c1\r\nFN:caf\xc3\r\n \xa9\r\nN:Bob;;;\r\nEND:VCARD\r\n"
	if _, bad := Card([]byte(card)); bad != "" {
		t.Fatalf("split utf-8 card: got %q", bad)
	}
	// Genuinely invalid UTF-8 is still rejected.
	bad := strings.Replace(base, "UID:u", "UID:caf\xe9", 1)
	if _, bad := Calendar([]byte(bad), []string{"VEVENT"}); bad != "<C:valid-calendar-data/>" {
		t.Fatalf("invalid utf-8: got %q", bad)
	}
}

func TestCardGroupSyntax(t *testing.T) {
	// RFC 6350 3.3 / RFC 2426 2.2: content lines may carry a group prefix.
	card := "BEGIN:VCARD\r\nVERSION:3.0\r\nUID:c1\r\nFN:Bob\r\nN:Bob;;;\r\nX-ABC.TEL;TYPE=WORK:+999\r\nitem1.EMAIL;TYPE=HOME:bob@example.com\r\nEND:VCARD\r\n"
	if _, bad := Card([]byte(card)); bad != "" {
		t.Fatalf("grouped card: got %q", bad)
	}
	// A dot without a name on either side is still invalid.
	bad := strings.Replace(card, "X-ABC.TEL", "X-ABC.", 1)
	if _, bad := Card([]byte(bad)); bad != "<A:valid-address-data/>" {
		t.Fatalf("bad group: got %q", bad)
	}
}

func TestCalendarRecurrenceIDWithoutRule(t *testing.T) {
	for _, test := range []struct {
		name   string
		master string
		rid    string
		want   string
	}{
		{"single matching", string(ev("")), "20260301T100000Z", ""},
		{"single different accepted", string(ev("")), "20260302T100000Z", ""},
		{"rdate matching", string(ev("RDATE:20260302T100000Z\r\n")), "20260302T100000Z", ""},
		{"rdate different", string(ev("RDATE:20260302T100000Z\r\n")), "20260303T100000Z", "<C:valid-calendar-data/>"},
	} {
		t.Run(test.name, func(t *testing.T) {
			body := strings.Replace(test.master, "END:VCALENDAR",
				"BEGIN:VEVENT\r\nUID:u\r\nDTSTAMP:20260101T000000Z\r\nRECURRENCE-ID:"+test.rid+"\r\nDTSTART:20260305T150000Z\r\nDTEND:20260305T160000Z\r\nEND:VEVENT\r\nEND:VCALENDAR", 1)
			if _, bad := Calendar([]byte(body), []string{"VEVENT"}); bad != test.want {
				t.Fatalf("Calendar() error = %q, want %q", bad, test.want)
			}
		})
	}
}

func TestCalendarSchedulingOverrideWithoutRecurrenceRule(t *testing.T) {
	body := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" +
		"BEGIN:VEVENT\r\nUID:strict-source\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nDTEND:20260202T100000Z\r\n" +
		"ORGANIZER;SCHEDULE-AGENT=SERVER:mailto:bob@example.test\r\nATTENDEE;SCHEDULE-AGENT=SERVER:mailto:alice@example.test\r\nSUMMARY:Master\r\nEND:VEVENT\r\n" +
		"BEGIN:VEVENT\r\nUID:strict-source\r\nRECURRENCE-ID:20260203T090000Z\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260203T090000Z\r\nDTEND:20260203T100000Z\r\n" +
		"ORGANIZER;SCHEDULE-AGENT=SERVER:mailto:bob@example.test\r\nATTENDEE;SCHEDULE-AGENT=SERVER:mailto:alice@example.test\r\nSUMMARY:Override\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	for _, test := range []struct {
		name string
		body string
		want string
	}{
		{"consistent source accepted", body, ""},
		{"different organizer", strings.Replace(body, "ORGANIZER;SCHEDULE-AGENT=SERVER:mailto:bob@example.test", "ORGANIZER;SCHEDULE-AGENT=SERVER:mailto:other@example.test", 1), "<C:same-organizer-in-all-components/>"},
		{"inconsistent organizer agent", strings.Replace(body, "ORGANIZER;SCHEDULE-AGENT=SERVER:mailto:bob@example.test", "ORGANIZER;SCHEDULE-AGENT=CLIENT:mailto:bob@example.test", 1), "<C:valid-calendar-data/>"},
		{"inconsistent attendee agent", strings.Replace(body, "ATTENDEE;SCHEDULE-AGENT=SERVER:mailto:alice@example.test", "ATTENDEE;SCHEDULE-AGENT=CLIENT:mailto:alice@example.test", 1), "<C:valid-calendar-data/>"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, bad := Calendar([]byte(test.body), []string{"VEVENT"}); bad != test.want {
				t.Fatalf("Calendar() error = %q, want %q", bad, test.want)
			}
		})
	}
}

func TestCalendarRecurrenceIDWithIANAZone(t *testing.T) {
	master := string(zonedEvent("America/New_York", "20260307T090000", "20260307T100000", "RRULE:FREQ=DAILY;COUNT=3\r\n"))
	body := strings.Replace(master, "END:VCALENDAR",
		"BEGIN:VEVENT\r\nUID:u\r\nDTSTAMP:20260101T000000Z\r\nRECURRENCE-ID;TZID=America/New_York:20260309T090000\r\nDTSTART;TZID=America/New_York:20260309T090000\r\nDTEND;TZID=America/New_York:20260309T100000\r\nEND:VEVENT\r\nEND:VCALENDAR", 1)
	if _, bad := Calendar([]byte(body), []string{"VEVENT"}); bad != "" {
		t.Fatalf("valid IANA-zone override rejected: %s", bad)
	}
	invalid := strings.Replace(body, "RECURRENCE-ID;TZID=America/New_York:20260309T090000", "RECURRENCE-ID;TZID=America/New_York:20260309T100000", 1)
	if _, bad := Calendar([]byte(invalid), []string{"VEVENT"}); bad != "<C:valid-calendar-data/>" {
		t.Fatalf("out-of-set IANA-zone override: got %q", bad)
	}
}

func TestCalendarRecurrenceIDUnknownZoneFailsOpen(t *testing.T) {
	master := string(zonedEvent("Custom/Unknown", "20260301T100000", "20260301T110000", "RRULE:FREQ=DAILY;COUNT=2\r\n"))
	body := strings.Replace(master, "END:VCALENDAR",
		"BEGIN:VEVENT\r\nUID:u\r\nDTSTAMP:20260101T000000Z\r\nRECURRENCE-ID;TZID=Custom/Unknown:20260305T100000\r\nDTSTART;TZID=Custom/Unknown:20260305T100000\r\nDTEND;TZID=Custom/Unknown:20260305T110000\r\nEND:VEVENT\r\nEND:VCALENDAR", 1)
	p, bad := Calendar([]byte(body), []string{"VEVENT"})
	if bad != "" {
		t.Fatalf("unknown-zone override rejected: %s", bad)
	}
	requireBounds(t, p, time.Time{}, time.Time{})
}

func TestCalendarRecurrenceIDUnsupportedEvaluationFailsOpen(t *testing.T) {
	master := string(ev("RDATE;VALUE=PERIOD:20260302T100000Z/20260302T110000Z\r\n"))
	body := strings.Replace(master, "END:VCALENDAR",
		"BEGIN:VEVENT\r\nUID:u\r\nDTSTAMP:20260101T000000Z\r\nRECURRENCE-ID:20260305T100000Z\r\nDTSTART:20260305T100000Z\r\nDTEND:20260305T110000Z\r\nEND:VEVENT\r\nEND:VCALENDAR", 1)
	if _, bad := Calendar([]byte(body), []string{"VEVENT"}); bad != "" {
		t.Fatalf("unsupported-evaluation override rejected: %s", bad)
	}
}

func TestCalendarRecurrenceIDWithFixedVTIMEZONE(t *testing.T) {
	body := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\n" +
		"BEGIN:VTIMEZONE\r\nTZID:Custom-Fixed\r\nBEGIN:STANDARD\r\nDTSTART:19700101T000000\r\nTZOFFSETFROM:-0500\r\nTZOFFSETTO:-0500\r\nEND:STANDARD\r\nEND:VTIMEZONE\r\n" +
		"BEGIN:VEVENT\r\nUID:fixed-zone\r\nDTSTAMP:20260101T000000Z\r\nDTSTART;TZID=Custom-Fixed:20990202T090000\r\nDTEND;TZID=Custom-Fixed:20990202T100000\r\nRRULE:FREQ=DAILY;COUNT=3\r\nSUMMARY:Master\r\nEND:VEVENT\r\n" +
		"BEGIN:VEVENT\r\nUID:fixed-zone\r\nRECURRENCE-ID;TZID=Custom-Fixed:20990203T090000\r\nDTSTAMP:20260101T000000Z\r\nDTSTART;TZID=Custom-Fixed:20990203T090000\r\nDTEND;TZID=Custom-Fixed:20990203T100000\r\nSUMMARY:Override\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	if _, bad := Calendar([]byte(body), []string{"VEVENT"}); bad != "" {
		t.Fatalf("valid fixed-zone override rejected: %s", bad)
	}
	invalid := strings.Replace(body, "RECURRENCE-ID;TZID=Custom-Fixed:20990203T090000", "RECURRENCE-ID;TZID=Custom-Fixed:20990205T090000", 1)
	if _, bad := Calendar([]byte(invalid), []string{"VEVENT"}); bad != "<C:valid-calendar-data/>" {
		t.Fatalf("out-of-set fixed-zone override: got %q", bad)
	}
}
