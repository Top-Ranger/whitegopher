package dav

import (
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-ical"

	"github.com/Top-Ranger/whitegopher/internal/icaltime"
	"github.com/Top-Ranger/whitegopher/internal/store"
)

func contextTimezone(tzid, offset string) string {
	return "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VTIMEZONE\r\nTZID:" + tzid + "\r\n" +
		"BEGIN:STANDARD\r\nDTSTART:19700101T000000\r\nTZOFFSETFROM:" + offset + "\r\nTZOFFSETTO:" + offset + "\r\n" +
		"END:STANDARD\r\nEND:VTIMEZONE\r\nEND:VCALENDAR\r\n"
}

func contextZoneOnly(tzid string) string {
	return "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VTIMEZONE\r\nTZID:" + tzid + "\r\nEND:VTIMEZONE\r\nEND:VCALENDAR\r\n"
}

func TestCalendarQueryResolveFallback(t *testing.T) {
	validQuery := contextTimezone("Query", "+0200")
	for _, test := range []struct {
		name       string
		query      string
		collection string
		wantSource icaltime.ZoneSource
		wantTZID   string
	}{
		{name: "UTC", wantSource: icaltime.ZoneSourceNone},
		{name: "collection", collection: contextTimezone("Collection", "+0300"), wantSource: icaltime.ZoneSourceCollection, wantTZID: "Collection"},
		{name: "query", query: validQuery, wantSource: icaltime.ZoneSourceQuery, wantTZID: "Query"},
		{name: "query over collection", query: validQuery, collection: contextTimezone("Collection", "+0300"), wantSource: icaltime.ZoneSourceQuery, wantTZID: "Query"},
		{name: "query ignores invalid collection", query: validQuery, collection: "not a calendar", wantSource: icaltime.ZoneSourceQuery, wantTZID: "Query"},
	} {
		t.Run(test.name, func(t *testing.T) {
			req := calendarQueryReq{}
			if test.query != "" {
				req.Timezones = []timezoneXML{{Text: test.query}}
			}
			if !req.resolveFallback(store.Collection{Timezone: test.collection}) {
				t.Fatal("valid fallback rejected")
			}
			if test.wantSource == icaltime.ZoneSourceNone {
				if req.fallback != nil {
					t.Fatalf("fallback = %+v, want nil for UTC", req.fallback)
				}
				return
			}
			if req.fallback == nil || req.fallback.Source != test.wantSource {
				t.Fatalf("fallback = %+v, want source %v", req.fallback, test.wantSource)
			}
			tzid, _ := req.fallback.Zone.Props.Text(ical.PropTimezoneID)
			if tzid != test.wantTZID {
				t.Fatalf("TZID = %q, want %q", tzid, test.wantTZID)
			}
		})
	}
}

func TestCalendarQueryTimezoneXML(t *testing.T) {
	zone := contextTimezone("Query", "+0200")
	escaped := strings.ReplaceAll(zone, "\r\n", "&#13;&#10;")
	for _, test := range []struct {
		name    string
		element string
	}{
		{name: "escaped", element: "<c:timezone>" + escaped + "</c:timezone>"},
		{name: "CDATA", element: "<c:timezone><![CDATA[" + zone + "]]></c:timezone>"},
	} {
		t.Run(test.name, func(t *testing.T) {
			body := []byte(`<c:calendar-query xmlns:c="urn:ietf:params:xml:ns:caldav">` + test.element + `</c:calendar-query>`)
			var req calendarQueryReq
			if err := xml.Unmarshal(body, &req); err != nil {
				t.Fatal(err)
			}
			if !req.resolveFallback(store.Collection{}) {
				t.Fatal("valid query timezone rejected")
			}
			if req.fallback == nil || req.fallback.Source != icaltime.ZoneSourceQuery {
				t.Fatalf("fallback = %+v, want query", req.fallback)
			}
		})
	}
}

func TestCalendarQueryRejectsInvalidTimezones(t *testing.T) {
	zone := contextTimezone("Query", "+0200")
	for _, test := range []struct {
		name       string
		body       string
		collection string
	}{
		{name: "duplicate", body: `<c:calendar-query xmlns:c="urn:ietf:params:xml:ns:caldav"><c:timezone>` + zone + `</c:timezone><c:timezone>` + zone + `</c:timezone></c:calendar-query>`},
		{name: "empty", body: `<c:calendar-query xmlns:c="urn:ietf:params:xml:ns:caldav"><c:timezone/></c:calendar-query>`},
		{name: "malformed", body: `<c:calendar-query xmlns:c="urn:ietf:params:xml:ns:caldav"><c:timezone>not a calendar</c:timezone></c:calendar-query>`},
		{name: "nested element", body: `<c:calendar-query xmlns:c="urn:ietf:params:xml:ns:caldav"><c:timezone><c:nested/></c:timezone></c:calendar-query>`},
		{name: "invalid collection", body: `<c:calendar-query xmlns:c="urn:ietf:params:xml:ns:caldav"/>`, collection: "not a calendar"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var req calendarQueryReq
			if err := xml.Unmarshal([]byte(test.body), &req); err != nil {
				t.Fatal(err)
			}
			if req.resolveFallback(store.Collection{Timezone: test.collection}) {
				t.Fatal("invalid timezone accepted")
			}
		})
	}
}

func TestCalendarQueryInvalidTimezoneHTTPPrecondition(t *testing.T) {
	zone := contextTimezone("Query", "+0200")
	for _, test := range []struct {
		name    string
		element string
	}{
		{name: "duplicate", element: "<c:timezone>" + zone + "</c:timezone><c:timezone>" + zone + "</c:timezone>"},
		{name: "empty", element: "<c:timezone/>"},
		{name: "malformed", element: "<c:timezone>not a calendar</c:timezone>"},
		{name: "nested", element: "<c:timezone><c:nested/></c:timezone>"},
	} {
		t.Run(test.name, func(t *testing.T) {
			body := `<c:calendar-query xmlns:d="DAV:" xmlns:c="urn:ietf:params:xml:ns:caldav"><d:prop><d:getetag/></d:prop>` +
				`<c:filter><c:comp-filter name="VCALENDAR"><c:comp-filter name="VEVENT"/></c:comp-filter></c:filter>` +
				test.element + `</c:calendar-query>`
			req := httptest.NewRequest(http.MethodGet, "/dav/calendars/alice/tz/", strings.NewReader(body))
			response := httptest.NewRecorder()
			(&Server{}).calendarQuery(response, req, store.User{}, store.Collection{}, []byte(body))
			if response.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403; body %s", response.Code, response.Body.String())
			}
			if !strings.Contains(response.Body.String(), "valid-calendar-data") || strings.Contains(response.Body.String(), "valid-filter") {
				t.Fatalf("unexpected error body: %s", response.Body.String())
			}
		})
	}
}

func TestCalendarQueryUnsupportedZoneRemainsTypedUnknown(t *testing.T) {
	req := calendarQueryReq{Timezones: []timezoneXML{{Text: contextZoneOnly("Custom/Unsupported")}}}
	if !req.resolveFallback(store.Collection{}) {
		t.Fatal("structurally valid unsupported zone rejected")
	}
	evaluator, err := icaltime.NewEvaluator(nil, req.fallback)
	if err != nil {
		t.Fatal(err)
	}
	prop := ical.NewProp(ical.PropDateTimeStart)
	prop.Value = "20260701T120000"
	if _, err := evaluator.DateTime(prop); icaltime.StatusOf(err) != icaltime.StatusUnknownZone {
		t.Fatalf("error = %v, want typed unknown zone", err)
	}
}

func TestCalendarQueryExplicitValuesIgnoreFallback(t *testing.T) {
	req := calendarQueryReq{Timezones: []timezoneXML{{Text: contextTimezone("Query", "+0200")}}}
	if !req.resolveFallback(store.Collection{Timezone: contextTimezone("Collection", "+0300")}) {
		t.Fatal("valid fallback rejected")
	}
	evaluator, err := icaltime.NewEvaluator(nil, req.fallback)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name  string
		value string
		tzid  string
		want  time.Time
	}{
		{name: "floating uses query", value: "20260701T120000", want: time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC)},
		{name: "UTC ignores query", value: "20260701T120000Z", want: time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)},
		{name: "TZID ignores query", value: "20260701T120000", tzid: "America/New_York", want: time.Date(2026, 7, 1, 16, 0, 0, 0, time.UTC)},
	} {
		t.Run(test.name, func(t *testing.T) {
			prop := ical.NewProp(ical.PropDateTimeStart)
			prop.Value = test.value
			if test.tzid != "" {
				prop.Params.Set(ical.ParamTimezoneID, test.tzid)
			}
			instant, err := evaluator.DateTime(prop)
			if err != nil {
				t.Fatal(err)
			}
			if !instant.Equal(test.want) {
				t.Fatalf("instant = %s, want %s", instant, test.want)
			}
		})
	}
}
