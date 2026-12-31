package sched

import (
	"testing"

	"github.com/emersion/go-ical"
)

func revisionTestCalendar(sequence, stamp, status, start, location string) *ical.Calendar {
	cal := newCalendar("REQUEST")
	component := ical.NewComponent(ical.CompEvent)
	component.Props.SetText(ical.PropUID, "u")
	component.Props.SetText(ical.PropSequence, sequence)
	component.Props.SetText(ical.PropDateTimeStamp, stamp)
	component.Props.SetText(ical.PropStatus, status)
	component.Props.SetText(ical.PropDateTimeStart, start)
	component.Props.SetText(ical.PropLocation, location)
	cal.Children = []*ical.Component{component}
	return cal
}

func revisionTestMethodCalendar(method, sequence string, delegated bool) *ical.Calendar {
	cal := revisionTestCalendar(sequence, "20260203T000000Z", "TENTATIVE", "20260202T090000Z", "Old location")
	cal.Props.SetText(ical.PropMethod, method)
	if delegated {
		attendee := newProp(ical.PropAttendee, "mailto:bob@example.com")
		attendee.Params.Set(ical.ParamDelegatedTo, "mailto:charlie@example.com")
		cal.Children[0].Props.Add(&attendee)
	}
	return cal
}

func TestValidateRevisionUpdate(t *testing.T) {
	old := revisionTestCalendar("7", "20260202T000000Z", "TENTATIVE", "20260202T090000Z", "Old location")
	tests := []struct {
		name     string
		incoming *ical.Calendar
		wantErr  bool
	}{
		{name: "unchanged sequence significant revision", incoming: revisionTestCalendar("7", "20260203T000000Z", "CONFIRMED", "20260202T090000Z", "Old location"), wantErr: true},
		{name: "equal timestamp significant revision", incoming: revisionTestCalendar("7", "20260202T000000Z", "CONFIRMED", "20260202T090000Z", "Old location"), wantErr: true},
		{name: "lower sequence stale", incoming: revisionTestCalendar("6", "20260203T000000Z", "CONFIRMED", "20260202T090000Z", "Old location")},
		{name: "older timestamp stale", incoming: revisionTestCalendar("7", "20260201T000000Z", "CONFIRMED", "20260202T090000Z", "Old location")},
		{name: "incremented sequence", incoming: revisionTestCalendar("8", "20260203T000000Z", "CONFIRMED", "20260202T090000Z", "Old location")},
		{name: "incremented start requires sequence", incoming: revisionTestCalendar("7", "20260203T000000Z", "TENTATIVE", "20260202T100000Z", "Old location"), wantErr: true},
		{name: "optional property change", incoming: revisionTestCalendar("7", "20260203T000000Z", "TENTATIVE", "20260202T090000Z", "New location")},
		{name: "unchanged component", incoming: revisionTestCalendar("7", "20260203T000000Z", "TENTATIVE", "20260202T090000Z", "Old location")},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateRevisionUpdate(encode(old), test.incoming)
			if test.wantErr && err != errInvalidRevision {
				t.Fatalf("error = %v, want errInvalidRevision", err)
			}
			if !test.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestValidateMethodSequenceRevision(t *testing.T) {
	old := revisionTestCalendar("7", "20260202T000000Z", "TENTATIVE", "20260202T090000Z", "Old location")
	for _, test := range []struct {
		name      string
		method    string
		sequence  string
		delegated bool
		wantErr   bool
	}{
		{name: "reply future sequence", method: "REPLY", sequence: "8", wantErr: true},
		{name: "reply echo", method: "REPLY", sequence: "7"},
		{name: "reply stale", method: "REPLY", sequence: "6"},
		{name: "reply zero", method: "REPLY", sequence: "0"},
		{name: "counter future sequence", method: "COUNTER", sequence: "8", wantErr: true},
		{name: "declinecounter future sequence", method: "DECLINECOUNTER", sequence: "8", wantErr: true},
		{name: "declinecounter stale", method: "DECLINECOUNTER", sequence: "6"},
		{name: "add unchanged sequence", method: "ADD", sequence: "7", wantErr: true},
		{name: "add incremented sequence", method: "ADD", sequence: "8"},
		{name: "add stale", method: "ADD", sequence: "6"},
		{name: "cancel unchanged sequence", method: "CANCEL", sequence: "7", wantErr: true},
		{name: "cancel incremented sequence", method: "CANCEL", sequence: "8"},
		{name: "request higher sequence", method: "REQUEST", sequence: "8"},
		{name: "delegation incremented sequence", method: "REQUEST", sequence: "8", delegated: true, wantErr: true},
		{name: "delegation echo", method: "REQUEST", sequence: "7", delegated: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := validateRevisionUpdate(encode(old), revisionTestMethodCalendar(test.method, test.sequence, test.delegated))
			if test.wantErr && err != errInvalidRevision {
				t.Fatalf("error = %v, want errInvalidRevision", err)
			}
			if !test.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
	counter := revisionTestMethodCalendar("COUNTER", "7", false)
	counter.Children[0].Props.SetText(ical.PropDateTimeStart, "20260202T100000Z")
	if err := validateRevisionUpdate(encode(old), counter); err != nil {
		t.Fatalf("counter proposal rejected for changing DTSTART: %v", err)
	}
}

func TestValidateReplyOptionalProperties(t *testing.T) {
	old := revisionTestCalendar("7", "20260202T000000Z", "TENTATIVE", "20260202T090000Z", "Old location")
	old.Children[0].Props.SetText(ical.PropComment, "Original comment")
	reply := func(sequence string) *ical.Calendar {
		cal := revisionTestMethodCalendar("REPLY", sequence, false)
		cal.Children[0].Props.SetText(ical.PropComment, "Original comment")
		return cal
	}
	for _, test := range []struct {
		name     string
		incoming *ical.Calendar
		wantErr  bool
	}{
		{name: "unchanged optional properties", incoming: reply("7")},
		{name: "removed optional property", incoming: func() *ical.Calendar {
			cal := reply("7")
			cal.Children[0].Props.Del(ical.PropComment)
			return cal
		}(), wantErr: true},
		{name: "changed optional property", incoming: func() *ical.Calendar {
			cal := reply("7")
			cal.Children[0].Props.SetText(ical.PropLocation, "New location")
			return cal
		}(), wantErr: true},
		{name: "stale optional property change", incoming: func() *ical.Calendar {
			cal := reply("6")
			cal.Children[0].Props.Del(ical.PropComment)
			return cal
		}()},
		{name: "request status allowed", incoming: func() *ical.Calendar {
			cal := reply("7")
			cal.Children[0].Props.SetText(ical.PropRequestStatus, "2.0;Success")
			return cal
		}()},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := validateRevisionUpdate(encode(old), test.incoming)
			if test.wantErr && err != errInvalidRevision {
				t.Fatalf("error = %v, want errInvalidRevision", err)
			}
			if !test.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}
