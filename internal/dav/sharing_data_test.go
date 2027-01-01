package dav

import (
	"strings"
	"testing"

	"github.com/Top-Ranger/whitegopher/internal/index"
)

func TestSharingPrivateOnlyControl(t *testing.T) {
	baseline := []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\nBEGIN:VEVENT\r\nUID:control\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nDTEND:20260202T100000Z\r\nSUMMARY:Shared summary\r\nLOCATION:Old location\r\nDESCRIPTION:Old description\r\nCATEGORIES:ONE\r\nTRANSP:OPAQUE\r\nBEGIN:VALARM\r\nACTION:DISPLAY\r\nDESCRIPTION:Owner private alarm\r\nTRIGGER:-PT15M\r\nEND:VALARM\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
	projected, err := stripSharingPrivateData(baseline)
	if err != nil {
		t.Fatal(err)
	}
	control := []byte(strings.Replace(string(projected), "END:VEVENT", "TRANSP:TRANSPARENT\r\nBEGIN:VALARM\r\nACTION:DISPLAY\r\nDESCRIPTION:Sharee private alarm\r\nTRIGGER:-PT15M\r\nEND:VALARM\r\nEND:VEVENT", 1))
	if _, bad := index.Calendar(control, []string{"VEVENT"}); bad != "" {
		t.Fatalf("valid private control rejected: %s\n%s", bad, control)
	}
	if !sharedCalendarDataEqual(projected, control) {
		t.Fatalf("private-only control classified as shared:\nprojected:\n%s\ncontrol:\n%s", projected, control)
	}
}

func TestSharingPrivateProjectionRoundTrip(t *testing.T) {
	original := []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VEVENT\r\nUID:private\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260310T100000Z\r\nDTEND:20260310T110000Z\r\nSUMMARY:Private\r\nSEQUENCE:0\r\nORGANIZER;CN=Alice:mailto:alice@example.com\r\nTRANSP:OPAQUE\r\nBEGIN:VALARM\r\nACTION:DISPLAY\r\nTRIGGER:-PT5M\r\nDESCRIPTION:Private alarm\r\nEND:VALARM\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
	projected, err := stripSharingPrivateData(original)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(projected), "TRANSP:") || strings.Contains(string(projected), "VALARM") {
		t.Fatalf("private data leaked in projection:\n%s", projected)
	}
	if !strings.Contains(string(projected), "SUMMARY:Private") {
		t.Fatalf("shared data lost in projection:\n%s", projected)
	}
	again, err := stripSharingPrivateData(projected)
	if err != nil {
		t.Fatalf("second projection: %v\n%s", err, projected)
	}
	if _, err := index.Parse(again); err != nil {
		t.Fatalf("projected data does not parse: %v\n%s", err, again)
	}
	merged, err := mergeSharingPrivate(projected, original)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(merged), "TRANSP:OPAQUE") || !strings.Contains(string(merged), "BEGIN:VALARM") {
		t.Fatalf("private data not restored:\n%s", merged)
	}
}
