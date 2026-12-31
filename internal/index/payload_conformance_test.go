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
