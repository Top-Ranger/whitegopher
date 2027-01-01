package sched

import (
	"strings"
	"testing"
)

func itipTestBody(method, component string, properties ...string) []byte {
	return []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nMETHOD:" + method + "\r\nBEGIN:" + component + "\r\n" + strings.Join(properties, "\r\n") + "\r\nEND:" + component + "\r\nEND:VCALENDAR\r\n")
}

func validateITIPTestBody(body []byte, method, component string) error {
	cal, err := decode(body)
	if err != nil {
		return err
	}
	for _, candidate := range cal.Children {
		if candidate.Name == component {
			return validateITIPMessage(cal, method, candidate)
		}
	}
	return ErrInvalidMessage
}

func TestITIPMethodTables(t *testing.T) {
	if len(itipTables) != 22 {
		t.Fatalf("iTIP table count = %d, want 22", len(itipTables))
	}
	event := []string{"UID:u", "DTSTAMP:20260202T000000Z", "DTSTART:20260202T090000Z", "DTEND:20260202T100000Z", "ORGANIZER:mailto:alice@example.com", "SUMMARY:Summary"}
	request := append(append([]string(nil), event...), "ATTENDEE:mailto:bob@example.com")
	add := append(append([]string(nil), request...), "SEQUENCE:1")
	refresh := []string{"UID:u", "DTSTAMP:20260202T000000Z", "ORGANIZER:mailto:alice@example.com", "ATTENDEE:mailto:bob@example.com"}
	todo := []string{"UID:u", "DTSTAMP:20260202T000000Z", "DTSTART:20260202T090000Z", "ORGANIZER:mailto:alice@example.com", "SUMMARY:Summary", "PRIORITY:5"}
	freeBusy := []string{"UID:u", "DTSTAMP:20260202T000000Z", "DTSTART:20260202T000000Z", "DTEND:20260203T000000Z", "ORGANIZER:mailto:alice@example.com"}
	tests := []struct {
		method    string
		component string
		props     []string
		wantValid bool
	}{
		{method: "PUBLISH", component: "VEVENT", props: event, wantValid: true},
		{method: "PUBLISH", component: "VEVENT", props: append(append([]string(nil), event...), "ATTENDEE:mailto:bob@example.com")},
		{method: "PUBLISH", component: "VEVENT", props: []string{"UID:u", "DTSTART:20260202T090000Z", "ORGANIZER:mailto:alice@example.com", "SUMMARY:Summary"}},
		{method: "PUBLISH", component: "VEVENT", props: append(append([]string(nil), event...), "SUMMARY:Duplicate")},
		{method: "PUBLISH", component: "VEVENT", props: append(append([]string(nil), event...), "DTEND:20260202T110000Z")},
		{method: "PUBLISH", component: "VEVENT", props: append(append([]string(nil), event...), "DURATION:PT1H")},
		{method: "REQUEST", component: "VEVENT", props: request, wantValid: true},
		{method: "REQUEST", component: "VEVENT", props: event},
		{method: "REPLY", component: "VEVENT", props: request, wantValid: true},
		{method: "REPLY", component: "VEVENT", props: append(append([]string(nil), request...), "ATTENDEE:mailto:charlie@example.com")},
		{method: "ADD", component: "VEVENT", props: add, wantValid: true},
		{method: "ADD", component: "VEVENT", props: append(append([]string(nil), event...), "SEQUENCE:0")},
		{method: "CANCEL", component: "VEVENT", props: add, wantValid: true},
		{method: "CANCEL", component: "VEVENT", props: request},
		{method: "REFRESH", component: "VEVENT", props: refresh, wantValid: true},
		{method: "REFRESH", component: "VEVENT", props: append(append([]string(nil), refresh...), "SEQUENCE:1")},
		{method: "COUNTER", component: "VEVENT", props: add, wantValid: true},
		{method: "DECLINECOUNTER", component: "VEVENT", props: add, wantValid: true},
		{method: "PUBLISH", component: "VTODO", props: todo, wantValid: true},
		{method: "PUBLISH", component: "VTODO", props: []string{"UID:u", "DTSTAMP:20260202T000000Z", "DTSTART:20260202T090000Z", "ORGANIZER:mailto:alice@example.com", "SUMMARY:Summary"}},
		{method: "REQUEST", component: "VFREEBUSY", props: append(append([]string(nil), freeBusy...), "ATTENDEE:mailto:bob@example.com"), wantValid: true},
		{method: "REQUEST", component: "VFREEBUSY", props: append(append([]string(nil), freeBusy...), "ATTENDEE:mailto:bob@example.com", "SEQUENCE:1")},
		{method: "REQUEST", component: "VFREEBUSY", props: append(append([]string(nil), freeBusy...), "ATTENDEE:mailto:bob@example.com", "RECURRENCE-ID:20260202T000000Z")},
		{method: "REPLY", component: "VFREEBUSY", props: append(append([]string(nil), freeBusy...), "ATTENDEE:mailto:bob@example.com"), wantValid: true},
		{method: "REQUEST", component: "VJOURNAL", props: []string{"UID:u", "DTSTAMP:20260202T000000Z"}},
	}
	for _, test := range tests {
		body := itipTestBody(test.method, test.component, test.props...)
		err := validateITIPTestBody(body, test.method, test.component)
		if test.wantValid && err != nil {
			t.Errorf("%s %s valid message rejected: %v", test.component, test.method, err)
		}
		if !test.wantValid && err != ErrInvalidMessage {
			t.Errorf("%s %s invalid message error = %v, want ErrInvalidMessage", test.component, test.method, err)
		}
	}
}

func TestITIPIndependentValueValidation(t *testing.T) {
	base := []string{"UID:u", "DTSTAMP:20260202T000000Z", "DTSTART:20260202T090000Z", "ORGANIZER:mailto:alice@example.com", "SUMMARY:Summary"}
	for _, stamp := range []string{"DTSTAMP:20260202T000000", "DTSTAMP;TZID=America/New_York:20260202T000000", "DTSTAMP;VALUE=DATE:20260202", "DTSTAMP:not-a-time"} {
		props := append([]string(nil), base...)
		props[1] = stamp
		if err := validateITIPTestBody(itipTestBody("PUBLISH", "VEVENT", props...), "PUBLISH", "VEVENT"); err != ErrInvalidMessage {
			t.Errorf("%s: error = %v", stamp, err)
		}
	}
	for _, sequence := range []string{"SEQUENCE:-1", "SEQUENCE:abc"} {
		props := append(append([]string(nil), base...), sequence)
		if err := validateITIPTestBody(itipTestBody("PUBLISH", "VEVENT", props...), "PUBLISH", "VEVENT"); err != ErrInvalidMessage {
			t.Errorf("%s: error = %v", sequence, err)
		}
	}
	organizer := append([]string(nil), base...)
	organizer[3] = "ORGANIZER:http://exa mple.test/organizer"
	if err := validateITIPTestBody(itipTestBody("PUBLISH", "VEVENT", organizer...), "PUBLISH", "VEVENT"); err != ErrInvalidMessage {
		t.Errorf("invalid ORGANIZER: error = %v", err)
	}
	attendee := append(append([]string(nil), base...), "ATTENDEE:http://exa mple.test/attendee")
	if err := validateITIPTestBody(itipTestBody("REQUEST", "VEVENT", attendee...), "REQUEST", "VEVENT"); err != ErrInvalidMessage {
		t.Errorf("invalid ATTENDEE: error = %v", err)
	}
}

func TestITIPRecurrenceValidation(t *testing.T) {
	master := "BEGIN:VEVENT\r\nUID:u\r\nDTSTAMP:20260202T000000Z\r\nDTSTART:20260202T090000Z\r\nRRULE:FREQ=WEEKLY;COUNT=3\r\nORGANIZER:mailto:alice@example.com\r\nSUMMARY:Summary\r\nATTENDEE:mailto:bob@example.com\r\nEND:VEVENT\r\n"
	override := func(rid string) []byte {
		return []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nMETHOD:REQUEST\r\n" + master + "BEGIN:VEVENT\r\nUID:u\r\nDTSTAMP:20260202T000000Z\r\nDTSTART:20260209T090000Z\r\nRECURRENCE-ID:" + rid + "\r\nORGANIZER:mailto:alice@example.com\r\nSUMMARY:Summary\r\nATTENDEE:mailto:bob@example.com\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
	}
	if err := validateITIPTestBody(override("20260209T090000Z"), "REQUEST", "VEVENT"); err != nil {
		t.Fatalf("valid recurrence override rejected: %v", err)
	}
	for _, rid := range []string{"not-a-time", "20260209T090000", "20260201T090000Z", "20260209T100000Z"} {
		if err := validateITIPTestBody(override(rid), "REQUEST", "VEVENT"); err != ErrInvalidMessage {
			t.Errorf("RECURRENCE-ID %s: error = %v", rid, err)
		}
	}
	body := strings.Replace(string(override("20260209T090000Z")), "RECURRENCE-ID:20260209T090000Z", "RECURRENCE-ID;RANGE=THISANDPREVIOUS:20260209T090000Z", 1)
	if err := validateITIPTestBody([]byte(body), "REQUEST", "VEVENT"); err != ErrInvalidMessage {
		t.Errorf("invalid RANGE: error = %v", err)
	}
}

func TestITIPAttendeeParameterValidation(t *testing.T) {
	tests := []struct {
		params string
		valid  bool
	}{
		{params: "CN=John Doe"},
		{params: "CN=Doe,John"},
		{params: `CN="John Doe`},
		{params: "CN=John;Doe"},
		{params: "ROLE="},
		{params: "RSVP=MAYBE"},
		{params: "CUTYPE="},
		{params: `MEMBER="http://exa mple.test/member"`},
		{params: `DELEGATED-TO="mailto:delegate example.test"`},
		{params: `SENT-BY="http://exa mple.test/sent-by"`},
		{params: `DIR="http://exa mple.test/dir"`},
		{params: `CN="John Doe"`, valid: true},
		{params: "ROLE=CHAIR", valid: true},
		{params: `CN="John Doe";ROLE=CHAIR`, valid: true},
		{params: "RSVP=TRUE", valid: true},
	}
	for _, test := range tests {
		body := itipTestBody("REQUEST", "VFREEBUSY", "UID:u", "DTSTAMP:20260202T000000Z", "DTSTART:20260202T000000Z", "DTEND:20260203T000000Z", "ORGANIZER:mailto:alice@example.com", "ATTENDEE;"+test.params+":mailto:bob@example.com")
		if got := validITIPParameters(body); got != test.valid {
			t.Errorf("ATTENDEE;%s: valid = %v, want %v", test.params, got, test.valid)
		}
	}
}

func TestITIPCalendarUserAddresses(t *testing.T) {
	for _, address := range []string{"mailto:alice@example.com", "https://example.test/principals/alice", "/dav/principals/alice/"} {
		if !validITIPCalAddress(address) {
			t.Errorf("valid calendar user address rejected: %q", address)
		}
	}
	for _, address := range []string{"http://exa mple.test/alice", "dav/principals/alice", "//example.test/alice"} {
		if validITIPCalAddress(address) {
			t.Errorf("invalid calendar user address accepted: %q", address)
		}
	}
}

func TestITIPNestedComponentValidation(t *testing.T) {
	base := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nMETHOD:PUBLISH\r\nBEGIN:VEVENT\r\nUID:u\r\nDTSTAMP:20260202T000000Z\r\nDTSTART:20260202T090000Z\r\nORGANIZER:mailto:alice@example.com\r\nSUMMARY:Summary\r\n"
	alarm := "BEGIN:VALARM\r\nTRIGGER:-PT15M\r\nEND:VALARM\r\n"
	body := []byte(base + alarm + "END:VEVENT\r\nEND:VCALENDAR\r\n")
	if err := validateITIPTestBody(body, "PUBLISH", "VEVENT"); err != ErrInvalidMessage {
		t.Errorf("VALARM without ACTION: error = %v", err)
	}
	zone := "END:VEVENT\r\nBEGIN:VTIMEZONE\r\nTZID:Custom\r\nBEGIN:STANDARD\r\nDTSTART:19701101T020000\r\nEND:STANDARD\r\nEND:VTIMEZONE\r\nEND:VCALENDAR\r\n"
	body = []byte(base + zone)
	if err := validateITIPTestBody(body, "PUBLISH", "VEVENT"); err != ErrInvalidMessage {
		t.Errorf("VTIMEZONE without required observance properties: error = %v", err)
	}
}
