package sched

import (
	"strings"
	"testing"

	"github.com/emersion/go-ical"

	"github.com/Top-Ranger/whitegopher/internal/store"
)

const mergeTestBase = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VEVENT\r\nUID:status\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260102T100000Z\r\nSUMMARY:Planning\r\nSEQUENCE:0\r\nORGANIZER:mailto:alice@example.com\r\nATTENDEE;PARTSTAT=NEEDS-ACTION;RSVP=TRUE:mailto:bob@example.com\r\nATTENDEE;CN=Carol;PARTSTAT=NEEDS-ACTION:mailto:carol@example.com\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"

func TestOnlyAttendeeStatusChanges(t *testing.T) {
	statusOnly := strings.Replace(mergeTestBase, "DTSTAMP:20260101T000000Z", "DTSTAMP:20260102T000000Z", 1)
	statusOnly = strings.Replace(statusOnly, "PARTSTAT=NEEDS-ACTION;RSVP=TRUE:mailto:bob@example.com", "PARTSTAT=ACCEPTED;SCHEDULE-STATUS=2.0:mailto:bob@example.com", 1)
	if statusOnly == mergeTestBase || !onlyAttendeeStatusChanges([]byte(mergeTestBase), []byte(statusOnly)) {
		t.Fatal("participant-status-only update was classified as consequential")
	}
	for name, updated := range map[string]string{
		"summary":   strings.Replace(mergeTestBase, "SUMMARY:Planning", "SUMMARY:Changed", 1),
		"sequence":  strings.Replace(mergeTestBase, "SEQUENCE:0", "SEQUENCE:1", 1),
		"attendee":  strings.Replace(mergeTestBase, "CN=Carol", "CN=Changed", 1),
		"component": strings.Replace(mergeTestBase, "END:VEVENT", "BEGIN:VALARM\r\nEND:VALARM\r\nEND:VEVENT", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if onlyAttendeeStatusChanges([]byte(mergeTestBase), []byte(updated)) {
				t.Fatal("consequential update was classified as status-only")
			}
		})
	}
}

func mergeTestAttendee(c *ical.Component, address string) *ical.Prop {
	for i := range c.Props[ical.PropAttendee] {
		property := &c.Props[ical.PropAttendee][i]
		if normAddr(property.Value) == address {
			return property
		}
	}
	return nil
}

func TestMergeScheduleTag(t *testing.T) {
	current := []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\n" +
		"BEGIN:VEVENT\r\nUID:merge\r\nDTSTAMP:20260101T000000Z\r\nSUMMARY:Server\r\n" +
		"ATTENDEE;CN=ServerBob;PARTSTAT=ACCEPTED:mailto:bob@example.com\r\n" +
		"ATTENDEE;CN=ServerCarol;PARTSTAT=DECLINED:mailto:carol@example.com\r\n" +
		"ATTENDEE;CN=ServerDave;PARTSTAT=NEEDS-ACTION:mailto:dave@example.com\r\nEND:VEVENT\r\n" +
		"BEGIN:VEVENT\r\nUID:merge\r\nRECURRENCE-ID:20260102T100000Z\r\nDTSTAMP:20260101T000000Z\r\nSUMMARY:Server override\r\n" +
		"ATTENDEE;CN=ServerOverride;PARTSTAT=ACCEPTED:mailto:carol@example.com\r\nEND:VEVENT\r\n" +
		"BEGIN:VEVENT\r\nUID:merge\r\nRECURRENCE-ID:20260103T100000Z\r\nDTSTAMP:20260101T000000Z\r\nSUMMARY:Current only\r\nEND:VEVENT\r\n" +
		"END:VCALENDAR\r\n")
	next := []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\n" +
		"BEGIN:VEVENT\r\nUID:merge\r\nDTSTAMP:20260101T000000Z\r\nSUMMARY:Client\r\n" +
		"ATTENDEE;CN=ClientBob;PARTSTAT=NEEDS-ACTION:mailto:bob@example.com\r\n" +
		"ATTENDEE;CN=ClientCarol;PARTSTAT=NEEDS-ACTION:mailto:carol@example.com\r\n" +
		"ATTENDEE;CN=ClientErin;PARTSTAT=NEEDS-ACTION:mailto:erin@example.com\r\nEND:VEVENT\r\n" +
		"BEGIN:VEVENT\r\nUID:merge\r\nRECURRENCE-ID:20260102T100000Z\r\nDTSTAMP:20260101T000000Z\r\nSUMMARY:Client override\r\n" +
		"ATTENDEE;CN=ClientOverride;PARTSTAT=NEEDS-ACTION:mailto:carol@example.com\r\nEND:VEVENT\r\n" +
		"END:VCALENDAR\r\n")
	service := &Service{}
	mergedData := service.MergeScheduleTag(store.User{Email: "bob@example.com"}, current, next)
	merged, err := decode(mergedData)
	if err != nil {
		t.Fatal(err)
	}
	components := map[string]*ical.Component{}
	for _, component := range schedulable(merged) {
		components[mergeComponentKey(component)] = component
	}
	if len(components) != 2 {
		t.Fatalf("merged component count = %d, want 2", len(components))
	}
	master := components[mergeComponentKey(&ical.Component{Name: ical.CompEvent})]
	if master == nil || getValue(master, ical.PropSummary) != "Client" {
		t.Fatalf("client SUMMARY was not preserved: %+v", master)
	}
	bob := mergeTestAttendee(master, "mailto:bob@example.com")
	if bob == nil || bob.Params.Get("CN") != "ClientBob" || bob.Params.Get(ical.ParamParticipationStatus) != "NEEDS-ACTION" {
		t.Fatalf("owner ATTENDEE was overwritten: %+v", bob)
	}
	carol := mergeTestAttendee(master, "mailto:carol@example.com")
	if carol == nil || carol.Params.Get("CN") != "ServerCarol" || carol.Params.Get(ical.ParamParticipationStatus) != "DECLINED" {
		t.Fatalf("current ATTENDEE was not preserved: %+v", carol)
	}
	if mergeTestAttendee(master, "mailto:dave@example.com") == nil {
		t.Fatal("missing current ATTENDEE was not restored")
	}
	if mergeTestAttendee(master, "mailto:erin@example.com") == nil {
		t.Fatal("client-added ATTENDEE was lost")
	}
	override := components[ical.CompEvent+"\x00"+"20260102T100000Z"]
	if override == nil || getValue(override, ical.PropSummary) != "Client override" {
		t.Fatalf("client override was not preserved: %+v", override)
	}
	overrideCarol := mergeTestAttendee(override, "mailto:carol@example.com")
	if overrideCarol == nil || overrideCarol.Params.Get("CN") != "ServerOverride" || overrideCarol.Params.Get(ical.ParamParticipationStatus) != "ACCEPTED" {
		t.Fatalf("override ATTENDEE was not merged: %+v", overrideCarol)
	}
}
