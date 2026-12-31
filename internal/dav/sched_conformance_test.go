package dav_test

import (
	"strings"
	"testing"

	"github.com/Top-Ranger/whitegopher/internal/store"
)

// fbRequest builds a free-busy REQUEST body for the outbox.
func fbRequest(uid, organizer, attendee string) string {
	return "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nMETHOD:REQUEST\r\nBEGIN:VFREEBUSY\r\nUID:" + uid +
		"\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T000000Z\r\nDTEND:20260203T000000Z\r\nORGANIZER:" + organizer +
		"\r\nATTENDEE:" + attendee + "\r\nEND:VFREEBUSY\r\nEND:VCALENDAR\r\n"
}

func TestOutboxFreeBusyValidation(t *testing.T) {
	e := newSchedEnv(t, nil)
	a := e.alice
	post := func(body string) (int, string) {
		st, b, _ := a.req("POST", "/dav/calendars/alice/outbox/", body, "Content-Type", "text/calendar")
		return st, b
	}
	base := fbRequest("fb-1", "mailto:alice@example.com", "mailto:bob@example.com")
	// The valid control is accepted.
	st, b := post(base)
	expect(t, st, 200, b)
	has(t, b, "schedule-response", "METHOD:REPLY")
	bad := map[string]string{
		"missing METHOD":           strings.Replace(base, "METHOD:REQUEST\r\n", "", 1),
		"duplicate METHOD":         strings.Replace(base, "METHOD:REQUEST\r\n", "METHOD:REQUEST\r\nMETHOD:REQUEST\r\n", 1),
		"wrong METHOD":             strings.Replace(base, "METHOD:REQUEST", "METHOD:PUBLISH", 1),
		"wrong component":          strings.ReplaceAll(strings.ReplaceAll(base, "BEGIN:VFREEBUSY", "BEGIN:VEVENT"), "END:VFREEBUSY", "END:VEVENT"),
		"missing UID":              strings.Replace(base, "UID:fb-1\r\n", "", 1),
		"duplicate UID":            strings.Replace(base, "UID:fb-1\r\n", "UID:fb-1\r\nUID:fb-1\r\n", 1),
		"missing DTSTAMP":          strings.Replace(base, "DTSTAMP:20260101T000000Z\r\n", "", 1),
		"missing DTSTART":          strings.Replace(base, "DTSTART:20260202T000000Z\r\n", "", 1),
		"floating DTSTART":         strings.Replace(base, "DTSTART:20260202T000000Z", "DTSTART:20260202T000000", 1),
		"missing DTEND":            strings.Replace(base, "DTEND:20260203T000000Z\r\n", "", 1),
		"DATE DTEND":               strings.Replace(base, "DTEND:20260203T000000Z", "DTEND:20260203", 1),
		"missing ORGANIZER":        strings.Replace(base, "ORGANIZER:mailto:alice@example.com\r\n", "", 1),
		"missing ATTENDEE":         strings.Replace(base, "ATTENDEE:mailto:bob@example.com\r\n", "", 1),
		"forbidden FREEBUSY":       strings.Replace(base, "END:VFREEBUSY", "FREEBUSY:20260202T090000Z/20260202T100000Z\r\nEND:VFREEBUSY", 1),
		"forbidden DURATION":       strings.Replace(base, "END:VFREEBUSY", "DURATION:PT1H\r\nEND:VFREEBUSY", 1),
		"forbidden URL":            strings.Replace(base, "END:VFREEBUSY", "URL:https://example.test/x\r\nEND:VFREEBUSY", 1),
		"forbidden REQUEST-STATUS": strings.Replace(base, "END:VFREEBUSY", "REQUEST-STATUS:2.0;Success\r\nEND:VFREEBUSY", 1),
		"forbidden VALARM":         strings.Replace(base, "END:VFREEBUSY", "BEGIN:VALARM\r\nACTION:DISPLAY\r\nTRIGGER:-PT15M\r\nEND:VALARM\r\nEND:VFREEBUSY", 1),
		"multiple VFREEBUSY":       strings.Replace(base, "END:VCALENDAR", "BEGIN:VFREEBUSY\r\nUID:fb-2\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T000000Z\r\nDTEND:20260203T000000Z\r\nORGANIZER:mailto:alice@example.com\r\nATTENDEE:mailto:bob@example.com\r\nEND:VFREEBUSY\r\nEND:VCALENDAR", 1),
	}
	for name, body := range bad {
		st, b = post(body)
		if st != 400 {
			t.Errorf("%s: status %d, want 400; body: %s", name, st, b)
			continue
		}
		if !strings.Contains(b, "valid-scheduling-message") {
			t.Errorf("%s: missing valid-scheduling-message in %s", name, b)
		}
	}
	// A duplicate CONTACT is refused too.
	st, b = post(strings.Replace(base, "END:VFREEBUSY", "CONTACT:mailto:a@example.com\r\nCONTACT:mailto:b@example.com\r\nEND:VFREEBUSY", 1))
	expect(t, st, 400, b)
	// An organizer that is not the poster fails valid-organizer (403).
	st, b = post(fbRequest("fb-2", "mailto:bob@example.com", "mailto:alice@example.com"))
	expect(t, st, 403, b)
	has(t, b, "valid-organizer")
	// A VEVENT REQUEST without SUMMARY is invalid (RFC 5546 3.2.1).
	st, b = post("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nMETHOD:REQUEST\r\nBEGIN:VEVENT\r\nUID:v1\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nDTEND:20260202T100000Z\r\nORGANIZER:mailto:alice@example.com\r\nATTENDEE:mailto:bob@example.com\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
	expect(t, st, 400, b)
	has(t, b, "valid-scheduling-message")
	// RFC 5545 3.7.3/3.7.4: PRODID and VERSION must each appear exactly once.
	for name, body := range map[string]string{
		"missing PRODID":    strings.Replace(base, "PRODID:-//t//EN\r\n", "", 1),
		"duplicate PRODID":  strings.Replace(base, "PRODID:-//t//EN\r\n", "PRODID:-//t//EN\r\nPRODID:-//t2//EN\r\n", 1),
		"missing VERSION":   strings.Replace(base, "VERSION:2.0\r\n", "", 1),
		"duplicate VERSION": strings.Replace(base, "VERSION:2.0\r\n", "VERSION:2.0\r\nVERSION:2.0\r\n", 1),
		"wrong VERSION":     strings.Replace(base, "VERSION:2.0\r\n", "VERSION:1.0\r\n", 1),
	} {
		st, b = post(body)
		if st != 400 {
			t.Errorf("%s: status %d, want 400; body: %s", name, st, b)
			continue
		}
		if !strings.Contains(b, "valid-scheduling-message") {
			t.Errorf("%s: missing valid-scheduling-message in %s", name, b)
		}
	}
}

func TestSchedulingObjectConsistency(t *testing.T) {
	e := newSchedEnv(t, nil)
	a := e.alice
	recurring := func(masterOrg, overrideOrg, masterAtt, overrideAtt string) string {
		return "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\n" +
			"BEGIN:VEVENT\r\nUID:rec-1\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nDTEND:20260202T100000Z\r\n" + masterOrg + "\r\n" + masterAtt + "\r\nRRULE:FREQ=DAILY;COUNT=3\r\nSUMMARY:Master\r\nEND:VEVENT\r\n" +
			"BEGIN:VEVENT\r\nUID:rec-1\r\nRECURRENCE-ID:20260203T090000Z\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260203T090000Z\r\nDTEND:20260203T100000Z\r\n" + overrideOrg + "\r\n" + overrideAtt + "\r\nSUMMARY:Override\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	}
	org := "ORGANIZER:mailto:alice@example.com"
	otherOrg := "ORGANIZER:mailto:other@example.com"
	att := "ATTENDEE:mailto:bob@example.com"
	// RFC 6638 3.2.4.2: differing ORGANIZER values are refused.
	st, b, _ := a.req("PUT", "/dav/calendars/alice/main/rec.ics", recurring(org, otherOrg, att, att))
	expect(t, st, 403, b)
	has(t, b, "same-organizer-in-all-components")
	// RFC 6638 7.1: SCHEDULE-AGENT must agree across components.
	st, b, _ = a.req("PUT", "/dav/calendars/alice/main/rec.ics", recurring(
		"ORGANIZER;SCHEDULE-AGENT=SERVER:mailto:alice@example.com",
		"ORGANIZER;SCHEDULE-AGENT=CLIENT:mailto:alice@example.com", att, att))
	expect(t, st, 403, b)
	has(t, b, "valid-calendar-data")
	st, b, _ = a.req("PUT", "/dav/calendars/alice/main/rec.ics", recurring(org, org,
		"ATTENDEE;SCHEDULE-AGENT=SERVER:mailto:bob@example.com",
		"ATTENDEE;SCHEDULE-AGENT=CLIENT:mailto:bob@example.com"))
	expect(t, st, 403, b)
	has(t, b, "valid-calendar-data")
	// Consistent objects are accepted.
	st, b, _ = a.req("PUT", "/dav/calendars/alice/main/rec.ics", recurring(org, org, att, att))
	expect(t, st, 201, b)
}

func TestOutgoingMessagesStripSchedulingParams(t *testing.T) {
	e := newSchedEnv(t, nil)
	a, b := e.alice, e.bob
	body := strings.Replace(invite("strip", "Planning", "0", "", bobAtt),
		"ORGANIZER;CN=Alice:mailto:alice@example.com",
		"ORGANIZER;SCHEDULE-AGENT=SERVER;CN=Alice:mailto:alice@example.com", 1)
	body = strings.Replace(body, bobAtt, "ATTENDEE;SCHEDULE-AGENT=SERVER;SCHEDULE-FORCE-SEND=REQUEST;CN=Bob;PARTSTAT=NEEDS-ACTION;RSVP=TRUE:mailto:bob@example.com", 1)
	st, resp, _ := a.req("PUT", "/dav/calendars/alice/main/strip.ics", body)
	expect(t, st, 201, resp)
	// The stored source keeps SCHEDULE-AGENT but the consumed
	// SCHEDULE-FORCE-SEND is removed (RFC 6638 7.2).
	_, stored, _ := a.req("GET", "/dav/calendars/alice/main/strip.ics", "")
	has(t, stored, "SCHEDULE-AGENT=SERVER")
	lacks(t, stored, "SCHEDULE-FORCE-SEND")
	// The delivered message carries no scheduling parameters (RFC 6638 7.1).
	st, inbox, _ := b.req("PROPFIND", "/dav/calendars/bob/inbox/", `<propfind xmlns="DAV:"><prop><getetag/></prop></propfind>`, "Depth", "1")
	expect(t, st, 207, inbox)
	var msg string
	for _, h := range hrefs(inbox) {
		if strings.HasSuffix(h, ".ics") {
			_, msg, _ = b.req("GET", h, "")
		}
	}
	has(t, msg, "METHOD:REQUEST")
	lacks(t, msg, "SCHEDULE-AGENT", "SCHEDULE-STATUS", "SCHEDULE-FORCE-SEND")
}

func TestInboxMessagesAppendOnly(t *testing.T) {
	e := newSchedEnv(t, nil)
	a, b := e.alice, e.bob
	st, resp, _ := a.req("PUT", "/dav/calendars/alice/main/app.ics", invite("app", "One", "0", "", bobAtt))
	expect(t, st, 201, resp)
	st, resp, _ = a.req("PUT", "/dav/calendars/alice/main/app.ics", invite("app", "Two", "1", "", bobAtt))
	expect(t, st, 204, resp)
	st, inbox, _ := b.req("PROPFIND", "/dav/calendars/bob/inbox/", `<propfind xmlns="DAV:"><prop><getetag/></prop></propfind>`, "Depth", "1")
	expect(t, st, 207, inbox)
	var messages []string
	for _, h := range hrefs(inbox) {
		if strings.HasSuffix(h, ".ics") {
			messages = append(messages, h)
		}
	}
	if len(messages) != 2 {
		t.Fatalf("inbox messages = %v, want two appended messages", messages)
	}
	var summaries []string
	for _, h := range messages {
		_, m, _ := b.req("GET", h, "")
		if strings.Contains(m, "SUMMARY:One") {
			summaries = append(summaries, "One")
		}
		if strings.Contains(m, "SUMMARY:Two") {
			summaries = append(summaries, "Two")
		}
	}
	if len(summaries) != 2 {
		t.Fatalf("delivered summaries = %v, want both One and Two preserved", summaries)
	}
}

func TestForceSend(t *testing.T) {
	e := newSchedEnv(t, nil)
	a, b := e.alice, e.bob
	// An insignificant change (title only) normally sends nothing new to an
	// already-invited local attendee... it does update local copies, so use
	// the message count to observe the force.
	st, resp, _ := a.req("PUT", "/dav/calendars/alice/main/fs.ics", invite("fs", "One", "0", "", bobAtt))
	expect(t, st, 201, resp)
	count := func() int {
		st, inbox, _ := b.req("PROPFIND", "/dav/calendars/bob/inbox/", `<propfind xmlns="DAV:"><prop><getetag/></prop></propfind>`, "Depth", "1")
		expect(t, st, 207, inbox)
		n := 0
		for _, h := range hrefs(inbox) {
			if strings.HasSuffix(h, ".ics") {
				n++
			}
		}
		return n
	}
	before := count()
	// SCHEDULE-FORCE-SEND=REQUEST forces a new invitation for an
	// insignificant change (RFC 6638 7.2).
	forced := strings.Replace(invite("fs", "One", "0", "", bobAtt), bobAtt,
		"ATTENDEE;SCHEDULE-FORCE-SEND=REQUEST;CN=Bob;PARTSTAT=NEEDS-ACTION;RSVP=TRUE:mailto:bob@example.com", 1)
	st, resp, _ = a.req("PUT", "/dav/calendars/alice/main/fs.ics", forced)
	expect(t, st, 204, resp)
	if after := count(); after != before+1 {
		t.Fatalf("forced REQUEST delivered %d new messages, want 1", after-before)
	}
	_, stored, _ := a.req("GET", "/dav/calendars/alice/main/fs.ics", "")
	lacks(t, stored, "SCHEDULE-FORCE-SEND")
	// An unknown force-send token is ignored and reported with 2.3.
	unknown := strings.Replace(invite("fs", "One", "0", "", bobAtt), bobAtt,
		"ATTENDEE;SCHEDULE-FORCE-SEND=X-UNKNOWN;CN=Bob;PARTSTAT=NEEDS-ACTION;RSVP=TRUE:mailto:bob@example.com", 1)
	st, resp, _ = a.req("PUT", "/dav/calendars/alice/main/fs.ics", unknown)
	expect(t, st, 204, resp)
	_, stored, _ = a.req("GET", "/dav/calendars/alice/main/fs.ics", "")
	lacks(t, stored, "SCHEDULE-FORCE-SEND")
	has(t, stored, "SCHEDULE-STATUS=2.3")
	// Attendee side: ORGANIZER;SCHEDULE-FORCE-SEND=REPLY forces a reply.
	mine := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VEVENT\r\nUID:fsr\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260310T100000Z\r\nDTEND:20260310T110000Z\r\nSUMMARY:Reply\r\n" +
		"ORGANIZER;SCHEDULE-FORCE-SEND=REPLY:mailto:alice@example.com\r\nATTENDEE;PARTSTAT=ACCEPTED:mailto:bob@example.com\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	st, resp, _ = b.req("PUT", "/dav/calendars/bob/bobcal/fsr.ics", mine)
	expect(t, st, 201, resp)
	st, inbox, _ := a.req("PROPFIND", "/dav/calendars/alice/inbox/", `<propfind xmlns="DAV:"><prop><getetag/></prop></propfind>`, "Depth", "1")
	expect(t, st, 207, inbox)
	found := false
	for _, h := range hrefs(inbox) {
		if !strings.HasSuffix(h, ".ics") {
			continue
		}
		_, m, _ := a.req("GET", h, "")
		if strings.Contains(m, "METHOD:REPLY") && strings.Contains(m, "UID:fsr") {
			found = true
			lacks(t, m, "SCHEDULE-FORCE-SEND", "SCHEDULE-AGENT")
		}
	}
	if !found {
		t.Fatal("forced REPLY not delivered to the organizer")
	}
	_, stored, _ = b.req("GET", "/dav/calendars/bob/bobcal/fsr.ics", "")
	lacks(t, stored, "SCHEDULE-FORCE-SEND")
}

func TestAttendeeExdateDeclinesInstance(t *testing.T) {
	e := newSchedEnv(t, nil)
	a, b := e.alice, e.bob
	// Alice organizes a recurring event with bob attending.
	rec := strings.Replace(invite("ex", "Series", "0", "RRULE:FREQ=DAILY;COUNT=3\r\n", bobAtt), "DTSTART:20260310T100000Z", "DTSTART:20260310T100000Z", 1)
	st, resp, _ := a.req("PUT", "/dav/calendars/alice/main/ex.ics", rec)
	expect(t, st, 201, resp)
	// Bob's copy excludes one instance via EXDATE (RFC 6638 3.2.2.1).
	_, mine, _ := b.req("GET", "/dav/calendars/bob/bobcal/ex.ics", "")
	if !strings.Contains(mine, "RRULE") {
		t.Fatalf("bob's copy missing RRULE:\n%s", mine)
	}
	withEx := strings.Replace(mine, "END:VEVENT", "EXDATE:20260311T100000Z\r\nEND:VEVENT", 1)
	st, resp, _ = b.req("PUT", "/dav/calendars/bob/bobcal/ex.ics", withEx)
	expect(t, st, 204, resp)
	// The organizer receives a REPLY declining that instance.
	st, inbox, _ := a.req("PROPFIND", "/dav/calendars/alice/inbox/", `<propfind xmlns="DAV:"><prop><getetag/></prop></propfind>`, "Depth", "1")
	expect(t, st, 207, inbox)
	found := false
	for _, h := range hrefs(inbox) {
		if !strings.HasSuffix(h, ".ics") {
			continue
		}
		_, m, _ := a.req("GET", h, "")
		if strings.Contains(m, "METHOD:REPLY") && strings.Contains(m, "RECURRENCE-ID:20260311T100000Z") {
			found = true
			has(t, m, "PARTSTAT=DECLINED")
		}
	}
	if !found {
		t.Fatal("no REPLY declining the EXDATE instance reached the organizer")
	}
}

func TestDefaultCalendarPreconditions(t *testing.T) {
	e := newSchedEnv(t, nil)
	b := e.bob
	pf := `<propfind xmlns="DAV:" xmlns:c="urn:ietf:params:xml:ns:caldav"><prop><c:schedule-default-calendar-URL/></prop></propfind>`
	set := func(href string) (int, string) {
		st, body, _ := b.req("PROPPATCH", "/dav/calendars/bob/inbox/", `<propertyupdate xmlns="DAV:" xmlns:c="urn:ietf:params:xml:ns:caldav"><set><prop>
			<c:schedule-default-calendar-URL><D:href xmlns:D="DAV:">`+href+`</D:href></c:schedule-default-calendar-URL></prop></set></propertyupdate>`)
		return st, body
	}
	// Invalid targets fail 403 valid-schedule-default-calendar-URL in the
	// propstat error (RFC 6638 9.2).
	for _, href := range []string{"/dav/calendars/bob/bobcal/missing.ics", "/dav/calendars/bob/inbox/", "/dav/calendars/bob/nonexistent/"} {
		st, body := set(href)
		expect(t, st, 207, body)
		has(t, body, "403", "valid-schedule-default-calendar-URL")
		lacks(t, body, "200 OK")
	}
	st, body := set("/dav/calendars/bob/bobcal/")
	expect(t, st, 207, body)
	has(t, body, "200 OK")
	// Deleting the default calendar fails default-calendar-needed.
	st, body, _ = b.req("DELETE", "/dav/calendars/bob/bobcal/", "")
	expect(t, st, 403, body)
	has(t, body, "default-calendar-needed")
	// Removing the property is allowed and sticks.
	st, body, _ = b.req("PROPPATCH", "/dav/calendars/bob/inbox/", `<propertyupdate xmlns="DAV:" xmlns:c="urn:ietf:params:xml:ns:caldav"><remove><prop>
		<c:schedule-default-calendar-URL/></prop></remove></propertyupdate>`)
	expect(t, st, 207, body)
	has(t, body, "200 OK")
	_, body, _ = b.req("PROPFIND", "/dav/calendars/bob/inbox/", pf, "Depth", "0")
	lacks(t, body, "/dav/calendars/bob/bobcal/")
	// Now the deletion is allowed.
	st, body, _ = b.req("DELETE", "/dav/calendars/bob/bobcal/", "")
	expect(t, st, 204, body)
}

func TestObjectFreeBusyQuery(t *testing.T) {
	c := &client{t, newServer(t).URL}
	c.req("MKCALENDAR", "/dav/calendars/alice/w/", "")
	c.req("PUT", "/dav/calendars/alice/w/ev.ics", event("ev", "Busy", "20260302T100000Z", "20260302T110000Z", ""))
	// The object advertises the calendaring reports (RFC 4791 7.1).
	st, b, _ := c.req("PROPFIND", "/dav/calendars/alice/w/ev.ics", `<propfind xmlns="DAV:"><prop><supported-report-set/></prop></propfind>`, "Depth", "0")
	expect(t, st, 207, b)
	has(t, b, "free-busy-query", "calendar-query", "calendar-multiget")
	// The report can target the object directly (RFC 4791 7.10).
	st, b, _ = c.req("REPORT", "/dav/calendars/alice/w/ev.ics", `<c:free-busy-query `+calNS+`><c:time-range start="20260302T000000Z" end="20260303T000000Z"/></c:free-busy-query>`)
	expect(t, st, 200, b)
	has(t, b, "BEGIN:VFREEBUSY", "FREEBUSY;FBTYPE=BUSY:20260302T100000Z/20260302T110000Z")
	// Outside the range: an empty VFREEBUSY.
	st, b, _ = c.req("REPORT", "/dav/calendars/alice/w/ev.ics", `<c:free-busy-query `+calNS+`><c:time-range start="20260401T000000Z" end="20260402T000000Z"/></c:free-busy-query>`)
	expect(t, st, 200, b)
	lacks(t, b, "FREEBUSY;FBTYPE")
}

func TestShareResourcePostNoContent(t *testing.T) {
	e := newSchedEnv(t, nil)
	a := e.alice
	body := `<D:share-resource xmlns:D="DAV:"><D:sharee><D:href>mailto:bob@example.com</D:href><D:share-access><D:read/></D:share-access></D:sharee></D:share-resource>`
	st, b, _ := a.req("POST", "/dav/calendars/alice/main/", body, "Content-Type", "application/xml")
	expect(t, st, 204, b)
	// The CalendarServer variant keeps its 200.
	cs := `<S:share xmlns:S="http://calendarserver.org/ns/" xmlns:D="DAV:"><S:set><D:href>mailto:bob@example.com</D:href><S:read-write/></S:set></S:share>`
	st, b, _ = a.req("POST", "/dav/calendars/alice/main/", cs, "Content-Type", "application/xml")
	expect(t, st, 200, b)
}

func TestFinalAttendeeRemovalSendsUninviteCancel(t *testing.T) {
	e := newSchedEnv(t, nil)
	path := "/dav/calendars/alice/main/final.ics"
	st, body, _ := e.alice.req("PUT", path, invite("final", "Final attendee", "0", "", bobAtt))
	expect(t, st, 201, body)
	st, body, _ = e.alice.req("PUT", path, invite("final", "Final attendee", "0", ""))
	expect(t, st, 204, body)

	st, inbox, _ := e.bob.req("PROPFIND", "/dav/calendars/bob/inbox/", `<propfind xmlns="DAV:"><prop><getetag/></prop></propfind>`, "Depth", "1")
	expect(t, st, 207, inbox)
	var cancel string
	for _, href := range hrefs(inbox) {
		if !strings.HasSuffix(href, ".ics") {
			continue
		}
		_, message, _ := e.bob.req("GET", href, "")
		if strings.Contains(message, "METHOD:CANCEL") && strings.Contains(message, "UID:final") {
			cancel = unfold(message)
		}
	}
	if cancel == "" {
		t.Fatal("final attendee removal did not send CANCEL")
	}
	has(t, cancel, "SEQUENCE:1")
	lacks(t, cancel, "STATUS:CANCELLED", "DTSTAMP:20260101T000000Z")
	st, stored, _ := e.bob.req("GET", "/dav/calendars/bob/bobcal/final.ics", "")
	expect(t, st, 200, stored)
	lacks(t, unfold(stored), "STATUS:CANCELLED", "mailto:bob@example.com")
}

func TestRecurrenceInstancePrivacy(t *testing.T) {
	body := func(uid, masterAttendee, overrideAttendee string) string {
		return "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\n" +
			"BEGIN:VEVENT\r\nUID:" + uid + "\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260310T100000Z\r\nDTEND:20260310T110000Z\r\nRRULE:FREQ=DAILY;COUNT=3\r\nORGANIZER:mailto:alice@example.com\r\n" + masterAttendee + "\r\nSUMMARY:Master\r\nEND:VEVENT\r\n" +
			"BEGIN:VEVENT\r\nUID:" + uid + "\r\nRECURRENCE-ID:20260311T100000Z\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260311T100000Z\r\nDTEND:20260311T110000Z\r\nORGANIZER:mailto:alice@example.com\r\n" + overrideAttendee + "\r\nSUMMARY:Override\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	}
	for _, probe := range []struct {
		name           string
		uid            string
		master         string
		override       string
		wantRecurrence bool
		wantRule       bool
		wantException  bool
	}{
		{name: "override only", uid: "privacy-override", master: carolAtt, override: bobAtt, wantRecurrence: true},
		{name: "excluded override", uid: "privacy-exdate", master: bobAtt, override: carolAtt, wantRule: true, wantException: true},
	} {
		t.Run(probe.name, func(t *testing.T) {
			e := newSchedEnv(t, nil)
			st, response, _ := e.alice.req("PUT", "/dav/calendars/alice/main/"+probe.uid+".ics", body(probe.uid, probe.master, probe.override))
			expect(t, st, 201, response)
			st, stored, _ := e.bob.req("GET", "/dav/calendars/bob/bobcal/"+probe.uid+".ics", "")
			expect(t, st, 200, stored)
			stored = unfold(stored)
			if got := strings.Contains(stored, "RECURRENCE-ID:"); got != probe.wantRecurrence {
				t.Errorf("RECURRENCE-ID presence = %v, want %v:\n%s", got, probe.wantRecurrence, stored)
			}
			if got := strings.Contains(stored, "RRULE:"); got != probe.wantRule {
				t.Errorf("RRULE presence = %v, want %v:\n%s", got, probe.wantRule, stored)
			}
			if got := strings.Contains(stored, "EXDATE:20260311T100000Z"); got != probe.wantException {
				t.Errorf("EXDATE presence = %v, want %v:\n%s", got, probe.wantException, stored)
			}
			if strings.Count(stored, "BEGIN:VEVENT") != 1 {
				t.Errorf("delivered component count is not one:\n%s", stored)
			}
		})
	}
}

func TestDeliveryRejectsRecipientWithoutCalendar(t *testing.T) {
	e := newSchedEnv(t, nil)
	bob, err := e.st.UserByName("bob")
	if err != nil {
		t.Fatal(err)
	}
	calendar, err := e.st.GetCollection(bob.ID, store.KindCalendar, "bobcal")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.DeleteCollection(calendar.ID); err != nil {
		t.Fatal(err)
	}
	st, body, _ := e.alice.req("PUT", "/dav/calendars/alice/main/no-calendar.ics", invite("no-calendar", "No calendar", "0", "", bobAtt))
	expect(t, st, 201, body)
	_, stored, _ := e.alice.req("GET", "/dav/calendars/alice/main/no-calendar.ics", "")
	has(t, unfold(stored), "SCHEDULE-STATUS=5.1")
	st, inbox, _ := e.bob.req("PROPFIND", "/dav/calendars/bob/inbox/", `<propfind xmlns="DAV:"><prop><getetag/></prop></propfind>`, "Depth", "1")
	expect(t, st, 207, inbox)
	lacks(t, inbox, "itip-")
}
