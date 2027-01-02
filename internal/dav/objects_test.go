package dav_test

import (
	"regexp"
	"strings"
	"testing"
)

const (
	alice = "alice"
	pw    = "secret"

	ics = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VEVENT\r\nUID:ev1\r\n" +
		"DTSTAMP:20260101T000000Z\r\nDTSTART:20260301T100000Z\r\nDTEND:20260301T110000Z\r\nSUMMARY:Hi\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	vcf = "BEGIN:VCARD\r\nVERSION:3.0\r\nUID:c1\r\nFN:Bob\r\nN:;Bob;;;\r\nEND:VCARD\r\n"
)

func (c *client) req(method, path, body string, hdr ...string) (int, string, map[string][]string) {
	c.t.Helper()
	h := map[string]string{}
	for i := 0; i+1 < len(hdr); i += 2 {
		h[hdr[i]] = hdr[i+1]
	}
	resp, out := do(c.t, method, c.url+path, alice, pw, body, h)
	return resp.StatusCode, out, resp.Header
}

type client struct {
	t   *testing.T
	url string
}

func expect(t *testing.T, got, want int, body string) {
	t.Helper()
	if got != want {
		t.Fatalf("status %d, want %d; body: %s", got, want, body)
	}
}

func TestCalendarLifecycle(t *testing.T) {
	c := &client{t, newServer(t).URL}
	st, b, _ := c.req("MKCALENDAR", "/dav/calendars/alice/work/", `<c:mkcalendar xmlns:c="urn:ietf:params:xml:ns:caldav" xmlns:d="DAV:" xmlns:i="http://apple.com/ns/ical/"><d:set><d:prop>
		<d:displayname>Work</d:displayname><i:calendar-color>#ff0000</i:calendar-color>
		<c:supported-calendar-component-set><c:comp name="VEVENT"/></c:supported-calendar-component-set></d:prop></d:set></c:mkcalendar>`)
	expect(t, st, 201, b)
	st, b, _ = c.req("MKCALENDAR", "/dav/calendars/alice/work/", "")
	expect(t, st, 403, b)
	has(t, b, "resource-must-be-null")
	// MKCALENDAR needs a CALDAV:mkcalendar body (RFC 4791 5.3.1) and every
	// requested component must be one the server honors (RFC 4791 5.2.3):
	// otherwise 403 in a 207, and nothing is created.
	st, b, _ = c.req("MKCALENDAR", "/dav/calendars/alice/odd/", `<mkcol xmlns="DAV:"><set><prop><resourcetype><collection/></resourcetype></prop></set></mkcol>`)
	expect(t, st, 400, b)
	st, b, _ = c.req("MKCALENDAR", "/dav/calendars/alice/odd/", `<c:mkcalendar xmlns:c="urn:ietf:params:xml:ns:caldav" xmlns:d="DAV:"><d:set><d:prop><c:supported-calendar-component-set><c:comp name="VUNSUPPORTED"/></c:supported-calendar-component-set></d:prop></d:set></c:mkcalendar>`)
	expect(t, st, 207, b)
	has(t, b, "403")
	st, b, _ = c.req("PROPFIND", "/dav/calendars/alice/odd/", "", "Depth", "0")
	expect(t, st, 404, b)
	// VFREEBUSY is a component this server honors (RFC 4791 5.2.3).
	st, b, _ = c.req("MKCALENDAR", "/dav/calendars/alice/fb/", `<c:mkcalendar xmlns:c="urn:ietf:params:xml:ns:caldav" xmlns:d="DAV:"><d:set><d:prop><c:supported-calendar-component-set><c:comp name="VFREEBUSY"/></c:supported-calendar-component-set></d:prop></d:set></c:mkcalendar>`)
	expect(t, st, 201, b)

	// Create, conditional create, update, read.
	st, b, h := c.req("PUT", "/dav/calendars/alice/work/ev1.ics", ics, "Content-Type", "text/calendar", "If-None-Match", "*")
	expect(t, st, 201, b)
	etag := h["Etag"][0]
	st, b, _ = c.req("PUT", "/dav/calendars/alice/work/ev1.ics", ics, "If-None-Match", "*")
	expect(t, st, 412, b)
	st, b, _ = c.req("PUT", "/dav/calendars/alice/work/ev1.ics", ics, "If-Match", `"nope"`)
	expect(t, st, 412, b)
	upd := strings.Replace(ics, "SUMMARY:Hi", "SUMMARY:Changed", 1)
	st, b, h = c.req("PUT", "/dav/calendars/alice/work/ev1.ics", upd, "If-Match", etag)
	expect(t, st, 204, b)
	if h["Etag"][0] == etag {
		t.Fatal("etag did not change")
	}
	st, b, _ = c.req("GET", "/dav/calendars/alice/work/ev1.ics", "")
	expect(t, st, 200, b)
	if !strings.Contains(b, "Changed") {
		t.Fatalf("body %q", b)
	}

	// Validation.
	st, b, _ = c.req("PUT", "/dav/calendars/alice/work/bad.ics", "garbage")
	expect(t, st, 403, b)
	if !strings.Contains(b, "valid-calendar-data") {
		t.Fatal(b)
	}
	todo := strings.NewReplacer("VEVENT", "VTODO", "ev1", "t1").Replace(ics)
	st, b, _ = c.req("PUT", "/dav/calendars/alice/work/t.ics", todo)
	expect(t, st, 403, b)
	if !strings.Contains(b, "supported-calendar-component") {
		t.Fatal(b)
	}
	st, b, _ = c.req("PUT", "/dav/calendars/alice/work/dup.ics", ics)
	expect(t, st, 409, b)
	if !strings.Contains(b, "no-uid-conflict") || !strings.Contains(b, "/dav/calendars/alice/work/ev1.ics") {
		t.Fatal(b)
	}
	st, b, _ = c.req("PUT", "/dav/calendars/alice/work/x.ics", vcf, "Content-Type", "text/vcard")
	expect(t, st, 403, b)
	st, b, _ = c.req("PUT", "/dav/calendars/alice/missing/x.ics", ics)
	expect(t, st, 409, b)

	// PROPFIND listing and ctag movement.
	body := `<propfind xmlns="DAV:" xmlns:cs="http://calendarserver.org/ns/"><prop><displayname/><getetag/><cs:getctag/></prop></propfind>`
	st, b, _ = c.req("PROPFIND", "/dav/calendars/alice/work/", body, "Depth", "1")
	expect(t, st, 207, b)
	for _, want := range []string{"<D:displayname>Work</D:displayname>", "/dav/calendars/alice/work/ev1.ics"} {
		if !strings.Contains(b, want) {
			t.Fatalf("missing %q in %s", want, b)
		}
	}
	// The ctag is the collection-scoped sync token at the current sequence.
	if !regexp.MustCompile(`tag:msoll\.eu,2027:whitegopher:sync:\d+:2`).MatchString(b) {
		t.Fatalf("missing collection-scoped sync token with seq 2 in %s", b)
	}
	st, b, _ = c.req("PROPFIND", "/dav/calendars/alice/", `<propfind xmlns="DAV:"><allprop/></propfind>`, "Depth", "1")
	expect(t, st, 207, b)
	if !strings.Contains(b, "/dav/calendars/alice/work/") || !strings.Contains(b, `<C:comp name="VEVENT"/>`) {
		t.Fatal(b)
	}

	// PROPPATCH: atomic.
	pp := func(inner string) (int, string) {
		st, b, _ := c.req("PROPPATCH", "/dav/calendars/alice/work/", `<propertyupdate xmlns="DAV:" xmlns:i="http://apple.com/ns/ical/"><set><prop>`+inner+`</prop></set></propertyupdate>`)
		return st, b
	}
	st2, b := pp(`<displayname>Renamed</displayname><i:calendar-order>3</i:calendar-order>`)
	expect(t, st2, 207, b)
	if !strings.Contains(b, "200 OK") {
		t.Fatal(b)
	}
	st2, b = pp(`<displayname>X</displayname><resourcetype/>`)
	expect(t, st2, 207, b)
	if !strings.Contains(b, "403") || !strings.Contains(b, "424") {
		t.Fatal(b)
	}
	// RFC 4791 5.2.2: calendar-timezone must be an iCalendar object with a
	// single valid VTIMEZONE; anything else fails and is not stored.
	st2, b = pp(`<c:calendar-timezone xmlns:c="urn:ietf:params:xml:ns:caldav">not a timezone</c:calendar-timezone>`)
	expect(t, st2, 207, b)
	if !strings.Contains(b, "409") {
		t.Fatal(b)
	}
	tz := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\n" +
		"BEGIN:VTIMEZONE\r\nTZID:Europe/Berlin\r\nBEGIN:STANDARD\r\nDTSTART:19701025T030000\r\n" +
		"TZOFFSETFROM:+0200\r\nTZOFFSETTO:+0100\r\nEND:STANDARD\r\nEND:VTIMEZONE\r\nEND:VCALENDAR\r\n"
	st2, b = pp(`<c:calendar-timezone xmlns:c="urn:ietf:params:xml:ns:caldav">` + tz + `</c:calendar-timezone>`)
	expect(t, st2, 207, b)
	if !strings.Contains(b, "200 OK") {
		t.Fatal(b)
	}
	st, b, _ = c.req("PROPFIND", "/dav/calendars/alice/work/", `<propfind xmlns="DAV:" xmlns:c="urn:ietf:params:xml:ns:caldav"><prop><c:calendar-timezone/></prop></propfind>`, "Depth", "0")
	expect(t, st, 207, b)
	if !strings.Contains(b, "TZID:Europe/Berlin") {
		t.Fatal(b)
	}
	_, b, _ = c.req("PROPFIND", "/dav/calendars/alice/work/", `<propfind xmlns="DAV:"><prop><displayname/></prop></propfind>`, "Depth", "0")
	if !strings.Contains(b, "Renamed") {
		t.Fatalf("proppatch not atomic: %s", b)
	}

	// Delete object, then collection.
	st, b, _ = c.req("DELETE", "/dav/calendars/alice/work/ev1.ics", "", "If-Match", `"stale"`)
	expect(t, st, 412, b)
	st, b, _ = c.req("DELETE", "/dav/calendars/alice/work/ev1.ics", "")
	expect(t, st, 204, b)
	st, b, _ = c.req("GET", "/dav/calendars/alice/work/ev1.ics", "")
	expect(t, st, 404, b)
	st, b, _ = c.req("DELETE", "/dav/calendars/alice/work/", "")
	expect(t, st, 204, b)
	st, b, _ = c.req("PROPFIND", "/dav/calendars/alice/work/", "", "Depth", "0")
	expect(t, st, 404, b)
}

func TestAddressBook(t *testing.T) {
	c := &client{t, newServer(t).URL}
	st, b, _ := c.req("MKCOL", "/dav/addressbooks/alice/book/", "")
	expect(t, st, 403, b) // must declare a resource type
	st, b, _ = c.req("MKCOL", "/dav/addressbooks/alice/book/", `<mkcol xmlns="DAV:" xmlns:a="urn:ietf:params:xml:ns:carddav"><set><prop>
		<resourcetype><collection/><a:addressbook/></resourcetype><displayname>Book</displayname></prop></set></mkcol>`)
	expect(t, st, 201, b)
	st, b, _ = c.req("PUT", "/dav/addressbooks/alice/book/c1.vcf", vcf, "Content-Type", "text/vcard")
	expect(t, st, 201, b)
	st, b, _ = c.req("PUT", "/dav/addressbooks/alice/book/c2.vcf", vcf)
	expect(t, st, 409, b)
	st, b, _ = c.req("PUT", "/dav/addressbooks/alice/book/c3.vcf", vcf+vcf)
	expect(t, st, 403, b)
	// RFC 6352 5.1: a vCard without a UID is invalid; so is one without
	// the mandatory FN (RFC 6350 6.1.1).
	st, b, _ = c.req("PUT", "/dav/addressbooks/alice/book/n.vcf", strings.Replace(vcf, "UID:c1\r\n", "", 1), "Content-Type", "text/vcard")
	expect(t, st, 403, b)
	has(t, b, "valid-address-data")
	st, b, _ = c.req("PUT", "/dav/addressbooks/alice/book/n.vcf", strings.Replace(vcf, "UID:c1", "UID:c9", 1), "Content-Type", "text/vcard")
	expect(t, st, 201, b)
	st, b, _ = c.req("PUT", "/dav/addressbooks/alice/book/f.vcf", strings.NewReplacer("UID:c1", "UID:c8", "FN:Bob\r\n", "").Replace(vcf), "Content-Type", "text/vcard")
	expect(t, st, 403, b)
	has(t, b, "valid-address-data")
	st, b, _ = c.req("PROPFIND", "/dav/addressbooks/alice/book/c1.vcf", `<propfind xmlns="DAV:"><prop><getcontenttype/></prop></propfind>`)
	expect(t, st, 207, b)
	if !strings.Contains(b, "text/vcard") {
		t.Fatal(b)
	}
}

func TestLastModified(t *testing.T) {
	c := &client{t, newServer(t).URL}
	c.req("MKCALENDAR", "/dav/calendars/alice/work/", "")
	st, b, _ := c.req("PUT", "/dav/calendars/alice/work/ev1.ics", ics)
	expect(t, st, 201, b)
	st, b, h := c.req("GET", "/dav/calendars/alice/work/ev1.ics", "")
	expect(t, st, 200, b)
	lm := h["Last-Modified"]
	if len(lm) != 1 {
		t.Fatalf("no Last-Modified: %v", h)
	}
	etag := h["Etag"][0]
	st, b, _ = c.req("GET", "/dav/calendars/alice/work/ev1.ics", "", "If-Modified-Since", lm[0])
	expect(t, st, 304, b)
	st, b, _ = c.req("GET", "/dav/calendars/alice/work/ev1.ics", "", "If-Modified-Since", "Mon, 01 Jan 2001 00:00:00 GMT")
	expect(t, st, 200, b)
	// RFC 9110 13.1.2: a matching If-None-Match gets 304 (weak comparison).
	st, b, _ = c.req("GET", "/dav/calendars/alice/work/ev1.ics", "", "If-None-Match", "W/"+etag)
	expect(t, st, 304, b)
	// If-None-Match takes precedence over If-Modified-Since.
	st, b, _ = c.req("GET", "/dav/calendars/alice/work/ev1.ics", "", "If-Modified-Since", lm[0], "If-None-Match", `"other"`)
	expect(t, st, 200, b)
	st, b, _ = c.req("PROPFIND", "/dav/calendars/alice/work/", `<d:propfind xmlns:d="DAV:"><d:prop><d:getlastmodified/></d:prop></d:propfind>`, "Depth", "1")
	expect(t, st, 207, b)
	has(t, b, "<D:getlastmodified>"+lm[0]+"</D:getlastmodified>")
}

func TestPutAndDepthStrictness(t *testing.T) {
	c := &client{t, newServer(t).URL}
	st, b, _ := c.req("MKCALENDAR", "/dav/calendars/alice/work/", "")
	expect(t, st, 201, b)

	// PUT requires a Content-Type matching the collection kind.
	st, b, _ = c.req("PUT", "/dav/calendars/alice/work/ev1.ics", ics, "Content-Type", "")
	expect(t, st, 403, b)
	has(t, b, "supported-calendar-data")
	st, b, _ = c.req("PUT", "/dav/calendars/alice/work/ev1.ics", ics, "Content-Type", "text/vcard")
	expect(t, st, 403, b)
	st, b, _ = c.req("PUT", "/dav/calendars/alice/work/ev1.ics", ics, "Content-Type", "text/calendar")
	expect(t, st, 201, b)

	// If-None-Match with the current ETag (weak comparison) must fail the PUT.
	st, b, _ = c.req("PROPFIND", "/dav/calendars/alice/work/ev1.ics", `<d:propfind xmlns:d="DAV:"><d:prop><d:getetag/></d:prop></d:propfind>`, "Depth", "0")
	expect(t, st, 207, b)
	m := regexp.MustCompile(`<D:getetag>"([^"]+)"</D:getetag>`).FindStringSubmatch(b)
	if m == nil {
		t.Fatal("no etag in " + b)
	}
	etag := m[1]
	st, b, _ = c.req("PUT", "/dav/calendars/alice/work/ev1.ics", ics, "Content-Type", "text/calendar", "If-None-Match", `"`+etag+`"`)
	expect(t, st, 412, b)
	st, b, _ = c.req("PUT", "/dav/calendars/alice/work/ev1.ics", ics, "Content-Type", "text/calendar", "If-None-Match", `W/"`+etag+`"`)
	expect(t, st, 412, b)

	// PROPFIND Depth: only 0, 1 and infinity (infinity -> 403); anything else 400.
	st, b, _ = c.req("PROPFIND", "/dav/calendars/alice/work/", "", "Depth", "2")
	expect(t, st, 400, b)
	st, b, _ = c.req("PROPFIND", "/dav/calendars/alice/work/", "", "Depth", "infinity")
	expect(t, st, 403, b)
	has(t, b, "propfind-finite-depth")

	// MKCOL/MKCALENDAR with an unsettable property: 207 with 403, nothing created.
	st, b, _ = c.req("MKCALENDAR", "/dav/calendars/alice/strict/", `<c:mkcalendar xmlns:c="urn:ietf:params:xml:ns:caldav" xmlns:d="DAV:"><d:set><d:prop><x:dead xmlns:x="http://example.com/ns/">x</x:dead></d:prop></d:set></c:mkcalendar>`)
	expect(t, st, 207, b)
	has(t, b, "403 Forbidden", "dead")
	_, b, _ = c.req("PROPFIND", "/dav/calendars/alice/", `<d:propfind xmlns:d="DAV:"><d:prop><d:resourcetype/></d:prop></d:propfind>`, "Depth", "1")
	lacks(t, b, "strict")

	// PROPPATCH body must be a DAV:propertyupdate element.
	st, b, _ = c.req("PROPPATCH", "/dav/calendars/alice/work/", `<d:banana xmlns:d="DAV:"/>`)
	expect(t, st, 400, b)

	// OPTIONS advertises only the compliance classes actually supported.
	resp, _ := do(t, "OPTIONS", c.url+"/dav/", alice, pw, "", nil)
	if d := resp.Header.Get("DAV"); strings.Contains(d, "access-control") || strings.Contains(d, "3") {
		t.Fatalf("DAV header advertises unsupported classes: %q", d)
	}
}

// RFC 5545 3.1 / RFC 6350 3.2: object data must be UTF-8; a leading BOM is
// tolerated.
func TestPutEncoding(t *testing.T) {
	c := &client{t, newServer(t).URL}
	c.req("MKCALENDAR", "/dav/calendars/alice/enc/", `<c:mkcalendar xmlns:c="urn:ietf:params:xml:ns:caldav" xmlns:d="DAV:"><d:set><d:prop><d:resourcetype><d:collection/><c:calendar/></d:resourcetype></d:prop></d:set></c:mkcalendar>`)

	bom := "\xef\xbb\xbf" + ics
	st, b, _ := c.req("PUT", "/dav/calendars/alice/enc/bom.ics", bom, "Content-Type", "text/calendar")
	expect(t, st, 201, b)
	st, got, _ := c.req("GET", "/dav/calendars/alice/enc/bom.ics", "")
	expect(t, st, 200, got)
	has(t, got, "SUMMARY:Hi")

	nonUTF8 := strings.Replace(ics, "SUMMARY:Hi", "SUMMARY:caf\xe9", 1)
	st, b, _ = c.req("PUT", "/dav/calendars/alice/enc/bad.ics", nonUTF8, "Content-Type", "text/calendar")
	expect(t, st, 403, b)
	has(t, b, "valid-calendar-data")
}
