package sched

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/emersion/go-ical"

	"github.com/Top-Ranger/whitegopher/internal/icaltime"
)

func schedulingEvaluator(t *testing.T, cal *ical.Calendar, fallback *icaltime.Fallback) *icaltime.Evaluator {
	t.Helper()
	evaluator, err := icaltime.NewEvaluator(cal, fallback)
	if err != nil {
		t.Fatal(err)
	}
	return evaluator
}

func schedulingWall(t *testing.T, prop *ical.Prop) icaltime.WallTime {
	t.Helper()
	wall, err := icaltime.ParseWallTime(prop)
	if err != nil {
		t.Fatal(err)
	}
	return wall
}

func TestRIDKeyUsesWallFormAndTZID(t *testing.T) {
	zoned := ical.NewComponent(ical.CompEvent)
	zoned.Props.Set(&ical.Prop{Name: ical.PropRecurrenceID, Value: "20260308T090000", Params: ical.Params{ical.ParamTimezoneID: {"America/New_York"}}})
	utc := ical.NewComponent(ical.CompEvent)
	utc.Props.Set(&ical.Prop{Name: ical.PropRecurrenceID, Value: "20260308T130000Z", Params: ical.Params{}})
	if ridKey(zoned) == ridKey(utc) {
		t.Fatalf("different wall forms collided as %q", ridKey(zoned))
	}
	same := ical.NewComponent(ical.CompEvent)
	same.Props.Set(&ical.Prop{Name: ical.PropRecurrenceID, Value: "20260308T090000", Params: ical.Params{ical.ParamTimezoneID: {"America/New_York"}}})
	if ridKey(zoned) != ridKey(same) {
		t.Fatalf("identical wall forms differ: %q and %q", ridKey(zoned), ridKey(same))
	}
}

func TestDeclineInstancePreservesWallFormAndDuration(t *testing.T) {
	t.Run("nominal zoned duration", func(t *testing.T) {
		cal := mustCal(t,
			"BEGIN:VEVENT",
			"UID:nominal",
			"DTSTAMP:20260101T000000Z",
			"DTSTART;TZID=America/New_York:20260307T090000",
			"DURATION:P1D",
			"RRULE:FREQ=DAILY;COUNT=2",
			"END:VEVENT",
		)
		master := schedulable(cal)[0]
		wall := schedulingWall(t, &ical.Prop{Name: ical.PropRecurrenceID, Value: "20260308T090000", Params: ical.Params{ical.ParamTimezoneID: {"America/New_York"}}})
		declined := declineInstance(master, wall, schedulingEvaluator(t, cal, nil))
		if declined == nil {
			t.Fatal("decline was not generated")
		}
		if got := getValue(declined, ical.PropDuration); got != "P1D" {
			t.Fatalf("DURATION = %q, expected P1D", got)
		}
		for _, name := range []string{ical.PropRecurrenceID, ical.PropDateTimeStart} {
			prop := declined.Props.Get(name)
			if prop == nil || prop.Value != "20260308T090000" || prop.Params.Get(ical.ParamTimezoneID) != "America/New_York" {
				t.Errorf("%s = %+v, expected original TZID form", name, prop)
			}
		}
	})
	t.Run("exact zoned duration", func(t *testing.T) {
		cal := mustCal(t,
			"BEGIN:VEVENT",
			"UID:exact",
			"DTSTAMP:20260101T000000Z",
			"DTSTART;TZID=America/New_York:20260307T090000",
			"DTEND;TZID=America/New_York:20260308T090000",
			"RRULE:FREQ=DAILY;COUNT=2",
			"END:VEVENT",
		)
		master := schedulable(cal)[0]
		wall := schedulingWall(t, &ical.Prop{Name: ical.PropRecurrenceID, Value: "20260308T090000", Params: ical.Params{ical.ParamTimezoneID: {"America/New_York"}}})
		declined := declineInstance(master, wall, schedulingEvaluator(t, cal, nil))
		if declined == nil {
			t.Fatal("decline was not generated")
		}
		end := declined.Props.Get(ical.PropDateTimeEnd)
		if end == nil || end.Value != "20260309T080000" || end.Params.Get(ical.ParamTimezoneID) != "America/New_York" {
			t.Fatalf("DTEND = %+v, expected 20260309T080000 in America/New_York", end)
		}
	})
	t.Run("DATE exclusive end", func(t *testing.T) {
		cal := mustCal(t,
			"BEGIN:VEVENT",
			"UID:date",
			"DTSTAMP:20260101T000000Z",
			"DTSTART;VALUE=DATE:20260308",
			"DTEND;VALUE=DATE:20260310",
			"RRULE:FREQ=DAILY;COUNT=2",
			"END:VEVENT",
		)
		master := schedulable(cal)[0]
		wall := schedulingWall(t, &ical.Prop{Name: ical.PropRecurrenceID, Value: "20260309", Params: ical.Params{ical.ParamValue: {"DATE"}}})
		declined := declineInstance(master, wall, schedulingEvaluator(t, cal, nil))
		if declined == nil {
			t.Fatal("decline was not generated")
		}
		end := declined.Props.Get(ical.PropDateTimeEnd)
		if end == nil || end.Value != "20260311" || end.ValueType() != ical.ValueDate {
			t.Fatalf("DTEND = %+v, expected DATE 20260311", end)
		}
	})
}

func TestNewOverrideDurationInheritance(t *testing.T) {
	reply := func(value string, params ical.Params) *ical.Component {
		cal := mustCal(t,
			"BEGIN:VEVENT",
			"UID:series",
			"DTSTAMP:20260101T000000Z",
			"ORGANIZER:mailto:owner@example.com",
			"ATTENDEE;PARTSTAT=ACCEPTED:mailto:bob@example.com",
			"END:VEVENT",
		)
		component := schedulable(cal)[0]
		component.Props.Set(&ical.Prop{Name: ical.PropRecurrenceID, Value: value, Params: params})
		return component
	}
	t.Run("nominal days remain nominal", func(t *testing.T) {
		cal := mustCal(t,
			"BEGIN:VEVENT",
			"UID:series",
			"DTSTAMP:20260101T000000Z",
			"ORGANIZER:mailto:owner@example.com",
			"ATTENDEE:mailto:bob@example.com",
			"DTSTART;TZID=America/New_York:20260307T090000",
			"DURATION:P1D",
			"RRULE:FREQ=DAILY;COUNT=2",
			"END:VEVENT",
		)
		rc := reply("20260308T090000", ical.Params{ical.ParamTimezoneID: {"America/New_York"}})
		override := newOverrideWithEvaluator(schedulable(cal), rc, schedulingEvaluator(t, cal, nil))
		if override == nil || getValue(override, ical.PropDuration) != "P1D" || override.Props.Get(ical.PropDateTimeEnd) != nil {
			t.Fatalf("override = %+v, expected nominal P1D without DTEND", override)
		}
	})
	t.Run("exact instant duration", func(t *testing.T) {
		cal := mustCal(t,
			"BEGIN:VEVENT",
			"UID:series",
			"DTSTAMP:20260101T000000Z",
			"ORGANIZER:mailto:owner@example.com",
			"ATTENDEE:mailto:bob@example.com",
			"DTSTART;TZID=America/New_York:20260307T090000",
			"DTEND;TZID=America/New_York:20260308T090000",
			"RRULE:FREQ=DAILY;COUNT=2",
			"END:VEVENT",
		)
		rc := reply("20260308T090000", ical.Params{ical.ParamTimezoneID: {"America/New_York"}})
		override := newOverrideWithEvaluator(schedulable(cal), rc, schedulingEvaluator(t, cal, nil))
		if override == nil || getValue(override, ical.PropDuration) != "PT23H" {
			t.Fatalf("override = %+v, expected exact PT23H", override)
		}
	})
	t.Run("DATE duration uses calendar days", func(t *testing.T) {
		cal := mustCal(t,
			"BEGIN:VEVENT",
			"UID:series",
			"DTSTAMP:20260101T000000Z",
			"ORGANIZER:mailto:owner@example.com",
			"ATTENDEE:mailto:bob@example.com",
			"DTSTART;VALUE=DATE:20261031",
			"DTEND;VALUE=DATE:20261103",
			"RRULE:FREQ=DAILY;COUNT=2",
			"END:VEVENT",
		)
		rc := reply("20261101", ical.Params{ical.ParamValue: {"DATE"}})
		override := newOverrideWithEvaluator(schedulable(cal), rc, schedulingEvaluator(t, cal, nil))
		if override == nil || getValue(override, ical.PropDuration) != "P3D" {
			t.Fatalf("override = %+v, expected calendar P3D", override)
		}
	})
}

func TestWhenTextUsesCalendarDatesAndResolvedZones(t *testing.T) {
	zoneCalendar := mustCal(t, "BEGIN:VTIMEZONE", "TZID:America/New_York", "END:VTIMEZONE")
	fallback := &icaltime.Fallback{Zone: zoneCalendar.Children[0], Source: icaltime.ZoneSourceCollection}
	allDay := mustCal(t,
		"BEGIN:VEVENT",
		"UID:date",
		"DTSTAMP:20260101T000000Z",
		"DTSTART;VALUE=DATE:20261101",
		"DTEND;VALUE=DATE:20261102",
		"END:VEVENT",
	)
	text := whenText(schedulable(allDay)[0], schedulingEvaluator(t, allDay, fallback))
	if text != "Sunday, 1 November 2026 (all day)" {
		t.Fatalf("all-day text = %q", text)
	}
	zoned := mustCal(t,
		"BEGIN:VEVENT",
		"UID:zoned",
		"DTSTAMP:20260101T000000Z",
		"DTSTART;TZID=America/New_York:20260307T090000",
		"DTEND;TZID=America/New_York:20260308T090000",
		"END:VEVENT",
	)
	text = whenText(schedulable(zoned)[0], schedulingEvaluator(t, zoned, nil))
	for _, want := range []string{"Saturday, 7 March 2026, 09:00", "Sunday, 8 March 2026, 09:00", "EST"} {
		if !strings.Contains(text, want) {
			t.Errorf("zoned text %q does not contain %q", text, want)
		}
	}
}

func TestITIPRecurrenceUsesSharedEvaluator(t *testing.T) {
	cal := mustCal(t,
		"BEGIN:VTIMEZONE",
		"TZID:Custom/Fixed",
		"BEGIN:STANDARD",
		"DTSTART:19700101T000000",
		"TZOFFSETFROM:+0530",
		"TZOFFSETTO:+0530",
		"END:STANDARD",
		"END:VTIMEZONE",
		"BEGIN:VEVENT",
		"UID:fixed",
		"DTSTAMP:20260101T000000Z",
		"DTSTART;TZID=Custom/Fixed:20260301T090000",
		"RRULE:FREQ=DAILY;COUNT=2",
		"END:VEVENT",
		"BEGIN:VEVENT",
		"UID:fixed",
		"DTSTAMP:20260101T000000Z",
		"RECURRENCE-ID;TZID=Custom/Fixed:20260302T090000",
		"DTSTART;TZID=Custom/Fixed:20260302T090000",
		"END:VEVENT",
	)
	components := schedulable(cal)
	if !validITIPRecurrence(cal, components, components[1]) {
		t.Fatal("valid fixed-zone recurrence ID was rejected")
	}
	components[1].Props.Get(ical.PropRecurrenceID).Value = "20260302T100000"
	if validITIPRecurrence(cal, components, components[1]) {
		t.Fatal("out-of-set recurrence ID was accepted")
	}
}

func TestOutboxDateTimeUsesMessageZone(t *testing.T) {
	cal := mustCal(t,
		"BEGIN:VTIMEZONE",
		"TZID:Custom/Fixed",
		"BEGIN:STANDARD",
		"DTSTART:19700101T000000",
		"TZOFFSETFROM:+0530",
		"TZOFFSETTO:+0530",
		"END:STANDARD",
		"END:VTIMEZONE",
		"BEGIN:VEVENT",
		"UID:fixed",
		"DTSTAMP:20260101T000000Z",
		"DTSTART;TZID=Custom/Fixed:20260701T120000",
		"END:VEVENT",
	)
	got, err := dateTime(schedulable(cal)[0], ical.PropDateTimeStart, schedulingEvaluator(t, cal, nil))
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 7, 1, 6, 30, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("dateTime = %s, expected %s", got, want)
	}
}

// TestSchedulingTZURLNotDereferenced proves WP10.6 §5.5 for the scheduling
// paths: outbox dateTime resolution, notification whenText rendering, and the
// occurrence evaluation used for overrides all resolve through a TZURL-carrying
// zone's embedded rules without any network request.
func TestSchedulingTZURLNotDereferenced(t *testing.T) {
	var requests atomic.Int32
	loopback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		_, _ = w.Write([]byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VTIMEZONE\r\nTZID:Custom/TZURL\r\nBEGIN:STANDARD\r\nDTSTART:19700101T000000\r\nTZOFFSETFROM:+1200\r\nTZOFFSETTO:+1200\r\nEND:STANDARD\r\nEND:VTIMEZONE\r\nEND:VCALENDAR\r\n"))
	}))
	defer loopback.Close()

	cal := mustCal(t,
		"BEGIN:VTIMEZONE",
		"TZID:Custom/TZURL",
		"TZURL:"+loopback.URL,
		"BEGIN:DAYLIGHT",
		"DTSTART:20000312T020000",
		"TZOFFSETFROM:-0500",
		"TZOFFSETTO:-0400",
		"RRULE:FREQ=YEARLY;BYMONTH=3;BYDAY=2SU",
		"END:DAYLIGHT",
		"BEGIN:STANDARD",
		"DTSTART:20001105T020000",
		"TZOFFSETFROM:-0400",
		"TZOFFSETTO:-0500",
		"RRULE:FREQ=YEARLY;BYMONTH=11;BYDAY=1SU",
		"END:STANDARD",
		"END:VTIMEZONE",
		"BEGIN:VEVENT",
		"UID:tzurl",
		"DTSTAMP:20260101T000000Z",
		"DTSTART;TZID=Custom/TZURL:20260701T120000",
		"DTEND;TZID=Custom/TZURL:20260701T130000",
		"RRULE:FREQ=DAILY;COUNT=2",
		"END:VEVENT",
	)
	evaluator := schedulingEvaluator(t, cal, nil)
	event := schedulable(cal)[0]

	// Outbox dateTime resolution uses the embedded July offset -0400.
	got, err := dateTime(event, ical.PropDateTimeStart, evaluator)
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 7, 1, 16, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Fatalf("dateTime = %s, expected %s (embedded rules, not the URL)", got, want)
	}

	// Notification whenText rendering resolves through the same evaluator.
	text := whenText(event, evaluator)
	if !strings.Contains(text, "12:00") {
		t.Fatalf("whenText did not render the embedded local time: %q", text)
	}

	// Occurrence evaluation (used for override handling) expands via embedded rules.
	result := evaluator.Occurrences(event, icaltime.Window{})
	if !result.Complete() || len(result.Instances) != 2 {
		t.Fatalf("occurrences = %v/%d, want complete/2", result.Status, len(result.Instances))
	}

	if got := requests.Load(); got != 0 {
		t.Fatalf("TZURL received %d requests across scheduling operations, expected none", got)
	}
}
