package dav_test

import (
	"strings"
	"testing"
)

func TestCopyMoveObjects(t *testing.T) {
	c := &client{t, newServer(t).URL}
	mkcal := `<c:mkcalendar xmlns:c="urn:ietf:params:xml:ns:caldav" xmlns:d="DAV:" xmlns:i="http://apple.com/ns/ical/"><d:set><d:prop>
		<d:displayname>Src</d:displayname>
		<c:supported-calendar-component-set><c:comp name="VEVENT"/></c:supported-calendar-component-set></d:prop></d:set></c:mkcalendar>`
	st, b, _ := c.req("MKCALENDAR", "/dav/calendars/alice/src/", mkcal)
	expect(t, st, 201, b)
	st, b, _ = c.req("MKCALENDAR", "/dav/calendars/alice/dst/", mkcal)
	expect(t, st, 201, b)
	st, b, _ = c.req("PUT", "/dav/calendars/alice/src/ev1.ics", ics)
	expect(t, st, 201, b)

	// COPY to a new URI in another collection: 201 Created.
	st, b, _ = c.req("COPY", "/dav/calendars/alice/src/ev1.ics", "",
		"Destination", c.url+"/dav/calendars/alice/dst/copy1.ics")
	expect(t, st, 201, b)
	st, b, _ = c.req("GET", "/dav/calendars/alice/dst/copy1.ics", "")
	expect(t, st, 200, b)
	if !strings.Contains(b, "UID:ev1") {
		t.Fatal(b)
	}
	// Source still exists after COPY.
	st, b, _ = c.req("GET", "/dav/calendars/alice/src/ev1.ics", "")
	expect(t, st, 200, b)

	// COPY onto an existing destination without Overwrite: F -> 412.
	st, b, _ = c.req("COPY", "/dav/calendars/alice/src/ev1.ics", "",
		"Destination", c.url+"/dav/calendars/alice/dst/copy1.ics", "Overwrite", "F")
	expect(t, st, 412, b)

	// COPY with Overwrite: T onto existing -> 204.
	st, b, _ = c.req("COPY", "/dav/calendars/alice/src/ev1.ics", "",
		"Destination", c.url+"/dav/calendars/alice/dst/copy1.ics", "Overwrite", "T")
	expect(t, st, 204, b)

	// MOVE to a new URI in a different collection (dst already has UID
	// ev1 from the COPY above, so use a fresh source with a different UID).
	ics2 := strings.Replace(ics, "UID:ev1", "UID:ev2", 1)
	st, b, _ = c.req("PUT", "/dav/calendars/alice/src/ev2.ics", ics2)
	expect(t, st, 201, b)
	st, b, _ = c.req("MOVE", "/dav/calendars/alice/src/ev2.ics", "",
		"Destination", c.url+"/dav/calendars/alice/dst/moved.ics")
	expect(t, st, 201, b)
	st, b, _ = c.req("GET", "/dav/calendars/alice/src/ev2.ics", "")
	expect(t, st, 404, b)
	st, b, _ = c.req("GET", "/dav/calendars/alice/dst/moved.ics", "")
	expect(t, st, 200, b)

	// Missing Destination header -> 400.
	ics3 := strings.Replace(ics, "UID:ev1", "UID:ev3", 1)
	st, b, _ = c.req("PUT", "/dav/calendars/alice/src/ev3.ics", ics3)
	expect(t, st, 201, b)
	st, b, _ = c.req("COPY", "/dav/calendars/alice/src/ev3.ics", "")
	expect(t, st, 400, b)

	// Same source and destination -> 403 (RFC 4918 9.9.4).
	st, b, _ = c.req("COPY", "/dav/calendars/alice/src/ev3.ics", "",
		"Destination", c.url+"/dav/calendars/alice/src/ev3.ics")
	expect(t, st, 403, b)

	// Destination outside this user's tree -> 403.
	st, b, _ = c.req("COPY", "/dav/calendars/alice/src/ev3.ics", "",
		"Destination", c.url+"/dav/calendars/bob/cal/x.ics")
	expect(t, st, 403, b)

	// Destination on another origin -> 400.
	st, b, _ = c.req("COPY", "/dav/calendars/alice/src/ev3.ics", "",
		"Destination", "http://evil.example.com/dav/calendars/alice/dst/x.ics")
	expect(t, st, 400, b)

	// COPY/MOVE on a collection -> 405.
	st, b, h := c.req("COPY", "/dav/calendars/alice/src/", "",
		"Destination", c.url+"/dav/calendars/alice/dst2/")
	expect(t, st, 405, b)
	if h["Allow"] == nil {
		t.Fatal("COPY on collection: no Allow header")
	}

	// Cross-kind destination: calendar event into an address book -> 403.
	st, b, _ = c.req("MKCOL", "/dav/addressbooks/alice/ab/", `<mkcol xmlns="DAV:" xmlns:c="urn:ietf:params:xml:ns:carddav"><set><prop>
		<resourcetype><collection/><c:addressbook/></resourcetype>
		<displayname>AB</displayname></prop></set></mkcol>`)
	expect(t, st, 201, b)
	st, b, _ = c.req("COPY", "/dav/calendars/alice/src/ev3.ics", "",
		"Destination", c.url+"/dav/addressbooks/alice/ab/ev.ics")
	expect(t, st, 403, b)

	// MOVE with If-Match on stale etag -> 412.
	st, b, _ = c.req("MOVE", "/dav/calendars/alice/src/ev3.ics", "",
		"Destination", c.url+"/dav/calendars/alice/dst/ev3moved.ics", "If-Match", `"stale"`)
	expect(t, st, 412, b)
}

func TestCopyMoveAddressBook(t *testing.T) {
	c := &client{t, newServer(t).URL}
	mkab := `<mkcol xmlns="DAV:" xmlns:c="urn:ietf:params:xml:ns:carddav"><set><prop>
		<resourcetype><collection/><c:addressbook/></resourcetype>
		<displayname>AB1</displayname></prop></set></mkcol>`
	st, b, _ := c.req("MKCOL", "/dav/addressbooks/alice/ab1/", mkab)
	expect(t, st, 201, b)
	st, b, _ = c.req("MKCOL", "/dav/addressbooks/alice/ab2/", mkab)
	expect(t, st, 201, b)
	st, b, _ = c.req("PUT", "/dav/addressbooks/alice/ab1/c1.vcf", vcf, "Content-Type", "text/vcard")
	expect(t, st, 201, b)

	// COPY a vCard to another address book.
	st, b, _ = c.req("COPY", "/dav/addressbooks/alice/ab1/c1.vcf", "",
		"Destination", c.url+"/dav/addressbooks/alice/ab2/c2.vcf")
	expect(t, st, 201, b)
	st, b, _ = c.req("GET", "/dav/addressbooks/alice/ab2/c2.vcf", "")
	expect(t, st, 200, b)
	if !strings.Contains(b, "UID:c1") {
		t.Fatal(b)
	}

	// Card into a calendar -> 403.
	st, b, _ = c.req("MKCALENDAR", "/dav/calendars/alice/cal/", "")
	expect(t, st, 201, b)
	st, b, _ = c.req("COPY", "/dav/addressbooks/alice/ab1/c1.vcf", "",
		"Destination", c.url+"/dav/calendars/alice/cal/c1.vcf")
	expect(t, st, 403, b)
}
