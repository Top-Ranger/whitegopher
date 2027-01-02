package dav_test

import (
	"slices"
	"strings"
	"testing"
)

// Report-level evidence for the RFC 4791 9.9 component/property matrix: the
// SQL candidate prefilter, the filter tree, and the typed predicates must
// agree, in particular at the inclusive VTODO and VFREEBUSY boundaries.

func queryMatrixHrefs(t *testing.T, c *client, path, filterXML string) []string {
	t.Helper()
	body := `<c:calendar-query ` + calNS + `><d:prop><d:getetag/></d:prop>` +
		`<c:filter>` + filterXML + `</c:filter></c:calendar-query>`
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

func matrixCompFilterXML(component, start, end string) string {
	return `<c:comp-filter name="VCALENDAR"><c:comp-filter name="` + component + `">` +
		`<c:time-range start="` + start + `" end="` + end + `"/>` +
		`</c:comp-filter></c:comp-filter>`
}

func matrixPropFilterXML(component, property, start, end string) string {
	return `<c:comp-filter name="VCALENDAR"><c:comp-filter name="` + component + `">` +
		`<c:prop-filter name="` + property + `"><c:time-range start="` + start + `" end="` + end + `"/></c:prop-filter>` +
		`</c:comp-filter></c:comp-filter>`
}

func matrixAlarmFilterXML(component, start, end string) string {
	return `<c:comp-filter name="VCALENDAR"><c:comp-filter name="` + component + `">` +
		`<c:comp-filter name="VALARM"><c:time-range start="` + start + `" end="` + end + `"/></c:comp-filter>` +
		`</c:comp-filter></c:comp-filter>`
}

func matrixReportObject(component, uid, extra string) string {
	return timezoneFilterCalendar("BEGIN:" + component + "\r\nUID:" + uid + "\r\nDTSTAMP:20260101T000000Z\r\n" + extra + "END:" + component + "\r\n")
}

// putMatrixCollection creates a collection whose supported component set
// explicitly includes the components under test.
func putMatrixCollection(t *testing.T, c *client, slug string, components []string, objects map[string]string) string {
	t.Helper()
	path := "/dav/calendars/alice/" + slug + "/"
	var comps strings.Builder
	for _, name := range components {
		comps.WriteString(`<c:comp name="` + name + `"/>`)
	}
	body := `<c:mkcalendar ` + calNS + `><d:set><d:prop><c:supported-calendar-component-set>` +
		comps.String() + `</c:supported-calendar-component-set></d:prop></d:set></c:mkcalendar>`
	st, response, _ := c.req("MKCALENDAR", path, body)
	expect(t, st, 201, response)
	for name, data := range objects {
		st, response, _ = c.req("PUT", path+name, data)
		expect(t, st, 201, response)
	}
	return path
}

func TestCalendarQueryMatrixVToDo(t *testing.T) {
	c := &client{t, newServer(t).URL}
	path := putMatrixCollection(t, c, "matrix-todo", []string{"VTODO"}, map[string]string{
		"start-duration.ics": matrixReportObject("VTODO", "matrix-todo-sd", "DTSTART:20260605T090000Z\r\nDURATION:PT2H\r\n"),
		"start-due.ics":      matrixReportObject("VTODO", "matrix-todo-sdue", "DTSTART:20260605T090000Z\r\nDUE:20260605T110000Z\r\n"),
		"due-only.ics":       matrixReportObject("VTODO", "matrix-todo-do", "DUE:20260610T110000Z\r\n"),
		"created-only.ics":   matrixReportObject("VTODO", "matrix-todo-co", "CREATED:20260709T100000Z\r\n"),
		"no-temporal.ics":    matrixReportObject("VTODO", "matrix-todo-nt", "SUMMARY:No temporal properties\r\n"),
	})
	query := func(start, end string) []string {
		return queryMatrixHrefs(t, c, path, matrixCompFilterXML("VTODO", start, end))
	}
	// A range starting exactly at the effective DUE of the DURATION row
	// matches inclusively; the explicit-DUE row does not. The no-temporal
	// row matches every range.
	requireTimezoneFilterHrefs(t, query("20260605T110000Z", "20260605T120000Z"), []string{"no-temporal.ics", "start-duration.ics"})
	// A range ending exactly at DUE matches the DUE-only row inclusively.
	requireTimezoneFilterHrefs(t, query("20260610T100000Z", "20260610T110000Z"), []string{"due-only.ics", "no-temporal.ics"})
	// CREATED-only matches any range ending after CREATED.
	requireTimezoneFilterHrefs(t, query("20260709T120000Z", "20260709T130000Z"), []string{"created-only.ics", "no-temporal.ics"})
	requireTimezoneFilterHrefs(t, query("20260101T000000Z", "20260101T010000Z"), []string{"no-temporal.ics"})
}

func TestCalendarQueryMatrixVJournal(t *testing.T) {
	c := &client{t, newServer(t).URL}
	path := putMatrixCollection(t, c, "matrix-journal", []string{"VJOURNAL"}, map[string]string{
		"date-time.ics": matrixReportObject("VJOURNAL", "matrix-journal-dt", "DTSTART:20260612T090000Z\r\n"),
		"no-start.ics":  matrixReportObject("VJOURNAL", "matrix-journal-ns", "SUMMARY:No DTSTART\r\n"),
	})
	query := func(start, end string) []string {
		return queryMatrixHrefs(t, c, path, matrixCompFilterXML("VJOURNAL", start, end))
	}
	requireTimezoneFilterHrefs(t, query("20260612T090000Z", "20260612T100000Z"), []string{"date-time.ics"})
	// A VJOURNAL without DTSTART is authoritatively false, not fail-open.
	requireTimezoneFilterHrefs(t, query("20260612T080000Z", "20260612T120000Z"), []string{"date-time.ics"})
	requireTimezoneFilterHrefs(t, query("20270101T000000Z", "20270102T000000Z"), nil)
}

func TestCalendarQueryMatrixVFreeBusy(t *testing.T) {
	c := &client{t, newServer(t).URL}
	path := putMatrixCollection(t, c, "matrix-freebusy", []string{"VFREEBUSY"}, map[string]string{
		"start-end.ics": matrixReportObject("VFREEBUSY", "matrix-fb-se",
			"DTSTART:20260615T090000Z\r\nDTEND:20260615T100000Z\r\nFREEBUSY:20260616T140000Z/20260616T150000Z\r\n"),
		"periods.ics": matrixReportObject("VFREEBUSY", "matrix-fb-p",
			"FREEBUSY:20260616T090000Z/20260616T100000Z\r\n"),
		"empty.ics": matrixReportObject("VFREEBUSY", "matrix-fb-e", "COMMENT:No periods\r\n"),
	})
	query := func(start, end string) []string {
		return queryMatrixHrefs(t, c, path, matrixCompFilterXML("VFREEBUSY", start, end))
	}
	// Inclusive DTEND boundary; the embedded period is ignored.
	requireTimezoneFilterHrefs(t, query("20260615T100000Z", "20260615T110000Z"), []string{"start-end.ics"})
	requireTimezoneFilterHrefs(t, query("20260616T140000Z", "20260616T150000Z"), nil)
	requireTimezoneFilterHrefs(t, query("20260616T090000Z", "20260616T100000Z"), []string{"periods.ics"})
	requireTimezoneFilterHrefs(t, query("20270101T000000Z", "20270102T000000Z"), nil)
}

func TestCalendarQueryMatrixVAlarm(t *testing.T) {
	c := &client{t, newServer(t).URL}
	alarm := func(trigger, extra string) string {
		return "BEGIN:VALARM\r\nACTION:DISPLAY\r\nDESCRIPTION:Alarm\r\n" + trigger + extra + "END:VALARM\r\n"
	}
	path := putMatrixCollection(t, c, "matrix-alarm", []string{"VEVENT"}, map[string]string{
		"absolute.ics": timezoneFilterObject("matrix-alarm-a", ":20260618T090000Z", ":20260618T100000Z",
			alarm("TRIGGER;VALUE=DATE-TIME:20260618T120000Z\r\n", "")),
		"repeat.ics": timezoneFilterObject("matrix-alarm-r", ":20260618T090000Z", ":20260618T100000Z",
			alarm("TRIGGER:-PT15M\r\n", "REPEAT:2\r\nDURATION:PT1H\r\n")),
		"no-alarm.ics": timezoneFilterObject("matrix-alarm-n", ":20260618T090000Z", ":20260618T100000Z", ""),
	})
	query := func(start, end string) []string {
		return queryMatrixHrefs(t, c, path, matrixAlarmFilterXML("VEVENT", start, end))
	}
	requireTimezoneFilterHrefs(t, query("20260618T120000Z", "20260618T130000Z"), []string{"absolute.ics"})
	requireTimezoneFilterHrefs(t, query("20260618T130000Z", "20260618T140000Z"), nil)
	// Repeating alarm: initial 08:45 plus two hourly repetitions.
	requireTimezoneFilterHrefs(t, query("20260618T084500Z", "20260618T094500Z"), []string{"repeat.ics"})
	requireTimezoneFilterHrefs(t, query("20260618T104500Z", "20260618T114500Z"), []string{"repeat.ics"})
	requireTimezoneFilterHrefs(t, query("20260618T124500Z", "20260618T134500Z"), nil)
}

func TestCalendarQueryMatrixProperty(t *testing.T) {
	c := &client{t, newServer(t).URL}
	path := putMatrixCollection(t, c, "matrix-property", []string{"VEVENT"}, map[string]string{
		"effective.ics": timezoneFilterObject("matrix-prop-e", ":20260620T080000Z", "", "DURATION:PT4H\r\n"),
		"explicit.ics":  timezoneFilterObject("matrix-prop-x", ":20260620T080000Z", ":20260620T100000Z", ""),
		"absent.ics":    timezoneFilterObject("matrix-prop-a", ":20260620T080000Z", "", ""),
	})
	query := func(property, start, end string) []string {
		return queryMatrixHrefs(t, c, path, matrixPropFilterXML("VEVENT", property, start, end))
	}
	// The effective DTEND (08:00 + PT4H = 12:00) matches a DTEND prop-filter.
	requireTimezoneFilterHrefs(t, query("DTEND", "20260620T120000Z", "20260620T130000Z"), []string{"effective.ics"})
	requireTimezoneFilterHrefs(t, query("DTEND", "20260620T100000Z", "20260620T110000Z"), []string{"explicit.ics"})
	// No object has a DTEND inside [08:00, 09:00): the explicit DTEND is
	// 10:00, the effective DTEND is 12:00, and the absent DTEND with no
	// DURATION is authoritatively false.
	requireTimezoneFilterHrefs(t, query("DTEND", "20260620T080000Z", "20260620T090000Z"), nil)
	requireTimezoneFilterHrefs(t, query("DTEND", "20270101T000000Z", "20270102T000000Z"), nil)
}
