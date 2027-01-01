package dav_test

import (
	"strings"
	"testing"
)

func attendeeDTSTAMPBody(uid, organizer, attendee, stamp string) string {
	body := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VEVENT\r\nUID:" + uid + "\r\n"
	if stamp != "" {
		body += "DTSTAMP:" + stamp + "\r\n"
	}
	return body + "DTSTART:20260302T100000Z\r\nDTEND:20260302T110000Z\r\nSUMMARY:Attendee timestamp\r\nORGANIZER:" + organizer + "\r\nATTENDEE:" + attendee + "\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
}

func TestAttendeeMayRemoveDTSTAMP(t *testing.T) {
	e := newSchedEnv(t, nil)
	a := e.alice
	path := "/dav/calendars/alice/main/attendee-dtstamp.ics"
	body := attendeeDTSTAMPBody("attendee-dtstamp", "mailto:bob@example.com", "mailto:alice@example.com", "20260101T000000Z")
	st, response, _ := a.req("PUT", path, body)
	expect(t, st, 201, response)
	without := strings.Replace(body, "DTSTAMP:20260101T000000Z\r\n", "", 1)
	st, response, _ = a.req("PUT", path, without)
	expect(t, st, 204, response)
	_, stored, _ := a.req("GET", path, "")
	lacks(t, stored, "DTSTAMP:")
	added := strings.Replace(without, "UID:attendee-dtstamp\r\n", "UID:attendee-dtstamp\r\nDTSTAMP:20260102T000000Z\r\n", 1)
	st, response, _ = a.req("PUT", path, added)
	expect(t, st, 204, response)
	_, stored, _ = a.req("GET", path, "")
	has(t, stored, "DTSTAMP:20260102T000000Z")

	plain := attendeeDTSTAMPBody("plain-dtstamp", "mailto:alice@example.com", "mailto:bob@example.com", "")
	st, response, _ = a.req("PUT", "/dav/calendars/alice/main/plain-dtstamp.ics", plain)
	expect(t, st, 403, response)
	organizerPath := "/dav/calendars/alice/main/organizer-dtstamp.ics"
	organizer := attendeeDTSTAMPBody("organizer-dtstamp", "mailto:alice@example.com", "mailto:bob@example.com", "20260101T000000Z")
	st, response, _ = a.req("PUT", organizerPath, organizer)
	expect(t, st, 201, response)
	organizer = strings.Replace(organizer, "DTSTAMP:20260101T000000Z\r\n", "", 1)
	st, response, _ = a.req("PUT", organizerPath, organizer)
	expect(t, st, 403, response)
}
