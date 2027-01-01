package dav

import (
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestXMLSafeCalendarDataPreservesSplitUTF8(t *testing.T) {
	logical := []byte("SUMMARY:" + strings.Repeat("x", 70) + "🙂, Room\\; West\\\\Path\\nSecond line")
	split := bytes.Index(logical, []byte("🙂")) + 1
	physical := append([]byte(nil), logical[:split]...)
	physical = append(physical, '\r', '\n', ' ')
	physical = append(physical, logical[split:]...)
	physical = append(physical, '\r', '\n')
	if utf8.Valid(physical) {
		t.Fatal("fixture does not split a UTF-8 encoding")
	}
	safe := xmlSafeCalendarData(physical)
	if !utf8.Valid(safe) {
		t.Fatal("XML calendar data is not valid UTF-8")
	}
	unfolded := bytes.ReplaceAll(safe, []byte("\r\n "), nil)
	unfolded = bytes.ReplaceAll(unfolded, []byte("\r\n\t"), nil)
	want := append(append([]byte(nil), logical...), '\r', '\n')
	if !bytes.Equal(unfolded, want) {
		t.Fatalf("logical data changed\n got: %q\nwant: %q", unfolded, want)
	}
}
