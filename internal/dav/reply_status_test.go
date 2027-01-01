package dav_test

import (
	"strings"
	"testing"
)

func TestToDoReplyPreservesPriorityAndRecordsStatus(t *testing.T) {
	e := newSchedEnv(t, nil)
	a, b := e.alice, e.bob
	organizerPath := "/dav/calendars/alice/main/todo-reply.ics"
	attendeePath := "/dav/calendars/bob/bobcal/todo-reply.ics"
	body := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VTODO\r\n" +
		"UID:todo-reply\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260302T100000Z\r\nDUE:20260302T110000Z\r\n" +
		"PRIORITY:5\r\nSUMMARY:Reply status\r\nSEQUENCE:0\r\nORGANIZER;CN=Alice:mailto:alice@example.com\r\n" + bobAtt + "\r\nEND:VTODO\r\nEND:VCALENDAR\r\n"
	st, response, _ := a.req("PUT", organizerPath, body)
	expect(t, st, 201, response)
	_, attendee, _ := b.req("GET", attendeePath, "")
	accepted := strings.Replace(unfold(attendee), "PARTSTAT=NEEDS-ACTION", "PARTSTAT=ACCEPTED", 1)
	if accepted == unfold(attendee) {
		t.Fatal("attendee fixture did not change PARTSTAT")
	}
	st, response, _ = b.req("PUT", attendeePath, accepted)
	expect(t, st, 204, response)
	_, organizer, _ := a.req("GET", organizerPath, "")
	has(t, unfold(organizer), "PARTSTAT=ACCEPTED")
	_, attendee, _ = b.req("GET", attendeePath, "")
	has(t, unfold(attendee), "SCHEDULE-STATUS=1.2:mailto:alice@example.com")
}
