package dav_test

import (
	"strings"
	"testing"
)

func httpQueryTimezone(tzid string) string {
	return "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VTIMEZONE\r\nTZID:" + tzid + "\r\n" +
		"BEGIN:STANDARD\r\nDTSTART:19700101T000000\r\nTZOFFSETFROM:+0200\r\nTZOFFSETTO:+0200\r\n" +
		"END:STANDARD\r\nEND:VTIMEZONE\r\nEND:VCALENDAR\r\n"
}

func httpQueryZoneOnly(tzid string) string {
	return "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VTIMEZONE\r\nTZID:" + tzid + "\r\nEND:VTIMEZONE\r\nEND:VCALENDAR\r\n"
}

func TestCalendarQueryTimezonePrecondition(t *testing.T) {
	c := &client{t, newServer(t).URL}
	st, body, _ := c.req("MKCALENDAR", "/dav/calendars/alice/tzquery/", "")
	expect(t, st, 201, body)
	query := func(elements string) (int, string) {
		body := `<c:calendar-query ` + calNS + `><d:prop><d:getetag/></d:prop>` +
			`<c:filter><c:comp-filter name="VCALENDAR"><c:comp-filter name="VEVENT"/></c:comp-filter></c:filter>` +
			elements + `</c:calendar-query>`
		st, body, _ := c.req("REPORT", "/dav/calendars/alice/tzquery/", body, "Depth", "1")
		return st, body
	}
	zone := httpQueryTimezone("Query")
	escaped := strings.ReplaceAll(zone, "\r\n", "&#13;&#10;")
	for _, test := range []struct {
		name    string
		element string
	}{
		{name: "plain", element: "<c:timezone>" + zone + "</c:timezone>"},
		{name: "escaped", element: "<c:timezone>" + escaped + "</c:timezone>"},
		{name: "CDATA", element: "<c:timezone><![CDATA[" + zone + "]]></c:timezone>"},
		{name: "valid unsupported zone", element: "<c:timezone>" + httpQueryZoneOnly("Custom/Unsupported") + "</c:timezone>"},
	} {
		t.Run(test.name, func(t *testing.T) {
			st, body := query(test.element)
			expect(t, st, 207, body)
		})
	}

	duplicateZone := strings.Replace(zone, "END:VCALENDAR", "BEGIN:VTIMEZONE\r\nTZID:Second\r\nEND:VTIMEZONE\r\nEND:VCALENDAR", 1)
	for _, test := range []struct {
		name    string
		element string
	}{
		{name: "duplicate elements", element: "<c:timezone>" + zone + "</c:timezone><c:timezone>" + zone + "</c:timezone>"},
		{name: "empty", element: "<c:timezone/>"},
		{name: "malformed", element: "<c:timezone>not a calendar</c:timezone>"},
		{name: "duplicate VTIMEZONE", element: "<c:timezone>" + duplicateZone + "</c:timezone>"},
		{name: "nested element", element: "<c:timezone><c:nested/></c:timezone>"},
	} {
		t.Run(test.name, func(t *testing.T) {
			st, body := query(test.element)
			expect(t, st, 403, body)
			has(t, body, "valid-calendar-data")
			lacks(t, body, "valid-filter")
		})
	}
}
