package dav_test

import (
	"strings"
	"testing"
)

func freeBusyReport(t *testing.T, c *client, path, start, end string) string {
	t.Helper()
	body := `<c:free-busy-query ` + calNS + `><c:time-range start="` + start + `" end="` + end + `"/></c:free-busy-query>`
	st, response, _ := c.req("REPORT", path, body)
	expect(t, st, 200, response)
	return unfold(response)
}

func TestFreeBusyUsesCollectionTimezoneFallback(t *testing.T) {
	c := &client{t, newServer(t).URL}
	objects := map[string]string{
		"floating.ics": timezoneFilterObject("floating", ":20260101T120000", ":20260101T130000", ""),
	}
	path := putTimezoneFilterCollection(t, c, "fbzone", timezoneFilterZone("Collection", "+0200"), objects)
	for _, target := range []string{path, path + "floating.ics"} {
		out := freeBusyReport(t, c, target, "20260101T103000Z", "20260101T113000Z")
		has(t, out, "FREEBUSY;FBTYPE=BUSY:20260101T103000Z/20260101T110000Z")
	}
	plain := putTimezoneFilterCollection(t, c, "fbplain", "", objects)
	out := freeBusyReport(t, c, plain, "20260101T103000Z", "20260101T113000Z")
	lacks(t, out, "FREEBUSY;")
}

func TestFreeBusyUsesPerUserSharingVariant(t *testing.T) {
	e := newSchedEnv(t, nil)
	a, b := e.alice, e.bob
	original := invite("fb-share", "Shared", "0", "TRANSP:OPAQUE\r\n")
	st, body, _ := a.req("PUT", "/dav/calendars/alice/main/fb-share.ics", original)
	expect(t, st, 201, body)
	st, body, _ = a.req("POST", "/dav/calendars/alice/main/", shareBody("set", "mailto:bob@example.com", "<CS:read/>"), "Content-Type", "application/xml")
	expect(t, st, 200, body)

	report := func(w who, path string) string {
		t.Helper()
		st, response, _ := w.req("REPORT", path, `<c:free-busy-query `+calNS+`><c:time-range start="20260310T000000Z" end="20260311T000000Z"/></c:free-busy-query>`)
		expect(t, st, 200, response)
		return unfold(response)
	}
	const collection = "/dav/calendars/bob/main/"
	const object = collection + "fb-share.ics"
	has(t, report(b, collection), "FREEBUSY;FBTYPE=BUSY:20260310T100000Z/20260310T110000Z")
	has(t, report(a, "/dav/calendars/alice/main/"), "FREEBUSY;FBTYPE=BUSY:20260310T100000Z/20260310T110000Z")

	st, projected, _ := b.req("GET", object, "")
	expect(t, st, 200, projected)
	private := strings.Replace(projected, "END:VEVENT", "TRANSP:TRANSPARENT\r\nEND:VEVENT", 1)
	st, body, _ = b.req("PUT", object, private)
	expect(t, st, 204, body)
	lacks(t, report(b, collection), "FREEBUSY;")
	lacks(t, report(b, object), "FREEBUSY;")
	has(t, report(a, "/dav/calendars/alice/main/"), "FREEBUSY;FBTYPE=BUSY:20260310T100000Z/20260310T110000Z")
}
