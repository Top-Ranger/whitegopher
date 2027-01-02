package dav_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// TestTZURLNoNetworkAcrossServerOperations proves WP10.6 §5.5 end to end: an
// object whose VTIMEZONE carries a loopback-sensitive TZURL is stored (PUT,
// which indexes it), filtered (calendar-query REPORT), expanded
// (calendar-multiget with <c:expand>), and reported for free/busy without a
// single network request to the URL, and the embedded rules drive every
// result.
func TestTZURLNoNetworkAcrossServerOperations(t *testing.T) {
	var requests atomic.Int32
	loopback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		// A conflicting definition that must never be fetched.
		_, _ = w.Write([]byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VTIMEZONE\r\nTZID:Custom/TZURL\r\nBEGIN:STANDARD\r\nDTSTART:19700101T000000\r\nTZOFFSETFROM:+1200\r\nTZOFFSETTO:+1200\r\nEND:STANDARD\r\nEND:VTIMEZONE\r\nEND:VCALENDAR\r\n"))
	}))
	defer loopback.Close()

	c := &client{t, newServer(t).URL}
	zone := "BEGIN:VTIMEZONE\r\nTZID:Custom/TZURL\r\n" +
		"TZURL:" + loopback.URL + "\r\n" +
		"BEGIN:DAYLIGHT\r\nDTSTART:20000312T020000\r\nTZOFFSETFROM:-0500\r\nTZOFFSETTO:-0400\r\nRRULE:FREQ=YEARLY;BYMONTH=3;BYDAY=2SU\r\nEND:DAYLIGHT\r\n" +
		"BEGIN:STANDARD\r\nDTSTART:20001105T020000\r\nTZOFFSETFROM:-0400\r\nTZOFFSETTO:-0500\r\nRRULE:FREQ=YEARLY;BYMONTH=11;BYDAY=1SU\r\nEND:STANDARD\r\n" +
		"END:VTIMEZONE\r\n"
	object := timezoneFilterCalendar(zone + timezoneFilterEvent("tzurl",
		";TZID=Custom/TZURL:20260307T090000", ";TZID=Custom/TZURL:20260307T100000", "RRULE:FREQ=DAILY;COUNT=3\r\n"))
	path := putTimezoneFilterCollection(t, c, "tztzurl", "", map[string]string{"tzurl.ics": object})

	// PUT indexed the object; TZURL is preserved as data on a GET.
	st, stored, _ := c.req("GET", path+"tzurl.ics", "")
	expect(t, st, 200, stored)
	if !strings.Contains(stored, "TZURL:"+loopback.URL) {
		t.Fatalf("stored object lost its TZURL:\n%s", stored)
	}

	// calendar-query REPORT filters using the embedded rules: the first
	// instance is 03-07 09:00 standard (-0500) = 14:00 UTC.
	got := queryTimezoneFilterHrefs(t, c, path, "20260307T140000Z", "20260307T150000Z", "")
	requireTimezoneFilterHrefs(t, got, []string{"tzurl.ics"})
	// A window that only the URL's bogus +1200 would match returns nothing.
	got = queryTimezoneFilterHrefs(t, c, path, "20260306T210000Z", "20260306T220000Z", "")
	requireTimezoneFilterHrefs(t, got, []string{})

	// calendar-multiget with <c:expand> expands via the embedded rules to UTC.
	body := `<c:calendar-multiget ` + calNS + `><d:prop><c:calendar-data>` +
		`<c:expand start="20260307T000000Z" end="20260310T000000Z"/>` +
		`</c:calendar-data></d:prop><d:href>` + path + `tzurl.ics</d:href></c:calendar-multiget>`
	st, response, _ := c.req("REPORT", path, body, "Depth", "1")
	expect(t, st, 207, response)
	expanded := unfold(response)
	for _, want := range []string{"DTSTART:20260307T140000Z", "DTSTART:20260308T130000Z", "DTSTART:20260309T130000Z"} {
		if !strings.Contains(expanded, want) {
			t.Errorf("expansion missing %q:\n%s", want, expanded)
		}
	}
	if strings.Contains(expanded, "TZURL") || strings.Contains(expanded, "+1200") {
		t.Errorf("expansion leaked TZURL or the URL's offset:\n%s", expanded)
	}

	// free-busy-query REPORT computes busy time from the embedded rules.
	out := freeBusyReport(t, c, path, "20260308T000000Z", "20260309T000000Z")
	has(t, out, "FREEBUSY;FBTYPE=BUSY:20260308T130000Z/20260308T140000Z")

	// No operation dereferenced the TZURL.
	if got := requests.Load(); got != 0 {
		t.Fatalf("TZURL received %d requests across server operations, expected none", got)
	}
}

// TestExchangeDivergentZoneServerQuery proves WP10.6 §5.6 through the full
// query path: an Exchange-style Windows TZID whose embedded rules diverge from
// the CLDR default alias is filtered by its embedded rules, while the bare
// alias keeps the documented approximation.
func TestExchangeDivergentZoneServerQuery(t *testing.T) {
	c := &client{t, newServer(t).URL}
	// "Eastern Standard Time" CLDR-defaults to America/New_York (-0500/-0400).
	// The embedded definition fixes +0900, diverging from that alias.
	diverging := "BEGIN:VTIMEZONE\r\nTZID:Eastern Standard Time\r\n" +
		"BEGIN:STANDARD\r\nDTSTART:20200101T000000\r\nTZOFFSETFROM:+0900\r\nTZOFFSETTO:+0900\r\nEND:STANDARD\r\n" +
		"END:VTIMEZONE\r\n"
	objects := map[string]string{
		// Embedded +0900: 12:00 local = 03:00 UTC.
		"embedded.ics": timezoneFilterEmbeddedObject("embedded", diverging,
			";TZID=Eastern Standard Time:20260701T120000", ";TZID=Eastern Standard Time:20260701T130000", ""),
		// Bare alias (no VTIMEZONE in the object): New York July -0400 = 16:00 UTC.
		"bare.ics": timezoneFilterObject("bare",
			";TZID=Eastern Standard Time:20260701T120000", ";TZID=Eastern Standard Time:20260701T130000", ""),
	}
	path := putTimezoneFilterCollection(t, c, "tzexchange", "", objects)

	// Window containing only the embedded +0900 instant (03:00 UTC): the
	// embedded object matches; the bare-alias object (16:00 UTC) does not.
	got := queryTimezoneFilterHrefs(t, c, path, "20260701T020000Z", "20260701T040000Z", "")
	requireTimezoneFilterHrefs(t, got, []string{"embedded.ics"})

	// Window containing only the bare CLDR-alias instant (16:00 UTC): the bare
	// object matches; the embedded object (03:00 UTC) does not.
	got = queryTimezoneFilterHrefs(t, c, path, "20260701T150000Z", "20260701T170000Z", "")
	requireTimezoneFilterHrefs(t, got, []string{"bare.ics"})
}
