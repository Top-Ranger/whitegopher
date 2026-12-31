package dav_test

import (
	"strings"
	"testing"
)

func TestSharedCopyMovePerUserData(t *testing.T) {
	e := newSchedEnv(t, nil)
	a, b := e.alice, e.bob
	ownerAlarm := "BEGIN:VALARM\r\nACTION:DISPLAY\r\nTRIGGER:-PT5M\r\nDESCRIPTION:Owner alarm\r\nEND:VALARM\r\n"
	bobAlarm := "BEGIN:VALARM\r\nACTION:DISPLAY\r\nTRIGGER:-PT10M\r\nDESCRIPTION:Bob alarm\r\nEND:VALARM\r\n"
	destinationAlarm := "BEGIN:VALARM\r\nACTION:DISPLAY\r\nTRIGGER:-PT15M\r\nDESCRIPTION:Bob destination alarm\r\nEND:VALARM\r\n"
	source := "/dav/calendars/alice/main/shared-copy.ics"
	st, body, _ := a.req("PUT", source, event("shared-copy", "Owner summary", "20260310T100000Z", "20260310T110000Z", "TRANSP:OPAQUE\r\n"+ownerAlarm))
	expect(t, st, 201, body)
	st, body, _ = a.req("POST", "/dav/calendars/alice/main/", shareBody("set", "mailto:bob@example.com", "<CS:read-write/>"), "Content-Type", "application/xml")
	expect(t, st, 200, body)

	shareeSource := "/dav/calendars/bob/main/shared-copy.ics"
	_, projected, _ := b.req("GET", shareeSource, "")
	lacks(t, projected, "Owner alarm", "TRANSP:OPAQUE")
	private := strings.Replace(projected, "END:VEVENT", "TRANSP:TRANSPARENT\r\n"+bobAlarm+"END:VEVENT", 1)
	st, body, _ = b.req("PUT", shareeSource, private)
	expect(t, st, 204, body)
	st, body, _ = b.req("MKCALENDAR", "/dav/calendars/bob/personal/", "")
	expect(t, st, 201, body)
	st, body, _ = b.req("COPY", shareeSource, "", "Destination", "/dav/calendars/bob/personal/copy.ics")
	expect(t, st, 201, body)
	_, copied, _ := b.req("GET", "/dav/calendars/bob/personal/copy.ics", "")
	has(t, copied, "SUMMARY:Owner summary", "TRANSP:TRANSPARENT", "Bob alarm")
	lacks(t, copied, "Owner alarm", "TRANSP:OPAQUE")

	st, body, _ = a.req("MKCALENDAR", "/dav/calendars/alice/destination/", "")
	expect(t, st, 201, body)
	destination := "/dav/calendars/alice/destination/shared-copy.ics"
	st, body, _ = a.req("PUT", destination, event("shared-copy", "Old shared", "20260310T100000Z", "20260310T110000Z", ""))
	expect(t, st, 201, body)
	st, body, _ = a.req("POST", "/dav/calendars/alice/destination/", shareBody("set", "mailto:bob@example.com", "<CS:read-write/>"), "Content-Type", "application/xml")
	expect(t, st, 200, body)
	shareeDestination := "/dav/calendars/bob/destination/shared-copy.ics"
	_, projected, _ = b.req("GET", shareeDestination, "")
	private = strings.Replace(projected, "END:VEVENT", "TRANSP:TRANSPARENT\r\n"+destinationAlarm+"END:VEVENT", 1)
	st, body, _ = b.req("PUT", shareeDestination, private)
	expect(t, st, 204, body)
	st, body, _ = a.req("COPY", source, "", "Destination", destination)
	expect(t, st, 204, body)
	_, copied, _ = b.req("GET", shareeDestination, "")
	has(t, copied, "SUMMARY:Owner summary", "TRANSP:TRANSPARENT", "Bob destination alarm")
	lacks(t, copied, "SUMMARY:Old shared", "Owner alarm", "TRANSP:OPAQUE")

	moved := "/dav/calendars/alice/main/moved.ics"
	st, body, _ = a.req("MOVE", source, "", "Destination", moved)
	expect(t, st, 201, body)
	st, body, _ = a.req("GET", source, "")
	expect(t, st, 404, body)
	_, ownerMoved, _ := a.req("GET", moved, "")
	has(t, ownerMoved, "SUMMARY:Owner summary", "TRANSP:OPAQUE", "Owner alarm")
	_, shareeMoved, _ := b.req("GET", "/dav/calendars/bob/main/moved.ics", "")
	has(t, shareeMoved, "SUMMARY:Owner summary", "TRANSP:TRANSPARENT", "Bob alarm")
	lacks(t, shareeMoved, "Owner alarm", "TRANSP:OPAQUE", "Bob destination alarm")

	st, body, _ = a.req("MKCALENDAR", "/dav/calendars/alice/archive/", "")
	expect(t, st, 201, body)
	st, body, _ = a.req("POST", "/dav/calendars/alice/archive/", shareBody("set", "mailto:bob@example.com", "<CS:read-write/>"), "Content-Type", "application/xml")
	expect(t, st, 200, body)
	archived := "/dav/calendars/alice/archive/shared-copy.ics"
	st, body, _ = a.req("MOVE", destination, "", "Destination", archived)
	expect(t, st, 201, body)
	st, body, _ = b.req("GET", shareeDestination, "")
	expect(t, st, 404, body)
	_, shareeArchived, _ := b.req("GET", "/dav/calendars/bob/archive/shared-copy.ics", "")
	has(t, shareeArchived, "SUMMARY:Owner summary", "TRANSP:TRANSPARENT", "Bob destination alarm")
	lacks(t, shareeArchived, "Owner alarm", "TRANSP:OPAQUE", "Bob alarm")
}
