package dav_test

import (
	"regexp"
	"strings"
	"testing"
)

// syncTokenOf extracts the DAV:sync-token of a collection PROPFIND.
func syncTokenOf(t *testing.T, c *client, path string) string {
	t.Helper()
	st, b, _ := c.req("PROPFIND", path, `<propfind xmlns="DAV:"><prop><sync-token/></prop></propfind>`, "Depth", "0")
	expect(t, st, 207, b)
	m := regexp.MustCompile(`<D:sync-token>([^<]+)</D:sync-token>`).FindStringSubmatch(b)
	if m == nil {
		t.Fatalf("no sync-token in %s", b)
	}
	return m[1]
}

func TestSyncTokenCollectionScoped(t *testing.T) {
	c := &client{t, newServer(t).URL}
	c.req("MKCALENDAR", "/dav/calendars/alice/a/", "")
	c.req("MKCALENDAR", "/dav/calendars/alice/b/", "")
	c.req("PUT", "/dav/calendars/alice/a/1.ics", event("1", "one", "20260301T120000Z", "20260301T130000Z", ""))
	tokA := syncTokenOf(t, c, "/dav/calendars/alice/a/")
	tokB := syncTokenOf(t, c, "/dav/calendars/alice/b/")
	if tokA == tokB {
		t.Fatal("two collections share a sync token")
	}
	// RFC 6578 3.4: a token issued for another collection fails the
	// valid-sync-token precondition.
	body := `<d:sync-collection xmlns:d="DAV:"><d:sync-token>` + tokA + `</d:sync-token><d:sync-level>1</d:sync-level><d:prop><d:getetag/></d:prop></d:sync-collection>`
	st, b, _ := c.req("REPORT", "/dav/calendars/alice/b/", body, "Depth", "0")
	expect(t, st, 403, b)
	has(t, b, "valid-sync-token")
	// The collection's own token still works.
	st, b, _ = c.req("REPORT", "/dav/calendars/alice/b/", strings.Replace(body, tokA, tokB, 1), "Depth", "0")
	expect(t, st, 207, b)
	// A forged token is rejected too.
	st, b, _ = c.req("REPORT", "/dav/calendars/alice/b/", strings.Replace(body, tokA, "urn:whitegopher:sync:99:99", 1), "Depth", "0")
	expect(t, st, 403, b)
	has(t, b, "valid-sync-token")
}

func TestIfHeaderSyncToken(t *testing.T) {
	c := &client{t, newServer(t).URL}
	c.req("MKCALENDAR", "/dav/calendars/alice/a/", "")
	c.req("PUT", "/dav/calendars/alice/a/1.ics", event("1", "one", "20260301T120000Z", "20260301T130000Z", ""))
	stale := syncTokenOf(t, c, "/dav/calendars/alice/a/")
	c.req("PUT", "/dav/calendars/alice/a/2.ics", event("2", "two", "20260301T120000Z", "20260301T130000Z", ""))
	current := syncTokenOf(t, c, "/dav/calendars/alice/a/")
	if stale == current {
		t.Fatal("token did not advance")
	}
	ifH := func(tok string) []string {
		return []string{"If", "</dav/calendars/alice/a/> (<" + tok + ">)"}
	}
	// RFC 6578 5: a stale sync-token in an If header fails with 412 and
	// changes nothing.
	st, b, _ := c.req("PUT", "/dav/calendars/alice/a/3.ics", event("3", "three", "20260301T120000Z", "20260301T130000Z", ""), ifH(stale)...)
	expect(t, st, 412, b)
	st, b, _ = c.req("GET", "/dav/calendars/alice/a/3.ics", "")
	expect(t, st, 404, b)
	st, b, _ = c.req("PUT", "/dav/calendars/alice/a/1.ics", event("1", "changed", "20260301T120000Z", "20260301T130000Z", ""), ifH(stale)...)
	expect(t, st, 412, b)
	st, b, _ = c.req("GET", "/dav/calendars/alice/a/1.ics", "")
	expect(t, st, 200, b)
	lacks(t, b, "changed")
	if tok := syncTokenOf(t, c, "/dav/calendars/alice/a/"); tok != current {
		t.Fatalf("rejected request advanced the token: %q -> %q", current, tok)
	}
	// The current token satisfies the condition.
	st, b, _ = c.req("PUT", "/dav/calendars/alice/a/3.ics", event("3", "three", "20260301T120000Z", "20260301T130000Z", ""), ifH(current)...)
	expect(t, st, 201, b)
}

func TestCalendarQueryValidFilterPrecondition(t *testing.T) {
	c := &client{t, newServer(t).URL}
	c.req("MKCALENDAR", "/dav/calendars/alice/w/", "")
	c.req("PUT", "/dav/calendars/alice/w/a.ics", event("a", "one", "20260301T120000Z", "20260301T130000Z", ""))
	q := func(filter, calData string) (int, string) {
		st, b, _ := c.req("REPORT", "/dav/calendars/alice/w/", `<c:calendar-query `+calNS+`><d:prop><c:calendar-data>`+calData+`</c:calendar-data></d:prop><c:filter>`+filter+`</c:filter></c:calendar-query>`, "Depth", "1")
		return st, b
	}
	valid := `<c:comp-filter name="VCALENDAR"><c:comp-filter name="VEVENT"/></c:comp-filter>`
	// RFC 4791 7.8 with 1.3: invalid filters fail the valid-filter
	// precondition with 403 and a DAV:error body.
	for _, filter := range []string{
		"", // empty filter
		`<c:comp-filter name="VCALENDAR"/><c:prop-filter name="SUMMARY"><c:text-match>x</c:text-match></c:prop-filter>`, // prop-filter beside comp-filter
		`<c:comp-filter name="VCALENDAR"><c:comp-filter name="VEVENT"><c:time-range start="20260302T000000Z" end="20260301T000000Z"/></c:comp-filter></c:comp-filter>`,
		`<c:comp-filter name="VCALENDAR"><c:comp-filter name="VEVENT"><c:time-range start="not-a-date" end="20260302T000000Z"/></c:comp-filter></c:comp-filter>`,
		`<c:comp-filter name="VCALENDAR"><c:comp-filter name="VEVENT"><c:time-range/></c:comp-filter></c:comp-filter>`,
	} {
		st, b := q(filter, "")
		expect(t, st, 403, b)
		has(t, b, "valid-filter")
	}
	// RFC 4791 9.6.5-9.6.7: malformed expand/limit spans fail the same
	// precondition.
	for _, calData := range []string{
		`<c:expand start="20260302T000000Z" end="20260301T000000Z"/>`,
		`<c:expand start="20260301T000000" end="20260302T000000Z"/>`,
		`<c:expand end="20260302T000000Z"/>`,
		`<c:limit-recurrence-set start="bogus" end="20260302T000000Z"/>`,
		`<c:limit-freebusy-set start="20260602T000000Z"/>`,
	} {
		st, b := q(valid, calData)
		if st != 403 {
			t.Errorf("calData %s: status %d, want 403; body: %s", calData, st, b)
		}
	}
	// An element outside the calendar-data content model is a plain 400.
	st, b := q(valid, `<c:prop name="SUMMARY"/>`)
	expect(t, st, 400, b)
	// The valid control still works.
	st, b = q(valid, "")
	expect(t, st, 207, b)
	has(t, b, "a.ics")
}

func TestParamFilterExistence(t *testing.T) {
	c := &client{t, newServer(t).URL}
	c.req("MKCALENDAR", "/dav/calendars/alice/w/", "")
	with := strings.Replace(event("with", "one", "20260301T120000Z", "20260301T130000Z", ""), "END:VEVENT", "ATTENDEE;CN=Bob:mailto:bob@example.com\r\nEND:VEVENT", 1)
	without := strings.Replace(event("without", "two", "20260301T120000Z", "20260301T130000Z", ""), "END:VEVENT", "ATTENDEE:mailto:bob@example.com\r\nEND:VEVENT", 1)
	c.req("PUT", "/dav/calendars/alice/w/with.ics", with)
	c.req("PUT", "/dav/calendars/alice/w/without.ics", without)
	q := func(paramFilter string) string {
		st, b, _ := c.req("REPORT", "/dav/calendars/alice/w/", `<c:calendar-query `+calNS+`><d:prop><d:getetag/></d:prop><c:filter><c:comp-filter name="VCALENDAR"><c:comp-filter name="VEVENT"><c:prop-filter name="ATTENDEE">`+paramFilter+`</c:prop-filter></c:comp-filter></c:comp-filter></c:filter></c:calendar-query>`, "Depth", "1")
		expect(t, st, 207, b)
		return b
	}
	// RFC 4791 9.7.3: an empty param-filter tests parameter existence.
	b := q(`<c:param-filter name="CN"/>`)
	has(t, b, "with.ics")
	lacks(t, b, "without.ics")
	b = q(`<c:param-filter name="CN"><c:is-not-defined/></c:param-filter>`)
	has(t, b, "without.ics")
	lacks(t, b, "with.ics")
}

func TestFreeBusyFilterAndLimit(t *testing.T) {
	c := &client{t, newServer(t).URL}
	st, b, _ := c.req("MKCALENDAR", "/dav/calendars/alice/fb/", `<c:mkcalendar `+calNS+`><d:set><d:prop><c:supported-calendar-component-set><c:comp name="VFREEBUSY"/></c:supported-calendar-component-set></d:prop></d:set></c:mkcalendar>`)
	expect(t, st, 201, b)
	fb := func(uid string, periods ...string) string {
		return "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VFREEBUSY\r\nUID:" + uid + "\r\nDTSTAMP:20260101T000000Z\r\n" +
			strings.Join(periods, "\r\n") + "\r\nEND:VFREEBUSY\r\nEND:VCALENDAR\r\n"
	}
	c.req("PUT", "/dav/calendars/alice/fb/inside.ics", fb("inside", "FREEBUSY;FBTYPE=BUSY:20260602T100000Z/20260602T110000Z"))
	c.req("PUT", "/dav/calendars/alice/fb/outside.ics", fb("outside", "FREEBUSY;FBTYPE=BUSY:20260603T100000Z/20260603T110000Z"))
	c.req("PUT", "/dav/calendars/alice/fb/boundary.ics", fb("boundary",
		"FREEBUSY;FBTYPE=BUSY:20260602T080000Z/20260602T090000Z",
		"FREEBUSY;FBTYPE=BUSY:20260602T170000Z/20260602T180000Z"))
	c.req("PUT", "/dav/calendars/alice/fb/list.ics", fb("list", "FREEBUSY;FBTYPE=BUSY:20260602T140000Z/20260602T150000Z,20260605T140000Z/20260605T150000Z"))
	query := func(calData string) string {
		st, b, _ := c.req("REPORT", "/dav/calendars/alice/fb/", `<c:calendar-query `+calNS+`><d:prop><c:calendar-data>`+calData+`</c:calendar-data></d:prop><c:filter><c:comp-filter name="VCALENDAR"><c:comp-filter name="VFREEBUSY"><c:time-range start="20260602T090000Z" end="20260602T170000Z"/></c:comp-filter></c:comp-filter></c:filter></c:calendar-query>`, "Depth", "1")
		expect(t, st, 207, b)
		return b
	}
	// RFC 4791 9.9: the VFREEBUSY time-range test applies to the FREEBUSY
	// periods; periods touching only the range boundaries do not overlap.
	b = query("")
	has(t, b, "inside.ics", "list.ics")
	lacks(t, b, "outside.ics", "boundary.ics")
	// RFC 4791 9.6.7: limit-freebusy-set trims the returned periods to the
	// span, splitting comma-separated lists.
	b = query(`<c:limit-freebusy-set start="20260602T090000Z" end="20260602T170000Z"/>`)
	has(t, b, "FREEBUSY;FBTYPE=BUSY:20260602T140000Z/20260602T150000Z")
	lacks(t, b, "20260605T140000Z")
}

func TestCardDAVFilterAttributeValidation(t *testing.T) {
	c := &client{t, newServer(t).URL}
	c.req("MKCOL", "/dav/addressbooks/alice/b/", `<mkcol xmlns="DAV:" xmlns:a="urn:ietf:params:xml:ns:carddav"><set><prop><resourcetype><collection/><a:addressbook/></resourcetype></prop></set></mkcol>`)
	c.req("PUT", "/dav/addressbooks/alice/b/1.vcf", vcf)
	q := func(filter, limit string) (int, string) {
		st, b, _ := c.req("REPORT", "/dav/addressbooks/alice/b/", `<a:addressbook-query xmlns:a="urn:ietf:params:xml:ns:carddav" xmlns:d="DAV:"><d:prop><d:getetag/></d:prop>`+filter+limit+`</a:addressbook-query>`, "Depth", "1")
		return st, b
	}
	base := `<a:filter><a:prop-filter name="FN"><a:text-match match-type="contains">Bob</a:text-match></a:prop-filter></a:filter>`
	// Present attributes must hold DTD tokens; an explicit empty value is
	// not the absent-attribute default (RFC 6352 10.4/10.5 DTD).
	for _, filter := range []string{
		strings.Replace(base, `<a:filter>`, `<a:filter test="">`, 1),
		strings.Replace(base, `name="FN"`, `name="FN" test=""`, 1),
		strings.Replace(base, `match-type="contains"`, `match-type=""`, 1),
		strings.Replace(base, `match-type="contains"`, `match-type="contains" negate-condition=""`, 1),
	} {
		st, b := q(filter, "")
		expect(t, st, 400, b)
	}
	// RFC 6352 8.6.1: nresults is a single non-negative integer in the
	// CardDAV namespace.
	for _, limit := range []string{
		`<a:limit><a:nresults></a:nresults></a:limit>`,
		`<a:limit><a:nresults>-1</a:nresults></a:limit>`,
		`<a:limit><a:nresults>+1</a:nresults></a:limit>`,
		`<a:limit><a:nresults> 1</a:nresults></a:limit>`,
		`<a:limit><a:nresults>1 </a:nresults></a:limit>`,
		`<a:limit/>`,
		`<a:limit><a:nresults>1</a:nresults><a:nresults>2</a:nresults></a:limit>`,
		`<a:limit><d:nresults>1</d:nresults></a:limit>`,
	} {
		st, b := q(base, limit)
		expect(t, st, 400, b)
	}
	// Valid values, including one far beyond machine int range, are
	// accepted; a huge nresults simply never truncates.
	for _, limit := range []string{
		`<a:limit><a:nresults>0</a:nresults></a:limit>`,
		`<a:limit><a:nresults>1</a:nresults></a:limit>`,
		`<a:limit><a:nresults>0001</a:nresults></a:limit>`,
		`<a:limit><a:nresults>999999999999999999999999</a:nresults></a:limit>`,
	} {
		st, b := q(base, limit)
		expect(t, st, 207, b)
		has(t, b, "1.vcf")
	}
}

func TestPutContentTypeVersionPrecondition(t *testing.T) {
	c := &client{t, newServer(t).URL}
	c.req("MKCALENDAR", "/dav/calendars/alice/v/", "")
	body := event("v1", "one", "20260301T120000Z", "20260301T130000Z", "")
	// RFC 4791 5.3.2.1: an unsupported media type version violates
	// supported-calendar-data, not valid-calendar-data.
	for _, version := range []string{"1.0", "9.9"} {
		st, b, _ := c.req("PUT", "/dav/calendars/alice/v/"+version+".ics", body, "Content-Type", "text/calendar; version="+version)
		expect(t, st, 403, b)
		has(t, b, "supported-calendar-data")
		lacks(t, b, "valid-calendar-data")
	}
	st, b, _ := c.req("PUT", "/dav/calendars/alice/v/ok.ics", body, "Content-Type", "text/calendar; charset=utf-8; version=2.0")
	expect(t, st, 201, b)
	c.req("MKCOL", "/dav/addressbooks/alice/vab/", `<mkcol xmlns="DAV:" xmlns:c="urn:ietf:params:xml:ns:carddav"><set><prop><resourcetype><collection/><c:addressbook/></resourcetype></prop></set></mkcol>`)
	st, b, _ = c.req("PUT", "/dav/addressbooks/alice/vab/bad.vcf", vcf, "Content-Type", "text/vcard; version=9.9")
	expect(t, st, 403, b)
	has(t, b, "supported-address-data")
	st, b, _ = c.req("PUT", "/dav/addressbooks/alice/vab/ok.vcf", vcf, "Content-Type", "text/vcard; version=3.0")
	expect(t, st, 201, b)
}

func TestCardConversionRefusal(t *testing.T) {
	c := &client{t, newServer(t).URL}
	c.req("MKCOL", "/dav/addressbooks/alice/cv/", `<mkcol xmlns="DAV:" xmlns:a="urn:ietf:params:xml:ns:carddav"><set><prop><resourcetype><collection/><a:addressbook/></resourcetype></prop></set></mkcol>`)
	card := func(version, uid string) string {
		return "BEGIN:VCARD\r\nVERSION:" + version + "\r\nUID:" + uid + "\r\nFN:Conversion\r\nN:Conversion;;;;\r\nEND:VCARD\r\n"
	}
	c.req("PUT", "/dav/addressbooks/alice/cv/v3.vcf", card("3.0", "cv3"), "Content-Type", "text/vcard; version=3.0")
	c.req("PUT", "/dav/addressbooks/alice/cv/v4.vcf", card("4.0", "cv4"), "Content-Type", "text/vcard; version=4.0")

	// RFC 6352 6.2: the served media type names the version of the data.
	for _, tc := range []struct{ path, version, other string }{
		{"/dav/addressbooks/alice/cv/v3.vcf", "3.0", "4.0"},
		{"/dav/addressbooks/alice/cv/v4.vcf", "4.0", "3.0"},
	} {
		st, b, h := c.req("GET", tc.path, "")
		expect(t, st, 200, b)
		if ct := h["Content-Type"]; len(ct) == 0 || !strings.Contains(ct[0], "version="+tc.version) {
			t.Errorf("GET %s Content-Type = %v, want version=%s", tc.path, ct, tc.version)
		}
		// A matching or version-less Accept is served.
		st, b, _ = c.req("GET", tc.path, "", "Accept", "text/vcard; version="+tc.version)
		expect(t, st, 200, b)
		st, b, _ = c.req("GET", tc.path, "", "Accept", "text/vcard")
		expect(t, st, 200, b)
		// RFC 6352 5.1: a cross-version Accept the server cannot convert
		// fails with supported-address-data-conversion and leaks no data.
		st, b, _ = c.req("GET", tc.path, "", "Accept", "text/vcard; version="+tc.other)
		expect(t, st, 403, b)
		has(t, b, "supported-address-data-conversion")
		lacks(t, b, "BEGIN:VCARD")
	}

	multiget := func(href, contentType, version string) (int, string) {
		body := `<a:addressbook-multiget xmlns:a="urn:ietf:params:xml:ns:carddav" xmlns:d="DAV:"><d:prop><d:getetag/><a:address-data content-type="` + contentType + `" version="` + version + `"/></d:prop><d:href>` + href + `</d:href></a:addressbook-multiget>`
		st, b, _ := c.req("REPORT", "/dav/addressbooks/alice/cv/", body, "Depth", "0")
		return st, b
	}
	// A matching requested version returns the data, tagged with its version.
	st, b := multiget("/dav/addressbooks/alice/cv/v3.vcf", "text/vcard", "3.0")
	expect(t, st, 207, b)
	has(t, b, `<A:address-data version="3.0"`, "BEGIN:VCARD")
	st, b = multiget("/dav/addressbooks/alice/cv/v4.vcf", "text/vcard", "4.0")
	expect(t, st, 207, b)
	has(t, b, `<A:address-data version="4.0"`, "BEGIN:VCARD")
	// A cross-version request refuses per href with the conversion
	// precondition and no data (RFC 6352 5.1).
	st, b = multiget("/dav/addressbooks/alice/cv/v3.vcf", "text/vcard", "4.0")
	expect(t, st, 207, b)
	has(t, b, "supported-address-data-conversion", "HTTP/1.1 403")
	lacks(t, b, "BEGIN:VCARD")
	st, b = multiget("/dav/addressbooks/alice/cv/v4.vcf", "text/vcard", "3.0")
	expect(t, st, 207, b)
	has(t, b, "supported-address-data-conversion")
	lacks(t, b, "BEGIN:VCARD")
	// A format the server does not support at all fails the whole report
	// with supported-address-data (RFC 6352 6.3.2.1).
	st, b = multiget("/dav/addressbooks/alice/cv/v3.vcf", "application/vcard+xml", "4.0")
	expect(t, st, 403, b)
	has(t, b, "supported-address-data")
	lacks(t, b, "supported-address-data-conversion")
	st, b = multiget("/dav/addressbooks/alice/cv/v3.vcf", "text/vcard", "9.9")
	expect(t, st, 403, b)
	has(t, b, "supported-address-data")

	// The same rules apply to addressbook-query.
	query := func(uid, version string) (int, string) {
		body := `<a:addressbook-query xmlns:a="urn:ietf:params:xml:ns:carddav" xmlns:d="DAV:"><d:prop><d:getetag/><a:address-data content-type="text/vcard" version="` + version + `"/></d:prop><a:filter><a:prop-filter name="UID"><a:text-match>` + uid + `</a:text-match></a:prop-filter></a:filter></a:addressbook-query>`
		st, b, _ := c.req("REPORT", "/dav/addressbooks/alice/cv/", body, "Depth", "1")
		return st, b
	}
	st, b = query("cv4", "4.0")
	expect(t, st, 207, b)
	has(t, b, `<A:address-data version="4.0"`, "BEGIN:VCARD")
	st, b = query("cv4", "3.0")
	expect(t, st, 207, b)
	has(t, b, "supported-address-data-conversion")
	lacks(t, b, "BEGIN:VCARD")
}
