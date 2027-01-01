package dav_test

import "testing"

// RFC 4918 9.1: a non-empty PROPFIND body must contain exactly one of
// allprop, propname, prop.
func TestPropfindBodyValidation(t *testing.T) {
	c := &client{t, newServer(t).URL}
	c.req("MKCALENDAR", "/dav/calendars/alice/main/", `<c:mkcalendar xmlns:c="urn:ietf:params:xml:ns:caldav" xmlns:d="DAV:"><d:set><d:prop><d:resourcetype><d:collection/><c:calendar/></d:resourcetype></d:prop></d:set></c:mkcalendar>`)
	prop := `<propfind xmlns="DAV:"><prop><displayname/></prop></propfind>`
	cases := []struct {
		name string
		body string
		want int
	}{
		{"prop", prop, 207},
		{"allprop", `<propfind xmlns="DAV:"><allprop/></propfind>`, 207},
		{"propname", `<propfind xmlns="DAV:"><propname/></propfind>`, 207},
		{"empty body means allprop", "", 207},
		{"allprop+propname", `<propfind xmlns="DAV:"><allprop/><propname/></propfind>`, 400},
		{"allprop+prop", `<propfind xmlns="DAV:"><allprop/><prop><displayname/></prop></propfind>`, 400},
		{"no known element", `<propfind xmlns="DAV:"><undefined/></propfind>`, 400},
		{"not a propfind", `<other xmlns="DAV:"/>`, 400},
	}
	for _, tc := range cases {
		st, body, _ := c.req("PROPFIND", "/dav/calendars/alice/main/", tc.body, "Depth", "0")
		if st != tc.want {
			t.Errorf("%s: status %d, want %d; body: %s", tc.name, st, tc.want, body)
		}
	}
}

func TestSupportedReportSetDistinguishesCollectionsAndObjects(t *testing.T) {
	c := &client{t, newServer(t).URL}
	c.req("MKCALENDAR", "/dav/calendars/alice/main/", "")
	st, body, _ := c.req("PUT", "/dav/calendars/alice/main/event.ics", invite("report-set", "Report set", "0", ""))
	expect(t, st, 201, body)
	prop := `<propfind xmlns="DAV:"><prop><supported-report-set/></prop></propfind>`
	st, body, _ = c.req("PROPFIND", "/dav/calendars/alice/main/", prop, "Depth", "0")
	expect(t, st, 207, body)
	has(t, body, "sync-collection")
	st, body, _ = c.req("PROPFIND", "/dav/calendars/alice/main/event.ics", prop, "Depth", "0")
	expect(t, st, 207, body)
	has(t, body, "calendar-multiget")
	lacks(t, body, "sync-collection")
}
