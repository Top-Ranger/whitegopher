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
