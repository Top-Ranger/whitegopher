package dav_test

import (
	"net/http"
	"strings"
	"testing"
)

// caldavtest 17.15: when the Allow header advertises POST, the response must
// also carry an Accept-Post header listing the media types POST accepts.
func TestOptionsAcceptPost(t *testing.T) {
	c := &client{t, newServer(t).URL}
	st, b, _ := c.req("MKCALENDAR", "/dav/calendars/alice/work/", `<c:mkcalendar xmlns:c="urn:ietf:params:xml:ns:caldav" xmlns:d="DAV:"><d:set><d:prop>
		<d:displayname>Work</d:displayname>
		<c:supported-calendar-component-set><c:comp name="VEVENT"/></c:supported-calendar-component-set></d:prop></d:set></c:mkcalendar>`)
	expect(t, st, 201, b)

	cases := []struct {
		path       string
		acceptPost string
	}{
		// XML sharing protocols (CS:share, DAV:share-resource, CS:invite-reply).
		{"/dav/", "application/xml, text/xml"},
		{"/dav/calendars/", "application/xml, text/xml"},
		{"/dav/calendars/alice/", "application/xml, text/xml"},
		{"/dav/calendars/alice/work/", "application/xml, text/xml"},
		// The scheduling outbox takes iTIP messages.
		{"/dav/calendars/alice/outbox/", "text/calendar"},
	}
	for _, tc := range cases {
		st, b, h := c.req("OPTIONS", tc.path, "")
		expect(t, st, 204, b)
		allow := http.Header(h).Get("Allow")
		if !strings.Contains(allow, "POST") {
			t.Fatalf("OPTIONS %s: Allow %q lacks POST", tc.path, allow)
		}
		if ap := http.Header(h).Get("Accept-Post"); ap != tc.acceptPost {
			t.Errorf("OPTIONS %s: Accept-Post %q, want %q", tc.path, ap, tc.acceptPost)
		}
	}

	// A 405 response listing POST must carry Accept-Post too.
	st, b, h := c.req("LOCK", "/dav/calendars/alice/work/", "")
	expect(t, st, 405, b)
	if ap := http.Header(h).Get("Accept-Post"); ap != "application/xml, text/xml" {
		t.Errorf("LOCK 405: Accept-Post %q, want %q", ap, "application/xml, text/xml")
	}

	// Where Allow has no POST (the site root), no Accept-Post is required.
	for _, p := range []string{"/"} {
		st, _, h := c.req("OPTIONS", p, "")
		if st != 204 && st != 200 {
			t.Fatalf("OPTIONS %s: status %d", p, st)
		}
		if ap := http.Header(h).Get("Accept-Post"); ap != "" {
			t.Errorf("OPTIONS %s: unexpected Accept-Post %q", p, ap)
		}
	}
}
