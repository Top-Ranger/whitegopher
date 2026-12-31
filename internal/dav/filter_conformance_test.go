package dav_test

import (
	"strings"
	"testing"
)

func TestCalendarQueryNonStandardComponentFilters(t *testing.T) {
	c := &client{t, newServer(t).URL}
	st, body, _ := c.req("MKCALENDAR", "/dav/calendars/alice/filters/", "")
	expect(t, st, 201, body)
	nested := "BEGIN:X-CALDAVTEST-NESTED\r\nX-PROP:Present\r\nEND:X-CALDAVTEST-NESTED\r\n"
	extension := event("extension", "Extension", "20260601T100000Z", "20260601T110000Z", nested)
	extension = strings.Replace(extension, "END:VCALENDAR\r\n", "BEGIN:X-CALDAVTEST-FILTER-COMPONENT\r\nX-CALDAVTEST-FILTER-COMPONENT-PROPERTY:Present\r\nEND:X-CALDAVTEST-FILTER-COMPONENT\r\nEND:VCALENDAR\r\n", 1)
	st, body, _ = c.req("PUT", "/dav/calendars/alice/filters/extension.ics", extension)
	expect(t, st, 201, body)
	st, body, _ = c.req("PUT", "/dav/calendars/alice/filters/control.ics", event("control", "Control", "20260601T100000Z", "20260601T110000Z", ""))
	expect(t, st, 201, body)
	for _, filter := range []string{
		`<c:comp-filter name="VCALENDAR"><c:comp-filter name="X-CALDAVTEST-FILTER-COMPONENT"/></c:comp-filter>`,
		`<c:comp-filter name="VCALENDAR"><c:comp-filter name="VEVENT"><c:comp-filter name="X-CALDAVTEST-NESTED"/></c:comp-filter></c:comp-filter>`,
	} {
		st, body, _ = c.req("REPORT", "/dav/calendars/alice/filters/", `<c:calendar-query `+calNS+`><d:prop><d:getetag/></d:prop><c:filter>`+filter+`</c:filter></c:calendar-query>`)
		expect(t, st, 207, body)
		has(t, body, "extension.ics")
		lacks(t, body, "control.ics")
	}
}

func TestAddressbookQueryDecodesTextMatches(t *testing.T) {
	c := &client{t, newServer(t).URL}
	st, body, _ := c.req("MKCOL", "/dav/addressbooks/alice/text/", `<mkcol xmlns="DAV:" xmlns:a="urn:ietf:params:xml:ns:carddav"><set><prop><resourcetype><collection/><a:addressbook/></resourcetype></prop></set></mkcol>`)
	expect(t, st, 201, body)
	card := "BEGIN:VCARD\r\nVERSION:4.0\r\nUID:text\r\nN:Doe;Jane;;;\r\n" +
		`FN:Project Σ🙂\, Room\; West\\Path\nSecond line` + "\r\nEND:VCARD\r\n"
	st, body, _ = c.req("PUT", "/dav/addressbooks/alice/text/contact.vcf", card)
	expect(t, st, 201, body)
	query := func(match string) string {
		st, body, _ := c.req("REPORT", "/dav/addressbooks/alice/text/", `<a:addressbook-query xmlns:a="urn:ietf:params:xml:ns:carddav" xmlns:d="DAV:"><d:prop><d:getetag/></d:prop><a:filter test="allof"><a:prop-filter name="UID"><a:text-match>text</a:text-match></a:prop-filter><a:prop-filter name="FN"><a:text-match collation="i;octet">`+match+`</a:text-match></a:prop-filter></a:filter></a:addressbook-query>`, "Depth", "1")
		expect(t, st, 207, body)
		return body
	}
	for _, match := range []string{`Room; West\Path`, "Project Σ🙂, Room"} {
		has(t, query(match), "contact.vcf")
	}
	lacks(t, query(`Room\; West`), "contact.vcf")
}

func TestCalendarQueryDecodesTextMatches(t *testing.T) {
	c := &client{t, newServer(t).URL}
	st, body, _ := c.req("MKCALENDAR", "/dav/calendars/alice/text/", "")
	expect(t, st, 201, body)
	summary := `Project Σ🙂\, Room\; West\\Path\nSecond line`
	st, body, _ = c.req("PUT", "/dav/calendars/alice/text/event.ics", event("text", summary, "20260601T100000Z", "20260601T110000Z", ""))
	expect(t, st, 201, body)
	query := func(match string) string {
		st, body, _ := c.req("REPORT", "/dav/calendars/alice/text/", `<c:calendar-query `+calNS+`><d:prop><d:getetag/></d:prop><c:filter><c:comp-filter name="VCALENDAR"><c:comp-filter name="VEVENT"><c:prop-filter name="SUMMARY"><c:text-match collation="i;octet">`+match+`</c:text-match></c:prop-filter></c:comp-filter></c:comp-filter></c:filter></c:calendar-query>`)
		expect(t, st, 207, body)
		return body
	}
	for _, match := range []string{`Room; West\Path`, "West\\Path\nSecond line", "Project Σ🙂, Room"} {
		has(t, query(match), "event.ics")
	}
	lacks(t, query(`Room\; West`), "event.ics")
}
