package dav_test

import (
	"regexp"
	"strconv"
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
	st, b, _ = c.req("REPORT", "/dav/calendars/alice/b/", strings.Replace(body, tokA, "tag:msoll.eu,2027:whitegopher:sync:99:99", 1), "Depth", "0")
	expect(t, st, 403, b)
	has(t, b, "valid-sync-token")
}

func TestSyncTokenProtectedProperty(t *testing.T) {
	c := &client{t, newServer(t).URL}
	st, b, _ := c.req("MKCALENDAR", "/dav/calendars/alice/protected/", `<c:mkcalendar xmlns:c="urn:ietf:params:xml:ns:caldav" xmlns:d="DAV:"><d:set><d:prop><d:displayname>Original</d:displayname></d:prop></d:set></c:mkcalendar>`)
	expect(t, st, 201, b)
	before := syncTokenOf(t, c, "/dav/calendars/alice/protected/")
	for _, operation := range []string{"set", "remove"} {
		st, b, _ = c.req("PROPPATCH", "/dav/calendars/alice/protected/", `<d:propertyupdate xmlns:d="DAV:"><d:`+operation+`><d:prop><d:sync-token>tag:msoll.eu,2027:whitegopher:sync:1:1</d:sync-token></d:prop></d:`+operation+`></d:propertyupdate>`)
		expect(t, st, 207, b)
		has(t, b, "403 Forbidden", "cannot-modify-protected-property")
		if after := syncTokenOf(t, c, "/dav/calendars/alice/protected/"); after != before {
			t.Fatalf("%s sync-token changed token %q -> %q", operation, before, after)
		}
	}
	st, b, _ = c.req("PROPPATCH", "/dav/calendars/alice/protected/", `<d:propertyupdate xmlns:d="DAV:"><d:set><d:prop><d:displayname>Changed</d:displayname><d:sync-token>tag:msoll.eu,2027:whitegopher:sync:1:1</d:sync-token></d:prop></d:set></d:propertyupdate>`)
	expect(t, st, 207, b)
	has(t, b, "403 Forbidden", "424 Failed Dependency", "cannot-modify-protected-property")
	st, b, _ = c.req("PROPFIND", "/dav/calendars/alice/protected/", `<d:propfind xmlns:d="DAV:"><d:prop><d:displayname/><d:sync-token/></d:prop></d:propfind>`, "Depth", "0")
	expect(t, st, 207, b)
	has(t, b, "Original", before)
	lacks(t, b, "Changed")
}

func TestExtendedMKCOLPropertyFailureResponse(t *testing.T) {
	c := &client{t, newServer(t).URL}
	tests := []struct {
		name         string
		path         string
		body         string
		failing      string
		precondition string
		dependents   []string
	}{
		{
			name:         "resource type",
			path:         "/dav/calendars/alice/mkcol-bad-type/",
			body:         `<D:mkcol xmlns:D="DAV:" xmlns:X="urn:example:test"><D:set><D:prop><D:resourcetype><D:collection/></D:resourcetype><D:displayname>dependent</D:displayname><X:order>dependent</X:order><X:dead>dependent</X:dead></D:prop></D:set></D:mkcol>`,
			failing:      "<D:resourcetype/>",
			precondition: "valid-resourcetype",
			dependents:   []string{"<D:displayname/>", `<order xmlns="urn:example:test"/>`, `<dead xmlns="urn:example:test"/>`},
		},
		{
			name:         "protected property",
			path:         "/dav/calendars/alice/mkcol-protected/",
			body:         `<D:mkcol xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:X="urn:example:test"><D:set><D:prop><D:getetag>client</D:getetag></D:prop></D:set><D:set><D:prop><D:resourcetype><D:collection/><C:calendar/></D:resourcetype><D:displayname>dependent</D:displayname><X:order>dependent</X:order></D:prop></D:set></D:mkcol>`,
			failing:      "<D:getetag/>",
			precondition: "cannot-modify-protected-property",
			dependents:   []string{"<D:resourcetype/>", "<D:displayname/>", `<order xmlns="urn:example:test"/>`},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			st, b, _ := c.req("MKCOL", test.path, test.body)
			expect(t, st, 207, b)
			has(t, b, "<D:mkcol-response")
			lacks(t, b, "<D:multistatus")
			propstat := func(name string) string {
				m := regexp.MustCompile(`<D:propstat><D:prop>` + regexp.QuoteMeta(name) + `</D:prop>.*?</D:propstat>`).FindString(b)
				if m == "" {
					t.Fatalf("missing propstat for %s in %s", name, b)
				}
				return m
			}
			failure := propstat(test.failing)
			has(t, failure, "403 Forbidden", test.precondition)
			for _, name := range test.dependents {
				has(t, propstat(name), "424 Failed Dependency")
			}
			st, b, _ = c.req("PROPFIND", test.path, "", "Depth", "0")
			expect(t, st, 404, b)
		})
	}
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

	// RFC 6352 8.7: multiget without any href is a bad request.
	st, b, _ = c.req("REPORT", "/dav/addressbooks/alice/cv/", `<a:addressbook-multiget xmlns:a="urn:ietf:params:xml:ns:carddav" xmlns:d="DAV:"><d:prop><d:getetag/><a:address-data/></d:prop></a:addressbook-multiget>`)
	expect(t, st, 400, b)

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

func TestCardFilterEmptyAndGroupSelectors(t *testing.T) {
	c := &client{t, newServer(t).URL}
	c.req("MKCOL", "/dav/addressbooks/alice/cf/", `<mkcol xmlns="DAV:" xmlns:a="urn:ietf:params:xml:ns:carddav"><set><prop><resourcetype><collection/><a:addressbook/></resourcetype></prop></set></mkcol>`)
	card := func(uid, fn string, extra ...string) string {
		lines := []string{"BEGIN:VCARD", "VERSION:3.0", "UID:" + uid, "FN:" + fn, "N:;" + fn + ";;;"}
		lines = append(lines, extra...)
		lines = append(lines, "END:VCARD")
		return strings.Join(lines, "\r\n") + "\r\n"
	}
	c.req("PUT", "/dav/addressbooks/alice/cf/a.vcf", card("cfa", "Alpha", "EMAIL;TYPE=HOME:a@x.example", "TEL;TYPE=WORK:+111", "X-ABC.TEL;TYPE=WORK:+999", "NICKNAME:Al"))
	c.req("PUT", "/dav/addressbooks/alice/cf/b.vcf", card("cfb", "Beta", "EMAIL;TYPE=WORK:b@x.example", "TEL;TYPE=HOME:+222"))
	c.req("PUT", "/dav/addressbooks/alice/cf/g.vcf", card("cfg", "Gamma", "TEL:+333", "X-ABC.TEL;TYPE=HOME:+888"))

	query := func(filter string) (int, string) {
		body := `<a:addressbook-query xmlns:a="urn:ietf:params:xml:ns:carddav" xmlns:d="DAV:"><d:prop><d:getetag/></d:prop>` + filter + `</a:addressbook-query>`
		st, b, _ := c.req("REPORT", "/dav/addressbooks/alice/cf/", body, "Depth", "1")
		return st, b
	}
	// RFC 6352 10.5.1: an empty prop-filter matches when the named
	// property exists.
	st, b := query(`<a:filter><a:prop-filter name="EMAIL"/></a:filter>`)
	expect(t, st, 207, b)
	has(t, b, "a.vcf", "b.vcf")
	lacks(t, b, "g.vcf")
	st, b = query(`<a:filter><a:prop-filter name="NICKNAME"/></a:filter>`)
	expect(t, st, 207, b)
	has(t, b, "a.vcf")
	lacks(t, b, "b.vcf", "g.vcf")
	// RFC 6352 10.5.2: an empty param-filter matches when the named
	// parameter exists.
	st, b = query(`<a:filter><a:prop-filter name="EMAIL"><a:param-filter name="TYPE"/></a:prop-filter></a:filter>`)
	expect(t, st, 207, b)
	has(t, b, "a.vcf", "b.vcf")
	lacks(t, b, "g.vcf")
	// test="allof" on the top-level filter is valid (RFC 6352 10.5).
	st, b = query(`<a:filter test="allof"><a:prop-filter name="FN"><a:text-match>Alpha</a:text-match></a:prop-filter><a:prop-filter name="EMAIL"/></a:filter>`)
	expect(t, st, 207, b)
	has(t, b, "a.vcf")
	lacks(t, b, "b.vcf", "g.vcf")
	// RFC 6352 10.5.1: a name without a group prefix matches properties
	// with any group prefix.
	st, b = query(`<a:filter><a:prop-filter name="TEL"/></a:filter>`)
	expect(t, st, 207, b)
	has(t, b, "a.vcf", "b.vcf", "g.vcf")
	// A name with a group prefix matches exactly that group and name.
	st, b = query(`<a:filter><a:prop-filter name="X-ABC.TEL"/></a:filter>`)
	expect(t, st, 207, b)
	has(t, b, "a.vcf", "g.vcf")
	lacks(t, b, "b.vcf")
	st, b = query(`<a:filter><a:prop-filter name="X-ABC.TEL"><a:is-not-defined/></a:prop-filter></a:filter>`)
	expect(t, st, 207, b)
	has(t, b, "b.vcf")
	lacks(t, b, "a.vcf", "g.vcf")
	// Group prefixes compare case-insensitively.
	st, b = query(`<a:filter><a:prop-filter name="x-abc.tel"/></a:filter>`)
	expect(t, st, 207, b)
	has(t, b, "a.vcf", "g.vcf")
	lacks(t, b, "b.vcf")
}

func TestCalendarTimezonePrecondition(t *testing.T) {
	c := &client{t, newServer(t).URL}
	c.req("MKCALENDAR", "/dav/calendars/alice/tz/", "")
	valid := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VTIMEZONE\r\nTZID:TestZone\r\nBEGIN:STANDARD\r\nDTSTART:19701101T020000\r\nTZOFFSETFROM:+0000\r\nTZOFFSETTO:+0000\r\nEND:STANDARD\r\nEND:VTIMEZONE\r\nEND:VCALENDAR\r\n"
	patch := func(value string) (int, string) {
		body := `<d:propertyupdate xmlns:d="DAV:" xmlns:c="urn:ietf:params:xml:ns:caldav"><d:set><d:prop><c:calendar-timezone>` + value + `</c:calendar-timezone></d:prop></d:set></d:propertyupdate>`
		st, b, _ := c.req("PROPPATCH", "/dav/calendars/alice/tz/", body)
		return st, b
	}
	// A valid timezone is stored.
	st, b := patch(valid)
	expect(t, st, 207, b)
	has(t, b, "HTTP/1.1 200")
	// RFC 4791 5.3.2.1: an invalid calendar-timezone fails the
	// valid-calendar-data precondition and changes nothing.
	for _, bad := range []string{"", "not an iCalendar object", "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nEND:VCALENDAR\r\n"} {
		st, b = patch(bad)
		expect(t, st, 207, b)
		has(t, b, "valid-calendar-data")
		lacks(t, b, "HTTP/1.1 200")
	}
	st, b, _ = c.req("PROPFIND", "/dav/calendars/alice/tz/", `<propfind xmlns="DAV:" xmlns:c="urn:ietf:params:xml:ns:caldav"><prop><c:calendar-timezone/></prop></propfind>`, "Depth", "0")
	expect(t, st, 207, b)
	has(t, b, "TestZone")
	// MKCALENDAR with an invalid timezone fails the same precondition
	// and creates nothing.
	mkbody := func(value string) string {
		return `<c:mkcalendar xmlns:d="DAV:" xmlns:c="urn:ietf:params:xml:ns:caldav"><d:set><d:prop><d:resourcetype><d:collection/><c:calendar/></d:resourcetype><c:calendar-timezone>` + value + `</c:calendar-timezone></d:prop></d:set></c:mkcalendar>`
	}
	st, b, _ = c.req("MKCALENDAR", "/dav/calendars/alice/tzbad/", mkbody("not an iCalendar object"))
	expect(t, st, 207, b)
	has(t, b, "valid-calendar-data")
	st, b, _ = c.req("PROPFIND", "/dav/calendars/alice/tzbad/", `<propfind xmlns="DAV:"><prop><resourcetype/></prop></propfind>`, "Depth", "0")
	expect(t, st, 404, b)
	// MKCALENDAR with a valid timezone creates the collection.
	st, b, _ = c.req("MKCALENDAR", "/dav/calendars/alice/tzok/", mkbody(valid))
	expect(t, st, 201, b)
}

func TestCalendarDataNovalueAndEmptyComp(t *testing.T) {
	c := &client{t, newServer(t).URL}
	c.req("MKCALENDAR", "/dav/calendars/alice/cd/", "")
	event := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VEVENT\r\nUID:cd1\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260601T100000Z\r\nSUMMARY:Selection\r\nX-PROP;X-META=metadata:secret-value\r\nEND:VEVENT\r\nBEGIN:X-EXT\r\nX-CPROP;X-META=cm:component-value\r\nEND:X-EXT\r\nEND:VCALENDAR\r\n"
	c.req("PUT", "/dav/calendars/alice/cd/e.ics", event, "Content-Type", "text/calendar; charset=utf-8")
	query := func(data string) (int, string) {
		body := `<c:calendar-query xmlns:d="DAV:" xmlns:c="urn:ietf:params:xml:ns:caldav"><d:prop><c:calendar-data>` + data + `</c:calendar-data></d:prop><c:filter><c:comp-filter name="VCALENDAR"><c:comp-filter name="VEVENT"/></c:comp-filter></c:filter></c:calendar-query>`
		st, b, _ := c.req("REPORT", "/dav/calendars/alice/cd/", body, "Depth", "1")
		return st, b
	}
	// RFC 4791 9.6.4: novalue="yes" returns name and parameters with a
	// trailing colon and no value.
	st, b := query(`<c:comp name="VCALENDAR"><c:comp name="VEVENT"><c:prop name="X-PROP" novalue="yes"/></c:comp></c:comp>`)
	expect(t, st, 207, b)
	has(t, b, "X-PROP;X-META=metadata:")
	lacks(t, b, "secret-value")
	// An empty comp returns the component with all its properties.
	st, b = query(`<c:comp name="VCALENDAR"><c:comp name="X-EXT"/></c:comp>`)
	expect(t, st, 207, b)
	has(t, b, "X-CPROP;X-META=cm:component-value")
	lacks(t, b, "SUMMARY")
}

func TestAddressDataSelection(t *testing.T) {
	c := &client{t, newServer(t).URL}
	c.req("MKCOL", "/dav/addressbooks/alice/as/", `<mkcol xmlns="DAV:" xmlns:a="urn:ietf:params:xml:ns:carddav"><set><prop><resourcetype><collection/><a:addressbook/></resourcetype></prop></set></mkcol>`)
	card := "BEGIN:VCARD\r\nVERSION:3.0\r\nUID:as1\r\nFN:Selection\r\nN:Selection;;;;\r\nTEL;TYPE=VOICE:+100\r\nX-ABC.TEL;TYPE=WORK:+999\r\nX-PROP;X-META=meta:property-value\r\nX-FOLD;X-META=m:\r\n folded-value\r\nx-abc.X-FOLDED\r\n ;X-META=m2:folded-group-value\r\nEND:VCARD\r\n"
	c.req("PUT", "/dav/addressbooks/alice/as/c.vcf", card, "Content-Type", "text/vcard; version=3.0")
	query := func(data string) (int, string) {
		body := `<a:addressbook-query xmlns:a="urn:ietf:params:xml:ns:carddav" xmlns:d="DAV:"><d:prop><a:address-data>` + data + `</a:address-data></d:prop><a:filter><a:prop-filter name="UID"><a:text-match>as1</a:text-match></a:prop-filter></a:filter></a:addressbook-query>`
		st, b, _ := c.req("REPORT", "/dav/addressbooks/alice/as/", body, "Depth", "1")
		return st, b
	}
	// RFC 6352 10.4: no prop children returns the resource in its
	// entirety; allprop does the same.
	st, b := query(``)
	expect(t, st, 207, b)
	has(t, b, "VERSION:3.0", "FN:Selection", "X-PROP;X-META=meta:property-value")
	st, b = query(`<a:allprop/>`)
	expect(t, st, 207, b)
	has(t, b, "VERSION:3.0", "TEL;TYPE=VOICE:+100")
	// A single selector returns only that property (RFC 6352 10.4.2).
	st, b = query(`<a:prop name="FN"/>`)
	expect(t, st, 207, b)
	has(t, b, "FN:Selection")
	lacks(t, b, "VERSION:3.0", "UID:as1", "TEL")
	// Selectors are case-insensitive and duplicates collapse.
	st, b = query(`<a:prop name="fn"/><a:prop name="FN"/>`)
	expect(t, st, 207, b)
	has(t, b, "FN:Selection")
	lacks(t, b, "TEL")
	if strings.Count(b, "FN:Selection") != 1 {
		t.Errorf("duplicate selector duplicated output: %s", b)
	}
	// novalue="yes" emits name and parameters with a trailing colon.
	st, b = query(`<a:prop name="X-PROP" novalue="yes"/>`)
	expect(t, st, 207, b)
	has(t, b, "X-PROP;X-META=meta:")
	lacks(t, b, "property-value")
	// RFC 6352 10.4.2: a bare name matches any group; a prefixed name
	// matches exactly that group.
	st, b = query(`<a:prop name="TEL"/>`)
	expect(t, st, 207, b)
	has(t, b, "TEL;TYPE=VOICE:+100", "X-ABC.TEL;TYPE=WORK:+999")
	st, b = query(`<a:prop name="X-ABC.TEL"/>`)
	expect(t, st, 207, b)
	has(t, b, "X-ABC.TEL;TYPE=WORK:+999")
	lacks(t, b, "TEL;TYPE=VOICE")
	st, b = query(`<a:prop name="x-abc.tel"/>`)
	expect(t, st, 207, b)
	has(t, b, "X-ABC.TEL;TYPE=WORK:+999")
	// Folded content lines: the group prefix is still honored, a matched
	// line keeps its folded form, and novalue unfolds to preserve the
	// parameters while dropping the value.
	st, b = query(`<a:prop name="X-FOLDED"/>`)
	expect(t, st, 207, b)
	has(t, b, "x-abc.X-FOLDED", ";X-META=m2:folded-group-value")
	st, b = query(`<a:prop name="x-abc.x-folded"/>`)
	expect(t, st, 207, b)
	has(t, b, "x-abc.X-FOLDED")
	st, b = query(`<a:prop name="X-FOLD" novalue="yes"/>`)
	expect(t, st, 207, b)
	has(t, b, "X-FOLD;X-META=m:")
	lacks(t, b, "folded-value")
	st, b = query(`<a:prop name="X-ABC.X-FOLDED" novalue="yes"/>`)
	expect(t, st, 207, b)
	has(t, b, "x-abc.X-FOLDED;X-META=m2:")
	lacks(t, b, "folded-group-value")
	// Malformed selections are rejected.
	st, b = query(`<a:prop/>`)
	expect(t, st, 400, b)
	st, b = query(`<a:prop name="FN" novalue="maybe"/>`)
	expect(t, st, 400, b)
	st, b = query(`<a:allprop/><a:prop name="FN"/>`)
	expect(t, st, 400, b)
	st, b = query(`<a:unknown/>`)
	expect(t, st, 400, b)
}

func TestCollationDefaults(t *testing.T) {
	c := &client{t, newServer(t).URL}
	c.req("MKCALENDAR", "/dav/calendars/alice/col/", "")
	event := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VEVENT\r\nUID:col1\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260601T100000Z\r\nSUMMARY:\u00C4pfel\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	c.req("PUT", "/dav/calendars/alice/col/e.ics", event, "Content-Type", "text/calendar; charset=utf-8")
	calQuery := func(collation, needle string) (int, string) {
		attr := ""
		if collation != "" {
			attr = ` collation="` + collation + `"`
		}
		body := `<c:calendar-query xmlns:d="DAV:" xmlns:c="urn:ietf:params:xml:ns:caldav"><d:prop><d:getetag/></d:prop><c:filter><c:comp-filter name="VCALENDAR"><c:comp-filter name="VEVENT"><c:prop-filter name="SUMMARY"><c:text-match` + attr + `>` + needle + `</c:text-match></c:prop-filter></c:comp-filter></c:comp-filter></c:filter></c:calendar-query>`
		st, b, _ := c.req("REPORT", "/dav/calendars/alice/col/", body, "Depth", "1")
		return st, b
	}
	// RFC 4791 7.5: an absent or "default" collation means
	// i;ascii-casemap, which folds only US-ASCII letters (RFC 4790 9.2),
	// so Ä and ä do not match.
	st, b := calQuery("", "\u00E4PFEL")
	expect(t, st, 207, b)
	lacks(t, b, "e.ics")
	st, b = calQuery("default", "\u00E4PFEL")
	expect(t, st, 207, b)
	lacks(t, b, "e.ics")
	st, b = calQuery("i;ascii-casemap", "\u00E4PFEL")
	expect(t, st, 207, b)
	lacks(t, b, "e.ics")
	// ASCII letters still fold under the default collation.
	st, b = calQuery("", "\u00C4PFEL")
	expect(t, st, 207, b)
	has(t, b, "e.ics")
	// i;unicode-casemap folds by Unicode case.
	st, b = calQuery("i;unicode-casemap", "\u00E4PFEL")
	expect(t, st, 207, b)
	has(t, b, "e.ics")

	c.req("MKCOL", "/dav/addressbooks/alice/col/", `<mkcol xmlns="DAV:" xmlns:a="urn:ietf:params:xml:ns:carddav"><set><prop><resourcetype><collection/><a:addressbook/></resourcetype></prop></set></mkcol>`)
	card := "BEGIN:VCARD\r\nVERSION:3.0\r\nUID:col1\r\nFN:\u00C4pfel\r\nN:;\u00C4pfel;;;\r\nEND:VCARD\r\n"
	c.req("PUT", "/dav/addressbooks/alice/col/c.vcf", card, "Content-Type", "text/vcard; version=3.0")
	abQuery := func(collation, needle string) (int, string) {
		attr := ""
		if collation != "" {
			attr = ` collation="` + collation + `"`
		}
		body := `<a:addressbook-query xmlns:a="urn:ietf:params:xml:ns:carddav" xmlns:d="DAV:"><d:prop><d:getetag/></d:prop><a:filter><a:prop-filter name="FN"><a:text-match` + attr + `>` + needle + `</a:text-match></a:prop-filter></a:filter></a:addressbook-query>`
		st, b, _ := c.req("REPORT", "/dav/addressbooks/alice/col/", body, "Depth", "1")
		return st, b
	}
	// RFC 6352 10.5.4: the CardDAV default collation is
	// i;unicode-casemap, which folds Ä and ä together.
	st, b = abQuery("", "\u00E4PFEL")
	expect(t, st, 207, b)
	has(t, b, "c.vcf")
	st, b = abQuery("default", "\u00E4PFEL")
	expect(t, st, 207, b)
	has(t, b, "c.vcf")
	// An explicit i;ascii-casemap folds only ASCII.
	st, b = abQuery("i;ascii-casemap", "\u00E4PFEL")
	expect(t, st, 207, b)
	lacks(t, b, "c.vcf")
}

func TestUnicodeCasemapDecomposition(t *testing.T) {
	c := &client{t, newServer(t).URL}
	c.req("MKCALENDAR", "/dav/calendars/alice/uc/", "")
	event := func(uid, summary string) string {
		return "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VEVENT\r\nUID:" + uid + "\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260601T100000Z\r\nSUMMARY:" + summary + "\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	}
	c.req("PUT", "/dav/calendars/alice/uc/a.ics", event("uc1", "\u00C4"), "Content-Type", "text/calendar; charset=utf-8")
	c.req("PUT", "/dav/calendars/alice/uc/b.ics", event("uc2", "\u01C4"), "Content-Type", "text/calendar; charset=utf-8")
	calQuery := func(needle string) (int, string) {
		body := `<c:calendar-query xmlns:d="DAV:" xmlns:c="urn:ietf:params:xml:ns:caldav"><d:prop><d:getetag/></d:prop><c:filter><c:comp-filter name="VCALENDAR"><c:comp-filter name="VEVENT"><c:prop-filter name="SUMMARY"><c:text-match collation="i;unicode-casemap">` + needle + `</c:text-match></c:prop-filter></c:comp-filter></c:comp-filter></c:filter></c:calendar-query>`
		st, b, _ := c.req("REPORT", "/dav/calendars/alice/uc/", body, "Depth", "1")
		return st, b
	}
	// RFC 5051: i;unicode-casemap titlecases each codepoint and then
	// recursively decomposes it, so precomposed and decomposed forms
	// match.
	st, b := calQuery("A\u0308")
	expect(t, st, 207, b)
	has(t, b, "a.ics")
	lacks(t, b, "b.ics")
	// Titlecase mappings match (Ǆ, ǅ and ǆ are the same letter).
	st, b = calQuery("\u01C5")
	expect(t, st, 207, b)
	has(t, b, "b.ics")
	st, b = calQuery("\u01C6")
	expect(t, st, 207, b)
	has(t, b, "b.ics")
	// Decomposed sequences do not match the precomposed titlecase form.
	st, b = calQuery("Dz\u030C")
	expect(t, st, 207, b)
	lacks(t, b, "b.ics")
	st, b = calQuery("DZ\u030C")
	expect(t, st, 207, b)
	lacks(t, b, "b.ics")

	c.req("MKCOL", "/dav/addressbooks/alice/uc/", `<mkcol xmlns="DAV:" xmlns:a="urn:ietf:params:xml:ns:carddav"><set><prop><resourcetype><collection/><a:addressbook/></resourcetype></prop></set></mkcol>`)
	card := "BEGIN:VCARD\r\nVERSION:3.0\r\nUID:uc1\r\nFN:\u00C4\r\nN:;\u00C4;;;\r\nEND:VCARD\r\n"
	c.req("PUT", "/dav/addressbooks/alice/uc/c.vcf", card, "Content-Type", "text/vcard; version=3.0")
	body := `<a:addressbook-query xmlns:a="urn:ietf:params:xml:ns:carddav" xmlns:d="DAV:"><d:prop><d:getetag/></d:prop><a:filter><a:prop-filter name="FN"><a:text-match collation="i;unicode-casemap">` + "A\u0308" + `</a:text-match></a:prop-filter></a:filter></a:addressbook-query>`
	st, b, _ = c.req("REPORT", "/dav/addressbooks/alice/uc/", body, "Depth", "1")
	expect(t, st, 207, b)
	has(t, b, "c.vcf")
}

func TestPutCharsetUnsupported(t *testing.T) {
	c := &client{t, newServer(t).URL}
	c.req("MKCALENDAR", "/dav/calendars/alice/cs/", "")
	// RFC 5545 6: UTF-8 and US-ASCII must be accepted, in any case.
	for i, ct := range []string{"text/calendar; charset=utf-8", "text/calendar; charset=UTF-8", "text/calendar; charset=us-ascii", "text/calendar"} {
		ev := event("cs"+strconv.Itoa(i), "charset", "20260301T120000Z", "20260301T130000Z", "")
		st, b, _ := c.req("PUT", "/dav/calendars/alice/cs/ok"+strconv.Itoa(i)+".ics", ev, "Content-Type", ct)
		expect(t, st, 201, b)
	}
	// Any other declared charset cannot be honored: objects are stored
	// and returned verbatim as charset=utf-8, so the media type is
	// unsupported for the method (RFC 9110 15.5.16) and nothing is
	// stored.
	for _, ct := range []string{"text/calendar; charset=bogus-charset-xyz", "text/calendar; charset=iso-8859-1"} {
		ev := event("csbad", "charset", "20260301T120000Z", "20260301T130000Z", "")
		st, b, _ := c.req("PUT", "/dav/calendars/alice/cs/bad.ics", ev, "Content-Type", ct)
		expect(t, st, 415, b)
		st, b, _ = c.req("GET", "/dav/calendars/alice/cs/bad.ics", "")
		expect(t, st, 404, b)
	}
	// The same rule applies to vCard PUTs.
	c.req("MKCOL", "/dav/addressbooks/alice/cs/", `<mkcol xmlns="DAV:" xmlns:a="urn:ietf:params:xml:ns:carddav"><set><prop><resourcetype><collection/><a:addressbook/></resourcetype></prop></set></mkcol>`)
	st, b, _ := c.req("PUT", "/dav/addressbooks/alice/cs/bad.vcf", vcf, "Content-Type", "text/vcard; charset=iso-8859-1")
	expect(t, st, 415, b)
	st, b, _ = c.req("PUT", "/dav/addressbooks/alice/cs/ok.vcf", vcf, "Content-Type", "text/vcard; charset=utf-8")
	expect(t, st, 201, b)
}

func TestSyncLevelValidation(t *testing.T) {
	c := &client{t, newServer(t).URL}
	c.req("MKCALENDAR", "/dav/calendars/alice/sl/", "")
	c.req("PUT", "/dav/calendars/alice/sl/1.ics", event("sl1", "one", "20260301T120000Z", "20260301T130000Z", ""))
	report := func(levelXML string) (int, string) {
		body := `<d:sync-collection xmlns:d="DAV:"><d:sync-token></d:sync-token>` + levelXML + `<d:prop><d:getetag/></d:prop></d:sync-collection>`
		st, b, _ := c.req("REPORT", "/dav/calendars/alice/sl/", body, "Depth", "0")
		return st, b
	}
	// RFC 6578 6.3: the text MUST be "1" or "infinite".
	st, b := report(`<d:sync-level>1</d:sync-level>`)
	expect(t, st, 207, b)
	has(t, b, "1.ics")
	st, b = report(`<d:sync-level>infinite</d:sync-level>`)
	expect(t, st, 207, b)
	has(t, b, "1.ics")
	// A missing element, an empty element, and any other text violate
	// the RFC 6578 6.1 DTD and are bad requests.
	for _, levelXML := range []string{"", `<d:sync-level></d:sync-level>`, `<d:sync-level/>`, `<d:sync-level>2</d:sync-level>`, `<d:sync-level>0</d:sync-level>`, `<d:sync-level>banana</d:sync-level>`} {
		st, b = report(levelXML)
		expect(t, st, 400, b)
	}
}
