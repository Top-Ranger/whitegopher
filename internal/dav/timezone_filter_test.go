package dav_test

import (
	"slices"
	"strings"
	"testing"
)

func timezoneFilterZone(tzid, offset string) string {
	return "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VTIMEZONE\r\nTZID:" + tzid + "\r\n" +
		"BEGIN:STANDARD\r\nDTSTART:19700101T000000\r\nTZOFFSETFROM:" + offset + "\r\nTZOFFSETTO:" + offset + "\r\n" +
		"END:STANDARD\r\nEND:VTIMEZONE\r\nEND:VCALENDAR\r\n"
}

func timezoneFilterCalendar(components ...string) string {
	return "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\n" + strings.Join(components, "") + "END:VCALENDAR\r\n"
}

func timezoneFilterEvent(uid, start, end, extra string) string {
	data := "BEGIN:VEVENT\r\nUID:" + uid + "\r\nDTSTAMP:20260101T000000Z\r\nDTSTART" + start + "\r\n"
	if end != "" {
		data += "DTEND" + end + "\r\n"
	}
	return data + extra + "END:VEVENT\r\n"
}

func timezoneFilterObject(uid, start, end, extra string) string {
	return timezoneFilterCalendar(timezoneFilterEvent(uid, start, end, extra))
}

func putTimezoneFilterCollection(t *testing.T, c *client, slug, timezone string, objects map[string]string) string {
	t.Helper()
	path := "/dav/calendars/alice/" + slug + "/"
	body := ""
	if timezone != "" {
		body = `<c:mkcalendar ` + calNS + `><d:set><d:prop><c:calendar-timezone>` + timezone + `</c:calendar-timezone></d:prop></d:set></c:mkcalendar>`
	}
	st, response, _ := c.req("MKCALENDAR", path, body)
	expect(t, st, 201, response)
	for name, data := range objects {
		st, response, _ = c.req("PUT", path+name, data)
		expect(t, st, 201, response)
	}
	return path
}

func queryTimezoneFilterHrefs(t *testing.T, c *client, path, start, end, timezone string) []string {
	t.Helper()
	body := `<c:calendar-query ` + calNS + `><d:prop><d:getetag/></d:prop>` +
		`<c:filter><c:comp-filter name="VCALENDAR"><c:comp-filter name="VEVENT">` +
		`<c:time-range start="` + start + `" end="` + end + `"/>` +
		`</c:comp-filter></c:comp-filter></c:filter>`
	if timezone != "" {
		body += `<c:timezone>` + timezone + `</c:timezone>`
	}
	body += `</c:calendar-query>`
	st, response, _ := c.req("REPORT", path, body, "Depth", "1")
	expect(t, st, 207, response)
	var got []string
	for _, href := range hrefs(response) {
		if strings.HasPrefix(href, path) {
			got = append(got, strings.TrimPrefix(href, path))
		}
	}
	slices.Sort(got)
	return got
}

func requireTimezoneFilterHrefs(t *testing.T, got, want []string) {
	t.Helper()
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("hrefs = %v, want %v", got, want)
	}
}

func TestCalendarQueryTimezoneFallbackHrefSets(t *testing.T) {
	c := &client{t, newServer(t).URL}
	objects := map[string]string{
		"floating.ics": timezoneFilterObject("floating", ":20260701T120000", ":20260701T130000", ""),
		"utc.ics":      timezoneFilterObject("utc", ":20260701T120000Z", ":20260701T130000Z", ""),
	}
	collectionZone := timezoneFilterZone("Collection", "+0300")
	queryZone := timezoneFilterZone("Query", "+0200")

	t.Run("collection", func(t *testing.T) {
		path := putTimezoneFilterCollection(t, c, "tzcollection", collectionZone, objects)
		got := queryTimezoneFilterHrefs(t, c, path, "20260701T090000Z", "20260701T093000Z", "")
		requireTimezoneFilterHrefs(t, got, []string{"floating.ics"})
	})
	t.Run("query overrides collection", func(t *testing.T) {
		path := putTimezoneFilterCollection(t, c, "tzoverride", collectionZone, objects)
		got := queryTimezoneFilterHrefs(t, c, path, "20260701T090000Z", "20260701T093000Z", queryZone)
		requireTimezoneFilterHrefs(t, got, []string{})
		got = queryTimezoneFilterHrefs(t, c, path, "20260701T100000Z", "20260701T103000Z", queryZone)
		requireTimezoneFilterHrefs(t, got, []string{"floating.ics"})
	})
	t.Run("explicit UTC ignores query", func(t *testing.T) {
		path := putTimezoneFilterCollection(t, c, "tzutcignore", collectionZone, objects)
		got := queryTimezoneFilterHrefs(t, c, path, "20260701T120000Z", "20260701T123000Z", queryZone)
		requireTimezoneFilterHrefs(t, got, []string{"utc.ics"})
	})
	t.Run("UTC default", func(t *testing.T) {
		path := putTimezoneFilterCollection(t, c, "tzutcdefault", "", objects)
		got := queryTimezoneFilterHrefs(t, c, path, "20260701T120000Z", "20260701T123000Z", "")
		requireTimezoneFilterHrefs(t, got, []string{"floating.ics", "utc.ics"})
		got = queryTimezoneFilterHrefs(t, c, path, "20260701T100000Z", "20260701T103000Z", "")
		requireTimezoneFilterHrefs(t, got, []string{})
	})
}

func TestCalendarQueryExplicitZoneHrefSets(t *testing.T) {
	c := &client{t, newServer(t).URL}
	fixed := timezoneFilterCalendar(
		"BEGIN:VTIMEZONE\r\nTZID:Custom/Fixed\r\nBEGIN:STANDARD\r\nDTSTART:19700101T000000\r\nTZOFFSETFROM:+0530\r\nTZOFFSETTO:+0530\r\nEND:STANDARD\r\nEND:VTIMEZONE\r\n",
		timezoneFilterEvent("fixed", ";TZID=Custom/Fixed:20260701T120000", ";TZID=Custom/Fixed:20260701T130000", ""),
	)
	objects := map[string]string{
		"fixed.ics":   fixed,
		"iana.ics":    timezoneFilterObject("iana", ";TZID=America/New_York:20260701T120000", ";TZID=America/New_York:20260701T130000", ""),
		"windows.ics": timezoneFilterObject("windows", ";TZID=Eastern Standard Time:20260701T120000", ";TZID=Eastern Standard Time:20260701T130000", ""),
		"utc.ics":     timezoneFilterObject("utc", ":20260701T120000Z", ":20260701T130000Z", ""),
	}
	path := putTimezoneFilterCollection(t, c, "tzexplicit", "", objects)
	queryZone := timezoneFilterZone("Query", "+0200")

	got := queryTimezoneFilterHrefs(t, c, path, "20260701T063000Z", "20260701T073000Z", queryZone)
	requireTimezoneFilterHrefs(t, got, []string{"fixed.ics"})
	got = queryTimezoneFilterHrefs(t, c, path, "20260701T160000Z", "20260701T170000Z", queryZone)
	requireTimezoneFilterHrefs(t, got, []string{"iana.ics", "windows.ics"})
	got = queryTimezoneFilterHrefs(t, c, path, "20260701T120000Z", "20260701T130000Z", queryZone)
	requireTimezoneFilterHrefs(t, got, []string{"utc.ics"})
}

func TestCalendarQueryDateHrefSets(t *testing.T) {
	c := &client{t, newServer(t).URL}
	objects := map[string]string{
		"date.ics": timezoneFilterObject("date", ";VALUE=DATE:20260701", ";VALUE=DATE:20260702", ""),
	}
	path := putTimezoneFilterCollection(t, c, "tzdate", "", objects)
	queryZone := timezoneFilterZone("Query", "+0200")

	got := queryTimezoneFilterHrefs(t, c, path, "20260701T000000Z", "20260702T000000Z", "")
	requireTimezoneFilterHrefs(t, got, []string{"date.ics"})
	got = queryTimezoneFilterHrefs(t, c, path, "20260701T000000Z", "20260701T020000Z", queryZone)
	requireTimezoneFilterHrefs(t, got, []string{"date.ics"})
	got = queryTimezoneFilterHrefs(t, c, path, "20260701T220000Z", "20260701T230000Z", queryZone)
	requireTimezoneFilterHrefs(t, got, []string{})
}

func TestCalendarQueryRecurrenceHrefSets(t *testing.T) {
	c := &client{t, newServer(t).URL}
	master := timezoneFilterEvent("override", ":20260301T090000Z", ":20260301T100000Z", "RRULE:FREQ=DAILY;COUNT=3\r\n")
	moved := timezoneFilterEvent("override", ":20260302T150000Z", ":20260302T160000Z", "RECURRENCE-ID:20260302T090000Z\r\n")
	objects := map[string]string{
		"iana.ics":     timezoneFilterObject("iana", ";TZID=America/New_York:20260307T090000", ";TZID=America/New_York:20260307T100000", "RRULE:FREQ=DAILY;COUNT=3\r\n"),
		"windows.ics":  timezoneFilterObject("windows", ";TZID=W. Europe Standard Time:20260328T090000", ";TZID=W. Europe Standard Time:20260328T100000", "RRULE:FREQ=DAILY;COUNT=3\r\n"),
		"floating.ics": timezoneFilterObject("floating", ":20260307T090000", ":20260307T100000", "RRULE:FREQ=DAILY;COUNT=3\r\n"),
		"override.ics": timezoneFilterCalendar(master, moved),
	}
	path := putTimezoneFilterCollection(t, c, "tzrecurrence", "", objects)
	newYork := httpQueryZoneOnly("America/New_York")

	got := queryTimezoneFilterHrefs(t, c, path, "20260308T130000Z", "20260308T140000Z", "")
	requireTimezoneFilterHrefs(t, got, []string{"iana.ics"})
	got = queryTimezoneFilterHrefs(t, c, path, "20260308T130000Z", "20260308T140000Z", newYork)
	requireTimezoneFilterHrefs(t, got, []string{"floating.ics", "iana.ics"})
	got = queryTimezoneFilterHrefs(t, c, path, "20260308T140000Z", "20260308T150000Z", newYork)
	requireTimezoneFilterHrefs(t, got, []string{})
	got = queryTimezoneFilterHrefs(t, c, path, "20260329T070000Z", "20260329T080000Z", "")
	requireTimezoneFilterHrefs(t, got, []string{"windows.ics"})
	got = queryTimezoneFilterHrefs(t, c, path, "20260302T090000Z", "20260302T100000Z", "")
	requireTimezoneFilterHrefs(t, got, []string{})
	got = queryTimezoneFilterHrefs(t, c, path, "20260302T150000Z", "20260302T160000Z", "")
	requireTimezoneFilterHrefs(t, got, []string{"override.ics"})
}

func TestCalendarQueryUnknownFallbackHrefSets(t *testing.T) {
	c := &client{t, newServer(t).URL}
	objects := map[string]string{
		"floating.ics": timezoneFilterObject("floating", ":20260701T120000", ":20260701T130000", ""),
		"utc.ics":      timezoneFilterObject("utc", ":20260701T120000Z", ":20260701T130000Z", ""),
	}
	unsupported := httpQueryZoneOnly("Custom/Unsupported")

	t.Run("query", func(t *testing.T) {
		path := putTimezoneFilterCollection(t, c, "tzunknownquery", "", objects)
		got := queryTimezoneFilterHrefs(t, c, path, "20270101T000000Z", "20270102T000000Z", unsupported)
		requireTimezoneFilterHrefs(t, got, []string{"floating.ics"})
	})
	t.Run("collection", func(t *testing.T) {
		path := putTimezoneFilterCollection(t, c, "tzunknowncollection", unsupported, objects)
		got := queryTimezoneFilterHrefs(t, c, path, "20270101T000000Z", "20270102T000000Z", "")
		requireTimezoneFilterHrefs(t, got, []string{"floating.ics"})
	})
}

func TestCalendarQueryIncompleteEvaluationHrefSets(t *testing.T) {
	c := &client{t, newServer(t).URL}
	objects := map[string]string{
		"unknown.ics":     timezoneFilterObject("unknown", ";TZID=Custom/Unknown:20260701T120000", ";TZID=Custom/Unknown:20260701T130000", ""),
		"unsupported.ics": timezoneFilterObject("unsupported", ":20260701T120000Z", ":20260701T130000Z", "RDATE;VALUE=PERIOD:20260702T120000Z/20260702T130000Z\r\n"),
		"cap.ics":         timezoneFilterObject("cap", ":20260101T000000Z", ":20260101T010000Z", "RRULE:FREQ=DAILY;COUNT=10001\r\n"),
		"outside.ics":     timezoneFilterObject("outside", ":20260701T120000Z", ":20260701T130000Z", ""),
	}
	path := putTimezoneFilterCollection(t, c, "tzfailopen", "", objects)
	got := queryTimezoneFilterHrefs(t, c, path, "20270101T000000Z", "20270102T000000Z", "")
	requireTimezoneFilterHrefs(t, got, []string{"cap.ics", "unknown.ics", "unsupported.ics"})
}

// timezoneFilterEmbeddedObject builds a calendar object carrying an embedded
// VTIMEZONE alongside the event.
func timezoneFilterEmbeddedObject(uid, zone, start, end, extra string) string {
	return timezoneFilterCalendar(zone + timezoneFilterEvent(uid, start, end, extra))
}

// timezoneFilterDSTZone is an embedded US-style DST zone (daylight second
// Sunday of March -0500 -> -0400; standard first Sunday of November -0400 ->
// -0500), both open-ended yearly rules.
func timezoneFilterDSTZone(tzid string) string {
	return "BEGIN:VTIMEZONE\r\nTZID:" + tzid + "\r\n" +
		"BEGIN:DAYLIGHT\r\nDTSTART:20000312T020000\r\nTZOFFSETFROM:-0500\r\nTZOFFSETTO:-0400\r\nRRULE:FREQ=YEARLY;BYMONTH=3;BYDAY=2SU\r\nEND:DAYLIGHT\r\n" +
		"BEGIN:STANDARD\r\nDTSTART:20001105T020000\r\nTZOFFSETFROM:-0400\r\nTZOFFSETTO:-0500\r\nRRULE:FREQ=YEARLY;BYMONTH=11;BYDAY=1SU\r\nEND:STANDARD\r\n" +
		"END:VTIMEZONE\r\n"
}

// TestCalendarQueryEmbeddedZoneHrefSets exercises the full query path with
// embedded zones: a custom zone is evaluated from its observances, an
// embedded definition beats an IANA name, and a zone outside its covered
// interval fails open.
func TestCalendarQueryEmbeddedZoneHrefSets(t *testing.T) {
	c := &client{t, newServer(t).URL}
	// Embedded definition named America/New_York but fixed at +0900,
	// deliberately diverging from the vendored IANA rules.
	diverging := "BEGIN:VTIMEZONE\r\nTZID:America/New_York\r\n" +
		"BEGIN:STANDARD\r\nDTSTART:20200101T000000\r\nTZOFFSETFROM:+0900\r\nTZOFFSETTO:+0900\r\nEND:STANDARD\r\n" +
		"END:VTIMEZONE\r\n"
	late := "BEGIN:VTIMEZONE\r\nTZID:Custom/Late\r\n" +
		"BEGIN:STANDARD\r\nDTSTART:20300101T000000\r\nTZOFFSETFROM:+0900\r\nTZOFFSETTO:+1000\r\nEND:STANDARD\r\n" +
		"END:VTIMEZONE\r\n"
	objects := map[string]string{
		// Custom/DST July offset is -0400: 12:00 local = 16:00 UTC.
		"custom.ics": timezoneFilterEmbeddedObject("custom", timezoneFilterDSTZone("Custom/DST"),
			";TZID=Custom/DST:20260701T120000", ";TZID=Custom/DST:20260701T130000", ""),
		// Embedded +0900 beats the IANA name: 12:00 local = 03:00 UTC.
		"diverging.ics": timezoneFilterEmbeddedObject("diverging", diverging,
			";TZID=America/New_York:20260701T120000", ";TZID=America/New_York:20260701T130000", ""),
		// Before the first onset: zone-coverage, fails open.
		"coverage.ics": timezoneFilterEmbeddedObject("coverage", late,
			";TZID=Custom/Late:20260701T120000", ";TZID=Custom/Late:20260701T130000", ""),
		// Plain UTC event at 12:00 UTC, outside the targeted windows.
		"outside.ics": timezoneFilterObject("outside", ":20260701T120000Z", ":20260701T130000Z", ""),
	}
	path := putTimezoneFilterCollection(t, c, "tzembedded", "", objects)

	// Window containing only the custom zone's resolved instant (16:00 UTC).
	got := queryTimezoneFilterHrefs(t, c, path, "20260701T150000Z", "20260701T170000Z", "")
	requireTimezoneFilterHrefs(t, got, []string{"coverage.ics", "custom.ics"})

	// Window containing only the diverging zone's embedded instant (03:00 UTC).
	got = queryTimezoneFilterHrefs(t, c, path, "20260701T020000Z", "20260701T040000Z", "")
	requireTimezoneFilterHrefs(t, got, []string{"coverage.ics", "diverging.ics"})

	// A window matching none of the resolved instants still returns the
	// zone-coverage object (fail open) but not the resolved ones.
	got = queryTimezoneFilterHrefs(t, c, path, "20260801T000000Z", "20260801T010000Z", "")
	requireTimezoneFilterHrefs(t, got, []string{"coverage.ics"})
}
