package index

import (
	"strings"
	"testing"
)

func TestCalendarPayloadConformanceValidation(t *testing.T) {
	replace := func(old, new string) func([]byte) []byte {
		return func(data []byte) []byte {
			return []byte(strings.Replace(string(data), old, new, 1))
		}
	}
	tests := []struct {
		name   string
		mutate func([]byte) []byte
		want   string
	}{
		{name: "valid", mutate: func(data []byte) []byte { return data }},
		{name: "missing components", mutate: func(data []byte) []byte {
			start := strings.Index(string(data), "BEGIN:VEVENT")
			end := strings.Index(string(data), "END:VCALENDAR")
			return []byte(string(data)[:start] + string(data)[end:])
		}, want: "<C:valid-calendar-data/>"},
		{name: "missing uid", mutate: replace("UID:u\r\n", ""), want: "<C:valid-calendar-data/>"},
		{name: "missing dtstamp", mutate: replace("DTSTAMP:20260101T000000Z\r\n", ""), want: "<C:valid-calendar-data/>"},
		{name: "floating dtstamp", mutate: replace("DTSTAMP:20260101T000000Z", "DTSTAMP:20260101T000000"), want: "<C:valid-calendar-data/>"},
		{name: "date dtstamp", mutate: replace("DTSTAMP:20260101T000000Z", "DTSTAMP;VALUE=DATE:20260101"), want: "<C:valid-calendar-data/>"},
		{name: "bare lf", mutate: func(data []byte) []byte { return []byte(strings.ReplaceAll(string(data), "\r\n", "\n")) }, want: "<C:valid-calendar-data/>"},
		{name: "missing final crlf", mutate: func(data []byte) []byte { return []byte(strings.TrimSuffix(string(data), "\r\n")) }, want: "<C:valid-calendar-data/>"},
		{name: "empty fold", mutate: replace("UID:u\r\n", "UID:u\r\n \r\n"), want: "<C:valid-calendar-data/>"},
		{name: "date start datetime end", mutate: func(data []byte) []byte {
			data = replace("DTSTART:20260301T100000Z", "DTSTART;VALUE=DATE:20260301")(data)
			return data
		}, want: "<C:valid-calendar-data/>"},
		{name: "floating start utc end", mutate: replace("DTSTART:20260301T100000Z", "DTSTART:20260301T100000"), want: "<C:valid-calendar-data/>"},
		{name: "zero duration", mutate: replace("DTEND:20260301T110000Z\r\n", "DURATION:PT0S\r\n"), want: "<C:valid-calendar-data/>"},
		{name: "negative duration", mutate: replace("DTEND:20260301T110000Z\r\n", "DURATION:-P1D\r\n"), want: "<C:valid-calendar-data/>"},
		{name: "date duration time", mutate: func(data []byte) []byte {
			data = replace("DTSTART:20260301T100000Z", "DTSTART;VALUE=DATE:20260301")(data)
			return replace("DTEND:20260301T110000Z\r\n", "DURATION:PT1H\r\n")(data)
		}, want: "<C:valid-calendar-data/>"},
		{name: "positive signed duration", mutate: replace("DTEND:20260301T110000Z\r\n", "DURATION:+P1D\r\n")},
		{name: "week duration", mutate: replace("DTEND:20260301T110000Z\r\n", "DURATION:P1W\r\n")},
		{name: "rrule missing freq", mutate: func(data []byte) []byte { return ev("RRULE:COUNT=3\r\n") }, want: "<C:valid-calendar-data/>"},
		{name: "rrule duplicate freq", mutate: func(data []byte) []byte { return ev("RRULE:FREQ=DAILY;FREQ=WEEKLY;COUNT=3\r\n") }, want: "<C:valid-calendar-data/>"},
		{name: "rrule invalid freq", mutate: func(data []byte) []byte { return ev("RRULE:FREQ=SOMETIMES;COUNT=3\r\n") }, want: "<C:valid-calendar-data/>"},
		{name: "rrule zero count", mutate: func(data []byte) []byte { return ev("RRULE:FREQ=DAILY;COUNT=0\r\n") }, want: "<C:valid-calendar-data/>"},
		{name: "rrule negative interval", mutate: func(data []byte) []byte { return ev("RRULE:FREQ=DAILY;INTERVAL=-1;COUNT=3\r\n") }, want: "<C:valid-calendar-data/>"},
		{name: "rrule count until", mutate: func(data []byte) []byte { return ev("RRULE:FREQ=DAILY;COUNT=2;UNTIL=20260310T100000Z\r\n") }, want: "<C:valid-calendar-data/>"},
		{name: "rrule duplicate count", mutate: func(data []byte) []byte { return ev("RRULE:FREQ=DAILY;COUNT=2;COUNT=3\r\n") }, want: "<C:valid-calendar-data/>"},
		{name: "rrule malformed until", mutate: func(data []byte) []byte { return ev("RRULE:FREQ=DAILY;UNTIL=NOT_A_DATE\r\n") }, want: "<C:valid-calendar-data/>"},
		{name: "rrule floating until", mutate: func(data []byte) []byte { return ev("RRULE:FREQ=DAILY;UNTIL=20260310T100000\r\n") }, want: "<C:valid-calendar-data/>"},
		{name: "text trailing escape", mutate: replace("DTEND:20260301T110000Z\r\n", "SUMMARY:Trailing\\\r\nDTEND:20260301T110000Z\r\n"), want: "<C:valid-calendar-data/>"},
		{name: "text unknown escape", mutate: replace("DTEND:20260301T110000Z\r\n", "SUMMARY:Bad\\qEscape\r\nDTEND:20260301T110000Z\r\n"), want: "<C:valid-calendar-data/>"},
		{name: "text colon escape", mutate: replace("DTEND:20260301T110000Z\r\n", "SUMMARY:Bad\\:Colon\r\nDTEND:20260301T110000Z\r\n"), want: "<C:valid-calendar-data/>"},
		{name: "text unescaped comma", mutate: replace("DTEND:20260301T110000Z\r\n", "SUMMARY:Unescaped,comma\r\nDTEND:20260301T110000Z\r\n"), want: "<C:valid-calendar-data/>"},
		{name: "text unescaped semicolon", mutate: replace("DTEND:20260301T110000Z\r\n", "SUMMARY:Unescaped;semicolon\r\nDTEND:20260301T110000Z\r\n"), want: "<C:valid-calendar-data/>"},
		{name: "binary alphabet", mutate: replace("DTEND:20260301T110000Z\r\n", "ATTACH;ENCODING=BASE64;VALUE=BINARY:%%%\r\nDTEND:20260301T110000Z\r\n"), want: "<C:valid-calendar-data/>"},
		{name: "binary padding", mutate: replace("DTEND:20260301T110000Z\r\n", "ATTACH;ENCODING=BASE64;VALUE=BINARY:A===\r\nDTEND:20260301T110000Z\r\n"), want: "<C:valid-calendar-data/>"},
		{name: "binary length", mutate: replace("DTEND:20260301T110000Z\r\n", "ATTACH;ENCODING=BASE64;VALUE=BINARY:ABC\r\nDTEND:20260301T110000Z\r\n"), want: "<C:valid-calendar-data/>"},
		{name: "display missing description", mutate: replace("END:VEVENT", "BEGIN:VALARM\r\nACTION:DISPLAY\r\nTRIGGER:-PT15M\r\nEND:VALARM\r\nEND:VEVENT"), want: "<C:valid-calendar-data/>"},
		{name: "display duplicate description", mutate: replace("END:VEVENT", "BEGIN:VALARM\r\nACTION:DISPLAY\r\nDESCRIPTION:One\r\nDESCRIPTION:Two\r\nTRIGGER:-PT15M\r\nEND:VALARM\r\nEND:VEVENT"), want: "<C:valid-calendar-data/>"},
		{name: "display repeat without duration", mutate: replace("END:VEVENT", "BEGIN:VALARM\r\nACTION:DISPLAY\r\nDESCRIPTION:Reminder\r\nTRIGGER:-PT15M\r\nREPEAT:2\r\nEND:VALARM\r\nEND:VEVENT"), want: "<C:valid-calendar-data/>"},
		{name: "display absolute related", mutate: replace("END:VEVENT", "BEGIN:VALARM\r\nACTION:DISPLAY\r\nDESCRIPTION:Reminder\r\nTRIGGER;VALUE=DATE-TIME;RELATED=END:20260301T100000Z\r\nEND:VALARM\r\nEND:VEVENT"), want: "<C:valid-calendar-data/>"},
		{name: "display valid repeat zero", mutate: replace("END:VEVENT", "BEGIN:VALARM\r\nACTION:DISPLAY\r\nDESCRIPTION:Reminder\r\nTRIGGER:-PT15M\r\nDURATION:PT15M\r\nREPEAT:0\r\nEND:VALARM\r\nEND:VEVENT")},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			data := test.mutate(ev(""))
			if _, got := Calendar(data, []string{"VEVENT"}); got != test.want {
				t.Fatalf("Calendar() error = %q, want %q", got, test.want)
			}
		})
	}
}

func TestCalendarRecurrenceInstanceValidation(t *testing.T) {
	master := string(ev("RRULE:FREQ=DAILY;COUNT=3\r\n"))
	override := func(rid string) []byte {
		return []byte(strings.Replace(master, "END:VCALENDAR", "BEGIN:VEVENT\r\nUID:u\r\nDTSTAMP:20260101T000000Z\r\nRECURRENCE-ID:"+rid+"\r\nDTSTART:20260302T150000Z\r\nDTEND:20260302T160000Z\r\nEND:VEVENT\r\nEND:VCALENDAR", 1))
	}
	for _, rid := range []string{"20260304T100000Z", "20260228T100000Z", "20260302T110000Z", "20260302T100000"} {
		if _, got := Calendar(override(rid), []string{"VEVENT"}); got != "<C:valid-calendar-data/>" {
			t.Errorf("RECURRENCE-ID %s: got %q", rid, got)
		}
	}
	if _, got := Calendar(override("20260302T100000Z"), []string{"VEVENT"}); got != "" {
		t.Fatalf("valid override rejected: %s", got)
	}
}

func TestCardPayloadConformanceValidation(t *testing.T) {
	card := func(version, fn, photo string) []byte {
		return []byte("BEGIN:VCARD\r\nVERSION:" + version + "\r\nUID:c1\r\nFN:" + fn + "\r\nN:Family\\;West;Given;;;\r\n" + photo + "END:VCARD\r\n")
	}
	validPhoto3 := "PHOTO;ENCODING=b;TYPE=PNG:AAEC/w==\r\n"
	validPhoto4 := "PHOTO:data:image/png;base64,AAEC/w==\r\n"
	tests := []struct {
		name string
		data []byte
		want string
	}{
		{name: "valid 3", data: card("3.0", "Valid\\, Summary\\; West\\\\Path\\nSecond line", validPhoto3)},
		{name: "valid 4 semicolon", data: card("4.0", "Valid\\, Summary; West", validPhoto4)},
		{name: "bare lf", data: []byte(strings.ReplaceAll(string(card("3.0", "Bob", validPhoto3)), "\r\n", "\n")), want: "<A:valid-address-data/>"},
		{name: "empty fold", data: []byte(strings.Replace(string(card("4.0", "Bob", validPhoto4)), "\r\n", "\r\n \r\n", 1)), want: "<A:valid-address-data/>"},
		{name: "split utf8", data: []byte(strings.Replace(string(card("4.0", "Bob", validPhoto4)), "FN:Bob", "FN:caf\xc3\r\n \xa9", 1)), want: "<A:valid-address-data/>"},
		{name: "trailing escape", data: card("3.0", "Trailing\\", validPhoto3), want: "<A:valid-address-data/>"},
		{name: "unknown escape", data: card("3.0", "Bad\\qEscape", validPhoto3), want: "<A:valid-address-data/>"},
		{name: "colon escape", data: card("3.0", "Bad\\:Colon", validPhoto3), want: "<A:valid-address-data/>"},
		{name: "unescaped comma", data: card("3.0", "Unescaped,comma", validPhoto3), want: "<A:valid-address-data/>"},
		{name: "v3 unescaped semicolon", data: card("3.0", "Unescaped;semicolon", validPhoto3), want: "<A:valid-address-data/>"},
		{name: "v4 unescaped comma", data: card("4.0", "Unescaped,comma", validPhoto4), want: "<A:valid-address-data/>"},
		{name: "ORG escaped comma", data: []byte(strings.Replace(string(card("3.0", "Bob", validPhoto3)), "END:VCARD", "ORG:ABC\\, Inc.;Division\r\nEND:VCARD", 1))},
		{name: "ORG unescaped comma", data: []byte(strings.Replace(string(card("3.0", "Bob", validPhoto3)), "END:VCARD", "ORG:ABC, Inc.;Division\r\nEND:VCARD", 1)), want: "<A:valid-address-data/>"},
		{name: "v4 ORG unescaped comma", data: []byte(strings.Replace(string(card("4.0", "Bob", validPhoto4)), "END:VCARD", "ORG:ABC, Inc.;Division\r\nEND:VCARD", 1)), want: "<A:valid-address-data/>"},
		{name: "binary alphabet", data: card("3.0", "Bob", "PHOTO;ENCODING=b;TYPE=PNG:%%%\r\n"), want: "<A:valid-address-data/>"},
		{name: "binary padding", data: card("4.0", "Bob", "PHOTO:data:image/png;base64,A===\r\n"), want: "<A:valid-address-data/>"},
		{name: "binary length", data: card("4.0", "Bob", "PHOTO:data:image/png;base64,ABC\r\n"), want: "<A:valid-address-data/>"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, got := Card(test.data); got != test.want {
				t.Fatalf("Card() error = %q, want %q", got, test.want)
			}
		})
	}
}

func TestCardLanguageTagValidation(t *testing.T) {
	for _, value := range []string{"en", "en-US", "sr-Latn-RS", "de-CH-1901", "en-a-bbb-x-a-ccc", "x-local", "i-klingon", "zh-min-nan"} {
		if !validLanguageTag(value) {
			t.Errorf("valid language tag %q was rejected", value)
		}
	}
	for _, value := range []string{"", "en_US", "en--US", "x", "en-x", "en-a", "toolonggg", "en-US-"} {
		if validLanguageTag(value) {
			t.Errorf("invalid language tag %q was accepted", value)
		}
	}
	for _, version := range []string{"3.0", "4.0"} {
		base := "BEGIN:VCARD\r\nVERSION:" + version + "\r\nUID:c1\r\nFN:Alice\r\nN:Example;Alice;;;\r\n"
		for _, line := range []string{"NOTE;LANGUAGE=en_US:Valid text", "NOTE;LANGUAGE=en--US:Valid text"} {
			data := []byte(base + line + "\r\nEND:VCARD\r\n")
			if _, got := Card(data); got != "<A:valid-address-data/>" {
				t.Errorf("v%s %q: Card() error = %q", version, line, got)
			}
		}
		data := []byte(base + "NOTE;LANGUAGE=en-US:Valid text\r\nEND:VCARD\r\n")
		if _, got := Card(data); got != "" {
			t.Errorf("v%s valid LANGUAGE: Card() error = %q", version, got)
		}
	}
	data := []byte("BEGIN:VCARD\r\nVERSION:4.0\r\nUID:c1\r\nFN:Alice\r\nLANG;VALUE=language-tag:en_US\r\nEND:VCARD\r\n")
	if _, got := Card(data); got != "<A:valid-address-data/>" {
		t.Errorf("invalid LANG value: Card() error = %q", got)
	}
}

func TestCardTypeParameterValidation(t *testing.T) {
	for _, value := range []string{"work", "work,voice", "X-LOCAL", "work, voice"} {
		if !validCardTypeParameter(value) {
			t.Errorf("valid TYPE value %q was rejected", value)
		}
	}
	for _, value := range []string{"", "work image", "work,,voice", "work;voice"} {
		if validCardTypeParameter(value) {
			t.Errorf("invalid TYPE value %q was accepted", value)
		}
	}
	for _, version := range []string{"3.0", "4.0"} {
		base := "BEGIN:VCARD\r\nVERSION:" + version + "\r\nUID:c1\r\nFN:Alice\r\nN:Example;Alice;;;\r\n"
		data := []byte(base + "TEL;TYPE=work image:+1-555-0100\r\nEND:VCARD\r\n")
		if _, got := Card(data); got != "<A:valid-address-data/>" {
			t.Errorf("v%s invalid TYPE: Card() error = %q", version, got)
		}
		data = []byte(base + "TEL;TYPE=\"work,voice\":+1-555-0100\r\nEND:VCARD\r\n")
		if _, got := Card(data); got != "" {
			t.Errorf("v%s valid TYPE list: Card() error = %q", version, got)
		}
	}
}

func TestCardSemanticValidation(t *testing.T) {
	makeCard := func(version string, properties ...string) []byte {
		lines := []string{"BEGIN:VCARD", "VERSION:" + version, "UID:urn:uuid:3df403f4-5924-4bb7-b077-3c711d9eb34b", "FN:Alice Example", "N:Example;Alice;;;"}
		lines = append(lines, properties...)
		lines = append(lines, "END:VCARD")
		return []byte(strings.Join(lines, "\r\n") + "\r\n")
	}
	tests := []struct {
		name       string
		version    string
		properties []string
		valid      bool
	}{
		{name: "v3 date", version: "3.0", properties: []string{"BDAY:1996-04-15", "REV:1995-10-31T22:27:10Z"}, valid: true},
		{name: "v3 date time", version: "3.0", properties: []string{"BDAY;VALUE=date-time:1987-09-27T08:30:00-06:00", "REV;VALUE=date:1997-11-15"}, valid: true},
		{name: "v3 basic fraction", version: "3.0", properties: []string{"BDAY:19960415", "REV:19960811T123456,33Z"}, valid: true},
		{name: "v3 class and offset", version: "3.0", properties: []string{"CLASS:PUBLIC", "TZ:-06:00"}, valid: true},
		{name: "v3 bday type mismatch", version: "3.0", properties: []string{"BDAY;VALUE=date:1996-04-15T10:30:00Z"}},
		{name: "v3 bday calendar", version: "3.0", properties: []string{"BDAY:1996-02-30"}},
		{name: "v3 rev type mismatch", version: "3.0", properties: []string{"REV;VALUE=date:1995-10-31T22:27:10Z"}},
		{name: "v3 class token", version: "3.0", properties: []string{"CLASS:PUBLIC PRIVATE"}},
		{name: "v3 offset", version: "3.0", properties: []string{"TZ:-24:00"}},
		{name: "v4 complete", version: "4.0", properties: []string{"BDAY:19960415", "ANNIVERSARY:--0415", "REV:19951031T222710Z"}, valid: true},
		{name: "v4 reduced", version: "4.0", properties: []string{"BDAY;CALSCALE=gregorian:1985-04", "ANNIVERSARY:T102200-0800", "REV:19961022T140000-05"}, valid: true},
		{name: "v4 truncated", version: "4.0", properties: []string{"BDAY:---12", "ANNIVERSARY:--1022T1400", "REV:19961022T140000-0500"}, valid: true},
		{name: "v4 text", version: "4.0", properties: []string{"BDAY;VALUE=text;LANGUAGE=en:circa 1800", "ANNIVERSARY;VALUE=text;LANGUAGE=fr:vers 1900", "REV:19961022T140000"}, valid: true},
		{name: "v4 generic values", version: "4.0", properties: []string{"TZ;VALUE=utc-offset:-0500", "TEL;VALUE=uri:tel:+1-555-0100", "X-BOOLEAN;VALUE=boolean:True", "X-INTEGER;VALUE=integer:+0010", "X-FLOAT;VALUE=float:-0.0"}, valid: true},
		{name: "v4 bday extended", version: "4.0", properties: []string{"BDAY:1996-04-15"}},
		{name: "v4 bday reduced", version: "4.0", properties: []string{"BDAY:198504"}},
		{name: "v4 bday calendar", version: "4.0", properties: []string{"BDAY:19960230"}},
		{name: "v4 bday hour", version: "4.0", properties: []string{"BDAY:T2400"}},
		{name: "v4 bday fraction", version: "4.0", properties: []string{"BDAY:T102200.5"}},
		{name: "v4 anniversary expanded", version: "4.0", properties: []string{"ANNIVERSARY:+019960415"}},
		{name: "v4 rev reduced", version: "4.0", properties: []string{"REV:19961022T1400Z"}},
		{name: "v4 rev truncated", version: "4.0", properties: []string{"REV:--1022T140000Z"}},
		{name: "v4 rev offset", version: "4.0", properties: []string{"REV:19961022T140000+2460"}},
		{name: "v4 bday list", version: "4.0", properties: []string{"BDAY:19960415,19960416"}},
		{name: "v4 kind empty", version: "4.0", properties: []string{"KIND:"}},
		{name: "v4 kind token", version: "4.0", properties: []string{"KIND:individual group"}},
		{name: "v4 gender sex", version: "4.0", properties: []string{"GENDER:X"}},
		{name: "v4 gender fields", version: "4.0", properties: []string{"GENDER:M;identity;extra"}},
		{name: "v4 offset", version: "4.0", properties: []string{"TZ;VALUE=utc-offset:-2460"}},
		{name: "v4 tel uri", version: "4.0", properties: []string{"TEL;VALUE=uri:+1-555-0100"}},
		{name: "v4 boolean", version: "4.0", properties: []string{"X-BOOLEAN;VALUE=boolean:yes"}},
		{name: "v4 integer", version: "4.0", properties: []string{"X-INTEGER;VALUE=integer:1.5"}},
		{name: "v4 float", version: "4.0", properties: []string{"X-FLOAT;VALUE=float:1e3"}},
		{name: "v4 duplicate bday", version: "4.0", properties: []string{"BDAY:19960415", "BDAY:19960416"}},
		{name: "v4 duplicate anniversary", version: "4.0", properties: []string{"ANNIVERSARY:19960415", "ANNIVERSARY:19960416"}},
		{name: "v4 duplicate gender", version: "4.0", properties: []string{"GENDER:M", "GENDER:F"}},
		{name: "v4 duplicate rev", version: "4.0", properties: []string{"REV:19951031T222710Z", "REV:19961022T140000Z"}},
		{name: "v4 duplicate kind", version: "4.0", properties: []string{"KIND:individual", "KIND:group"}},
		{name: "v4 duplicate uid", version: "4.0", properties: []string{"UID:urn:uuid:d89c9c7a-2e1b-4832-82de-7e992d95faa5"}},
		{name: "v4 duplicate version", version: "4.0", properties: []string{"VERSION:4.0"}},
		{name: "v4 pref zero", version: "4.0", properties: []string{"TEL;PREF=0:+1-555-0100"}},
		{name: "v4 pref high", version: "4.0", properties: []string{"TEL;PREF=101:+1-555-0100"}},
		{name: "v4 clientpidmap structure", version: "4.0", properties: []string{"CLIENTPIDMAP:1"}},
		{name: "v4 clientpidmap zero", version: "4.0", properties: []string{"CLIENTPIDMAP:0;urn:uuid:3df403f4-5924-4bb7-b077-3c711d9eb34b"}},
		{name: "v4 pid without map", version: "4.0", properties: []string{"TEL;PID=9.1:+1-555-0100"}},
		{name: "v4 pid zero", version: "4.0", properties: []string{"TEL;PID=1.0:+1-555-0100", "CLIENTPIDMAP:1;urn:uuid:3df403f4-5924-4bb7-b077-3c711d9eb34b"}},
		{name: "v4 clientpidmap pid", version: "4.0", properties: []string{"CLIENTPIDMAP;PID=1.1:1;urn:uuid:3df403f4-5924-4bb7-b077-3c711d9eb34b"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, got := Card(makeCard(test.version, test.properties...))
			if test.valid && got != "" || !test.valid && got != "<A:valid-address-data/>" {
				t.Fatalf("Card() error = %q, valid = %v", got, test.valid)
			}
		})
	}
}

func TestCardSemanticCardinalityAndParameters(t *testing.T) {
	valid := []byte("BEGIN:VCARD\r\nVERSION:4.0\r\nUID:urn:uuid:3df403f4-5924-4bb7-b077-3c711d9eb34b\r\nFN;LANGUAGE=en:Alice\r\nFN;LANGUAGE=fr:Alice\r\nN;ALTID=name;LANGUAGE=en;SORT-AS=\"Example,Alice\":Example;Alice;;;\r\nN;ALTID=name;LANGUAGE=fr:Example;Alice;;;\r\nTEL;PREF=1;PID=1.1;VALUE=uri:tel:+1-555-0100\r\nEMAIL;PID=2.1:alice@example.com\r\nCLIENTPIDMAP:1;urn:uuid:3df403f4-5924-4bb7-b077-3c711d9eb34b\r\nCLIENTPIDMAP:2;urn:uuid:d89c9c7a-2e1b-4832-82de-7e992d95faa5\r\nEND:VCARD\r\n")
	if _, got := Card(valid); got != "" {
		t.Fatalf("valid alternatives and PID maps rejected: %q", got)
	}
	for _, test := range []struct {
		name string
		body string
	}{
		{name: "version moved", body: "BEGIN:VCARD\r\nUID:urn:uuid:3df403f4-5924-4bb7-b077-3c711d9eb34b\r\nVERSION:4.0\r\nFN:Alice\r\nEND:VCARD\r\n"},
		{name: "duplicate n altid", body: "BEGIN:VCARD\r\nVERSION:4.0\r\nUID:urn:uuid:3df403f4-5924-4bb7-b077-3c711d9eb34b\r\nFN:Alice\r\nN;ALTID=one:Example;Alice;;;\r\nN;ALTID=two:Other;Alice;;;\r\nEND:VCARD\r\n"},
		{name: "pref on n", body: "BEGIN:VCARD\r\nVERSION:4.0\r\nUID:urn:uuid:3df403f4-5924-4bb7-b077-3c711d9eb34b\r\nFN:Alice\r\nN;PREF=1:Example;Alice;;;\r\nEND:VCARD\r\n"},
		{name: "pid on n", body: "BEGIN:VCARD\r\nVERSION:4.0\r\nUID:urn:uuid:3df403f4-5924-4bb7-b077-3c711d9eb34b\r\nFN:Alice\r\nN;PID=1.1:Example;Alice;;;\r\nCLIENTPIDMAP:1;urn:uuid:3df403f4-5924-4bb7-b077-3c711d9eb34b\r\nEND:VCARD\r\n"},
		{name: "sort as count", body: "BEGIN:VCARD\r\nVERSION:4.0\r\nUID:urn:uuid:3df403f4-5924-4bb7-b077-3c711d9eb34b\r\nFN:Alice\r\nN;SORT-AS=\"a,b,c,d,e,f\":Example;Alice;;;\r\nEND:VCARD\r\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, got := Card([]byte(test.body)); got != "<A:valid-address-data/>" {
				t.Fatalf("Card() error = %q", got)
			}
		})
	}
	for _, kind := range []string{"individual", "group", "org", "location", "x-local", "caldavtest-unregistered"} {
		body := "BEGIN:VCARD\r\nVERSION:4.0\r\nUID:urn:uuid:3df403f4-5924-4bb7-b077-3c711d9eb34b\r\nFN:Alice\r\nKIND:" + kind + "\r\nEND:VCARD\r\n"
		if _, got := Card([]byte(body)); got != "" {
			t.Errorf("valid KIND %q rejected: %q", kind, got)
		}
	}
	for _, gender := range []string{"M", "F", "O", "N", "U", "", "m", ";it's complicated"} {
		body := "BEGIN:VCARD\r\nVERSION:4.0\r\nUID:urn:uuid:3df403f4-5924-4bb7-b077-3c711d9eb34b\r\nFN:Alice\r\nGENDER:" + gender + "\r\nEND:VCARD\r\n"
		if _, got := Card([]byte(body)); got != "" {
			t.Errorf("valid GENDER %q rejected: %q", gender, got)
		}
	}
}
