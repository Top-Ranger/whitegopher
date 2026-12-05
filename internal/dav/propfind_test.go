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
