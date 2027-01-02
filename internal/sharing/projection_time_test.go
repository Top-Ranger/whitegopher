package sharing_test

import (
	"testing"
	"time"

	"github.com/emersion/go-ical"

	"github.com/Top-Ranger/whitegopher/internal/icaltime"
	"github.com/Top-Ranger/whitegopher/internal/index"
	"github.com/Top-Ranger/whitegopher/internal/sharing"
)

// TestStripPrivatePreservesEmbeddedZoneTimeFields proves that per-user sharing
// projection removes private TRANSP/VALARM data without altering the embedded
// VTIMEZONE or the event's time fields, so the projected object still
// evaluates the embedded zone to the same instants and yields the same
// occurrence bounds. Base-object bounds therefore remain applicable.
func TestStripPrivatePreservesEmbeddedZoneTimeFields(t *testing.T) {
	data := []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\n" +
		"BEGIN:VTIMEZONE\r\nTZID:Custom/DST\r\n" +
		"BEGIN:DAYLIGHT\r\nDTSTART:20000312T020000\r\nTZOFFSETFROM:-0500\r\nTZOFFSETTO:-0400\r\nRRULE:FREQ=YEARLY;BYMONTH=3;BYDAY=2SU\r\nEND:DAYLIGHT\r\n" +
		"BEGIN:STANDARD\r\nDTSTART:20001105T020000\r\nTZOFFSETFROM:-0400\r\nTZOFFSETTO:-0500\r\nRRULE:FREQ=YEARLY;BYMONTH=11;BYDAY=1SU\r\nEND:STANDARD\r\n" +
		"END:VTIMEZONE\r\n" +
		"BEGIN:VEVENT\r\nUID:shared\r\nDTSTAMP:20260101T000000Z\r\n" +
		"DTSTART;TZID=Custom/DST:20260701T120000\r\nDTEND;TZID=Custom/DST:20260701T130000\r\n" +
		"TRANSP:TRANSPARENT\r\n" +
		"BEGIN:VALARM\r\nACTION:DISPLAY\r\nTRIGGER:-PT15M\r\nEND:VALARM\r\n" +
		"END:VEVENT\r\nEND:VCALENDAR\r\n")

	projected, err := sharing.StripPrivateCalendar(data)
	if err != nil {
		t.Fatal(err)
	}

	// The embedded zone definition and its observances survive intact.
	var zone *ical.Component
	var event *ical.Component
	for _, child := range projected.Children {
		switch child.Name {
		case ical.CompTimezone:
			zone = child
		case ical.CompEvent:
			event = child
		}
	}
	if zone == nil {
		t.Fatal("projected calendar lost its VTIMEZONE")
	}
	if len(zone.Children) != 2 {
		t.Fatalf("projected VTIMEZONE has %d observances, want 2", len(zone.Children))
	}
	if event == nil {
		t.Fatal("projected calendar lost its VEVENT")
	}
	// Private data is stripped...
	if event.Props.Get(ical.PropTransparency) != nil {
		t.Fatal("projected event retained TRANSP")
	}
	for _, child := range event.Children {
		if child.Name == ical.CompAlarm {
			t.Fatal("projected event retained VALARM")
		}
	}
	// ...but the time fields are unchanged.
	start := event.Props.Get(ical.PropDateTimeStart)
	if start == nil || start.Value != "20260701T120000" || start.Params.Get(ical.ParamTimezoneID) != "Custom/DST" {
		t.Fatalf("projected DTSTART changed: %+v", start)
	}

	// The projected object still evaluates the embedded zone to the same
	// instant: 2026-07-01 12:00 at the embedded July offset -0400 = 16:00 UTC.
	evaluator, err := icaltime.NewEvaluator(projected, nil)
	if err != nil {
		t.Fatal(err)
	}
	instant, err := evaluator.DateTime(start)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 7, 1, 16, 0, 0, 0, time.UTC)
	if !instant.Equal(want) {
		t.Fatalf("projected instant = %s, want %s", instant.Format(time.RFC3339), want.Format(time.RFC3339))
	}

	// The projected object yields the same occurrence bounds as the original,
	// so base-object bounds remain applicable to the per-user projection.
	originalCal, err := index.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	originalEval, err := icaltime.NewEvaluator(originalCal, nil)
	if err != nil {
		t.Fatal(err)
	}
	var originalEvent *ical.Component
	for _, child := range originalCal.Children {
		if child.Name == ical.CompEvent {
			originalEvent = child
		}
	}
	originalResult := originalEval.Occurrences(originalEvent, icaltime.Window{})
	projectedResult := evaluator.Occurrences(event, icaltime.Window{})
	if !originalResult.Complete() || !projectedResult.Complete() {
		t.Fatalf("occurrence evaluation incomplete: original %s, projected %s",
			originalResult.Status, projectedResult.Status)
	}
	if len(originalResult.Instances) != len(projectedResult.Instances) {
		t.Fatalf("instance count changed by projection: original %d, projected %d",
			len(originalResult.Instances), len(projectedResult.Instances))
	}
	for i := range originalResult.Instances {
		o, p := originalResult.Instances[i], projectedResult.Instances[i]
		if !o.Start.Equal(p.Start) || !o.End.Equal(p.End) {
			t.Fatalf("instance %d changed by projection: original %s/%s, projected %s/%s",
				i, o.Start.Format(time.RFC3339), o.End.Format(time.RFC3339),
				p.Start.Format(time.RFC3339), p.End.Format(time.RFC3339))
		}
	}
}
