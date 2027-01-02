package sched

import (
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-ical"

	"github.com/Top-Ranger/whitegopher/internal/store"
)

func mkProp(name, value string) *ical.Prop {
	p := ical.NewProp(name)
	p.Value = value
	return p
}

func TestWithoutMethod(t *testing.T) {
	cal := newCalendar("REQUEST")
	cal.Props.SetText(ical.PropVersion, "2.0")
	out := withoutMethod(cal)
	if out.Props.Get(ical.PropMethod) != nil {
		t.Fatal("METHOD still present")
	}
	if out.Props.Get(ical.PropVersion) == nil {
		t.Fatal("VERSION lost")
	}
	if cal.Props.Get(ical.PropMethod) == nil {
		t.Fatal("original was modified")
	}
}

func TestSetPartstat(t *testing.T) {
	c := ical.NewComponent(ical.CompEvent)
	c.Props.Set(mkProp(ical.PropAttendee, "mailto:alice@example.com"))
	c.Props.Set(mkProp(ical.PropAttendee, "mailto:bob@example.com"))
	isMe := func(a string) bool { return a == "mailto:bob@example.com" }
	setPartstat(c, isMe, "ACCEPTED")
	for _, p := range c.Props.Values(ical.PropAttendee) {
		if p.Value == "mailto:bob@example.com" {
			if p.Params.Get(ical.ParamParticipationStatus) != "ACCEPTED" {
				t.Fatalf("PARTSTAT = %q", p.Params.Get(ical.ParamParticipationStatus))
			}
		}
	}
}

func TestSequenceOf(t *testing.T) {
	c := ical.NewComponent(ical.CompEvent)
	if sequenceOf(c) != 0 {
		t.Fatal("no SEQUENCE should be 0")
	}
	c.Props.Set(mkProp(ical.PropSequence, "5"))
	if sequenceOf(c) != 5 {
		t.Fatalf("SEQUENCE = %d, want 5", sequenceOf(c))
	}
}

func TestMaxSequence(t *testing.T) {
	c1 := ical.NewComponent(ical.CompEvent)
	c1.Props.Set(mkProp(ical.PropSequence, "3"))
	c2 := ical.NewComponent(ical.CompEvent)
	c2.Props.Set(mkProp(ical.PropSequence, "7"))
	c3 := ical.NewComponent(ical.CompEvent)
	if maxSequence([]*ical.Component{c1, c2, c3}) != 7 {
		t.Fatal("maxSequence wrong")
	}
	if maxSequence(nil) != 0 {
		t.Fatal("maxSequence of nil should be 0")
	}
}

func TestScheduleAgentServer(t *testing.T) {
	p := mkProp(ical.PropAttendee, "mailto:a@b.c")
	if !scheduleAgentServer(p) {
		t.Fatal("absent SCHEDULE-AGENT should be server")
	}
	p.Params.Set("SCHEDULE-AGENT", "SERVER")
	if !scheduleAgentServer(p) {
		t.Fatal("SCHEDULE-AGENT=SERVER should be true")
	}
	p.Params.Set("SCHEDULE-AGENT", "CLIENT")
	if scheduleAgentServer(p) {
		t.Fatal("SCHEDULE-AGENT=CLIENT should be false")
	}
}

func TestEncodePure(t *testing.T) {
	cal := newCalendar("")
	cal.Props.SetText(ical.PropVersion, "2.0")
	cal.Props.SetText(ical.PropProductID, "-//test//EN")
	ev := ical.NewComponent(ical.CompEvent)
	ev.Props.SetText(ical.PropUID, "test-uid")
	ev.Props.SetText(ical.PropSummary, "Test Event")
	cal.Children = append(cal.Children, ev)
	out := Encode(cal)
	s := string(out)
	if !strings.Contains(s, "BEGIN:VCALENDAR") || !strings.Contains(s, "END:VCALENDAR") {
		t.Fatalf("missing VCALENDAR wrapper:\n%s", s)
	}
	if !strings.Contains(s, "BEGIN:VEVENT") || !strings.Contains(s, "END:VEVENT") {
		t.Fatalf("missing VEVENT:\n%s", s)
	}
	if !strings.Contains(s, "UID:test-uid") {
		t.Fatalf("missing UID:\n%s", s)
	}
}

func TestCloneComponentPure(t *testing.T) {
	orig := ical.NewComponent(ical.CompEvent)
	orig.Props.SetText(ical.PropUID, "uid-1")
	clone := CloneComponent(orig)
	if clone.Props.Get(ical.PropUID).Value != "uid-1" {
		t.Fatal("clone lost property")
	}
	clone.Props.SetText(ical.PropUID, "uid-2")
	if orig.Props.Get(ical.PropUID).Value != "uid-1" {
		t.Fatal("clone is not deep")
	}
}

func TestContainsPure(t *testing.T) {
	if !contains([]string{"a", "b", "c"}, "b") {
		t.Fatal("should contain b")
	}
	if contains([]string{"a", "b"}, "z") {
		t.Fatal("should not contain z")
	}
	if contains(nil, "a") {
		t.Fatal("nil list should not contain anything")
	}
}

func TestDateTimePure(t *testing.T) {
	c := ical.NewComponent(ical.CompEvent)
	c.Props.Set(mkProp(ical.PropDateTimeStart, "20260315T100000Z"))
	tm, err := dateTime(c, ical.PropDateTimeStart)
	if err != nil {
		t.Fatal(err)
	}
	if tm.Year() != 2026 || tm.Month() != 3 || tm.Day() != 15 {
		t.Fatalf("wrong time: %v", tm)
	}
	_, err = dateTime(c, ical.PropDateTimeEnd)
	if err == nil {
		t.Fatal("expected error for missing DTEND")
	}
}

func TestSignificantChangePure(t *testing.T) {
	mk := func(seq, loc string) *schedObject {
		c := ical.NewComponent(ical.CompEvent)
		c.Props.SetText(ical.PropUID, "uid")
		if seq != "" {
			c.Props.SetText(ical.PropSequence, seq)
		}
		if loc != "" {
			c.Props.SetText(ical.PropLocation, loc)
		}
		return &schedObject{comps: []*ical.Component{c}}
	}
	if significantChange(mk("1", "Room A"), mk("1", "Room A")) {
		t.Fatal("identical objects reported as changed")
	}
	if !significantChange(mk("1", "Room A"), mk("1", "Room B")) {
		t.Fatal("location change not detected")
	}
	if !significantChange(mk("1", ""), mk("2", "")) {
		t.Fatal("sequence change not detected")
	}
}

func TestByRID(t *testing.T) {
	c1 := ical.NewComponent(ical.CompEvent)
	c1.Props.SetText(ical.PropRecurrenceID, "rid-1")
	m := byRID([]*ical.Component{c1})
	if len(m) != 1 {
		t.Fatalf("byRID len = %d", len(m))
	}
	if _, ok := m["rid-1"]; !ok {
		t.Fatal("rid key missing")
	}
	// Component without RECURRENCE-ID gets empty-string key.
	c2 := ical.NewComponent(ical.CompEvent)
	m2 := byRID([]*ical.Component{c2})
	if _, ok := m2[""]; !ok {
		t.Fatal("empty key missing for component without RECURRENCE-ID")
	}
}

func TestPropSignature(t *testing.T) {
	c := ical.NewComponent(ical.CompEvent)
	c.Props.SetText(ical.PropLocation, "Room A")
	sig1 := propSignature(c, ical.PropLocation)
	if !strings.Contains(sig1, "Room A") {
		t.Fatalf("signature = %q", sig1)
	}
	if propSignature(c, ical.PropDescription) != "" {
		t.Fatal("missing property should have empty signature")
	}
}

func TestNewScheduleTagPure(t *testing.T) {
	tag, err := NewScheduleTag()
	if err != nil {
		t.Fatal(err)
	}
	if len(tag) != 24 {
		t.Fatalf("tag length = %d, want 24", len(tag))
	}
	tag2, _ := NewScheduleTag()
	if tag == tag2 {
		t.Fatal("tags should be unique")
	}
}

func TestOverlapsWindow(t *testing.T) {
	rs := time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC)
	re := time.Date(2026, 3, 16, 0, 0, 0, 0, time.UTC)
	s := time.Date(2026, 3, 15, 10, 0, 0, 0, time.UTC)
	e := time.Date(2026, 3, 15, 11, 0, 0, 0, time.UTC)
	if !overlapsWindow(s, e, rs, re) {
		t.Fatal("should overlap")
	}
	s2 := time.Date(2026, 3, 14, 10, 0, 0, 0, time.UTC)
	e2 := time.Date(2026, 3, 14, 11, 0, 0, 0, time.UTC)
	if overlapsWindow(s2, e2, rs, re) {
		t.Fatal("should not overlap")
	}
	z := time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	if !overlapsWindow(z, z, rs, re) {
		t.Fatal("zero-duration inside window should overlap")
	}
	if !overlapsWindow(rs, rs, rs, re) {
		t.Fatal("zero-duration at start should overlap")
	}
	if overlapsWindow(re, re, rs, re) {
		t.Fatal("zero-duration at end should not overlap")
	}
}

func TestCarryOver(t *testing.T) {
	old := newCalendar("")
	oldEv := ical.NewComponent(ical.CompEvent)
	oldEv.Props.SetText(ical.PropUID, "uid-1")
	oldEv.Props.SetText(ical.PropSequence, "1")
	att := mkProp(ical.PropAttendee, "mailto:alice@example.com")
	att.Params.Set(ical.ParamParticipationStatus, "DECLINED")
	oldEv.Props.Set(att)
	alarm := ical.NewComponent(ical.CompAlarm)
	oldEv.Children = append(oldEv.Children, alarm)
	old.Children = append(old.Children, oldEv)

	nc := newCalendar("")
	ncEv := ical.NewComponent(ical.CompEvent)
	ncEv.Props.SetText(ical.PropUID, "uid-1")
	ncEv.Props.SetText(ical.PropSequence, "1")
	nc.Children = append(nc.Children, ncEv)

	isMe := func(a string) bool { return a == "mailto:alice@example.com" }
	carryOver(old, nc, isMe)

	hasAlarm := false
	for _, ch := range ncEv.Children {
		if ch.Name == ical.CompAlarm {
			hasAlarm = true
		}
	}
	if !hasAlarm {
		t.Fatal("alarm not carried over")
	}
}

func TestSchedulableComponentFilter(t *testing.T) {
	cal := newCalendar("REQUEST")
	ev := ical.NewComponent(ical.CompEvent)
	ev.Props.SetText(ical.PropUID, "u1")
	todo := ical.NewComponent(ical.CompToDo)
	todo.Props.SetText(ical.PropUID, "u2")
	fb := ical.NewComponent(ical.CompFreeBusy)
	fb.Props.SetText(ical.PropUID, "u3")
	journal := ical.NewComponent(ical.CompJournal)
	journal.Props.SetText(ical.PropUID, "u4")
	tz := ical.NewComponent(ical.CompTimezone)
	cal.Children = []*ical.Component{ev, todo, fb, journal, tz}
	got := schedulable(cal)
	if len(got) != 3 {
		t.Fatalf("schedulable returned %d components, want 3", len(got))
	}
	for _, c := range got {
		if c.Name == ical.CompJournal || c.Name == ical.CompTimezone {
			t.Errorf("schedulable included %s", c.Name)
		}
	}
}

func TestHandleOutboxMissingUID(t *testing.T) {
	svc := &Service{}
	body := []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nMETHOD:REQUEST\r\nBEGIN:VEVENT\r\n" +
		"DTSTAMP:20260101T000000Z\r\nDTSTART:20260310T100000Z\r\nDTEND:20260310T110000Z\r\n" +
		"ORGANIZER:mailto:alice@example.com\r\nATTENDEE:mailto:bob@example.com\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
	_, err := svc.HandleOutbox(store.User{Username: "alice"}, body, nil)
	if err != ErrInvalidMessage {
		t.Fatalf("missing UID: got %v, want ErrInvalidMessage", err)
	}
}

func TestHandleOutboxDtendPlusDuration(t *testing.T) {
	svc := &Service{}
	base := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nMETHOD:REQUEST\r\nBEGIN:VEVENT\r\nUID:x\r\n" +
		"DTSTAMP:20260101T000000Z\r\nDTSTART:20260310T100000Z\r\nDTEND:20260310T110000Z\r\nDURATION:PT1H\r\n" +
		"ORGANIZER:mailto:alice@example.com\r\nATTENDEE:mailto:bob@example.com\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	_, err := svc.HandleOutbox(store.User{Username: "alice"}, []byte(base), nil)
	if err != ErrInvalidMessage {
		t.Fatalf("DTEND+DURATION VEVENT: got %v, want ErrInvalidMessage", err)
	}
	// VTODO with DUE+DURATION.
	todo := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nMETHOD:REQUEST\r\nBEGIN:VTODO\r\nUID:t\r\n" +
		"DTSTAMP:20260101T000000Z\r\nDTSTART:20260310T100000Z\r\nDUE:20260310T110000Z\r\nDURATION:PT1H\r\n" +
		"ORGANIZER:mailto:alice@example.com\r\nATTENDEE:mailto:bob@example.com\r\nEND:VTODO\r\nEND:VCALENDAR\r\n"
	_, err = svc.HandleOutbox(store.User{Username: "alice"}, []byte(todo), nil)
	if err != ErrInvalidMessage {
		t.Fatalf("DUE+DURATION VTODO: got %v, want ErrInvalidMessage", err)
	}
}

func TestHandleOutboxFreeBusyReplyMethod(t *testing.T) {
	reply := []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nMETHOD:REPLY\r\nBEGIN:VFREEBUSY\r\nUID:fb1\r\n" +
		"DTSTAMP:20260101T000000Z\r\nDTSTART:20260310T000000Z\r\nDTEND:20260311T000000Z\r\n" +
		"ORGANIZER:mailto:bob@example.com\r\nATTENDEE:mailto:alice@example.com\r\nEND:VFREEBUSY\r\nEND:VCALENDAR\r\n")
	veventReply := []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nMETHOD:REPLY\r\nBEGIN:VEVENT\r\nUID:e1\r\n" +
		"DTSTAMP:20260101T000000Z\r\nDTSTART:20260310T000000Z\r\nDTEND:20260310T110000Z\r\n" +
		"ORGANIZER:mailto:bob@example.com\r\nATTENDEE:mailto:alice@example.com\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
	for _, body := range [][]byte{reply, veventReply} {
		cal, err := decode(body)
		if err != nil {
			t.Fatal(err)
		}
		components := schedulable(cal)
		if err := validateITIPMessage(cal, "REPLY", components[0]); err != nil {
			t.Errorf("valid REPLY rejected: %v", err)
		}
	}
}

func TestRevisionCompare(t *testing.T) {
	component := func(sequence, stamp string) *ical.Component {
		c := ical.NewComponent(ical.CompEvent)
		c.Props.SetText(ical.PropSequence, sequence)
		c.Props.SetText(ical.PropDateTimeStamp, stamp)
		return c
	}
	older := component("2", "20260102T000000Z")
	newer := component("2", "20260103T000000Z")
	if revisionCompare(older, newer) >= 0 || revisionCompare(newer, older) <= 0 || revisionCompare(older, older) != 0 {
		t.Fatal("DTSTAMP tie-breaker is incorrect")
	}
	higher := component("3", "20260101T000000Z")
	if revisionCompare(higher, newer) <= 0 || revisionCompare(newer, higher) >= 0 {
		t.Fatal("SEQUENCE must take precedence over DTSTAMP")
	}
}

func TestDecodeTextValue(t *testing.T) {
	input := `Lunch\, with é\; semi\\slash\nnext`
	want := "Lunch, with é; semi\\slash\nnext"
	if got := decodeTextValue(input); got != want {
		t.Fatalf("decodeTextValue() = %q, want %q", got, want)
	}
}

func TestCancelCalendarDistinguishesWholeEventAndUninvite(t *testing.T) {
	cal := newCalendar("")
	master := ical.NewComponent(ical.CompEvent)
	master.Props.SetText(ical.PropSequence, "1")
	master.Props.SetText(ical.PropStatus, "CONFIRMED")
	override := ical.NewComponent(ical.CompEvent)
	override.Props.SetText(ical.PropSequence, "4")
	override.Props.SetText(ical.PropRecurrenceID, "20260311T100000Z")
	cal.Children = []*ical.Component{master, override}
	svc := &Service{Now: func() time.Time { return time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC) }}
	o := &schedObject{cal: cal, comps: []*ical.Component{master, override}}
	uninvite := svc.cancelCalendar(o, false)
	for i, want := range []string{"2", "5"} {
		c := schedulable(uninvite)[i]
		if getValue(c, ical.PropSequence) != want || c.Props.Get(ical.PropStatus) != nil || getValue(c, ical.PropDateTimeStamp) != "20260203T040506Z" {
			t.Errorf("uninvite component %d = %+v", i, c.Props)
		}
	}
	whole := svc.cancelCalendar(o, true)
	for i, want := range []string{"2", "5"} {
		c := schedulable(whole)[i]
		if getValue(c, ical.PropSequence) != want || getValue(c, ical.PropStatus) != "CANCELLED" {
			t.Errorf("whole-event component %d = %+v", i, c.Props)
		}
	}
}

func TestAddresses(t *testing.T) {
	u := store.User{Username: "alice", Email: "alice@example.com"}
	noEmail := store.User{Username: "bob"}

	rel := &Service{BasePath: "/dav"}
	got := rel.Addresses(u)
	if len(got) != 2 || got[0] != "mailto:alice@example.com" || got[1] != "/dav/principals/alice/" {
		t.Errorf("relative addresses = %v", got)
	}
	got = rel.Addresses(noEmail)
	if len(got) != 1 || got[0] != "/dav/principals/bob/" {
		t.Errorf("relative addresses without email = %v", got)
	}

	abs := &Service{BasePath: "/dav", BaseURL: "https://cal.example.com"}
	got = abs.Addresses(u)
	if len(got) != 2 || got[0] != "mailto:alice@example.com" || got[1] != "https://cal.example.com/dav/principals/alice/" {
		t.Errorf("absolute addresses = %v", got)
	}
	got = abs.Addresses(noEmail)
	if len(got) != 1 || got[0] != "https://cal.example.com/dav/principals/bob/" {
		t.Errorf("absolute addresses without email = %v", got)
	}

	// A trailing slash on BaseURL must not produce a double slash.
	trailing := &Service{BasePath: "/dav", BaseURL: "https://cal.example.com/"}
	got = trailing.Addresses(noEmail)
	if len(got) != 1 || got[0] != "https://cal.example.com/dav/principals/bob/" {
		t.Errorf("addresses with trailing-slash BaseURL = %v", got)
	}

	// pathOf must extract the path from an absolute address so that isUser
	// and lookup keep working regardless of BaseURL.
	if p := pathOf("https://cal.example.com/dav/principals/alice/"); p != "/dav/principals/alice/" {
		t.Errorf("pathOf(absolute) = %q", p)
	}
	if !abs.isUser("https://cal.example.com/dav/principals/alice/", u) {
		t.Error("isUser rejected absolute principal URL")
	}
	if !rel.isUser("/dav/principals/alice/", u) {
		t.Error("isUser rejected relative principal path")
	}
}
