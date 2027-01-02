package icaltime

import (
	"testing"
	"time"

	"github.com/emersion/go-ical"
)

func freeBusyProp(value, tzid string) *ical.Prop {
	prop := ical.NewProp(ical.PropFreeBusy)
	prop.Value = value
	if tzid != "" {
		prop.Params.Set(ical.ParamTimezoneID, tzid)
	}
	return prop
}

func TestPeriodResolvesFormsAndZones(t *testing.T) {
	tests := []struct {
		name          string
		object        *ical.Calendar
		fallback      *Fallback
		prop          *ical.Prop
		expectedStart string
		expectedEnd   string
		hours         int
	}{
		{
			name:          "fixed offset",
			object:        calendarWithZones(fixedZone("Custom/Fixed", "+0530")),
			prop:          freeBusyProp("20260701T120000/20260701T130000", "Custom/Fixed"),
			expectedStart: "2026-07-01T06:30:00Z",
			expectedEnd:   "2026-07-01T07:30:00Z",
			hours:         1,
		},
		{
			name:          "IANA explicit end across spring DST",
			prop:          freeBusyProp("20260307T090000/20260308T090000", "America/New_York"),
			expectedStart: "2026-03-07T14:00:00Z",
			expectedEnd:   "2026-03-08T13:00:00Z",
			hours:         23,
		},
		{
			name:          "IANA nominal day across spring DST",
			prop:          freeBusyProp("20260307T090000/P1D", "America/New_York"),
			expectedStart: "2026-03-07T14:00:00Z",
			expectedEnd:   "2026-03-08T13:00:00Z",
			hours:         23,
		},
		{
			name:          "IANA nominal day across fall DST",
			prop:          freeBusyProp("20261031T090000/P1D", "America/New_York"),
			expectedStart: "2026-10-31T13:00:00Z",
			expectedEnd:   "2026-11-01T14:00:00Z",
			hours:         25,
		},
		{
			name:          "floating fallback and clock duration",
			fallback:      &Fallback{Zone: fixedZone("Fallback", "+0200"), Source: ZoneSourceCollection},
			prop:          freeBusyProp("20260101T120000/PT2H", ""),
			expectedStart: "2026-01-01T10:00:00Z",
			expectedEnd:   "2026-01-01T12:00:00Z",
			hours:         2,
		},
		{
			name:          "DATE nominal day",
			fallback:      &Fallback{Zone: zoneComponent("America/New_York"), Source: ZoneSourceCollection},
			prop:          freeBusyProp("20260308/P1D", ""),
			expectedStart: "2026-03-08T05:00:00Z",
			expectedEnd:   "2026-03-09T04:00:00Z",
			hours:         23,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			evaluator := mustEvaluator(t, test.object, test.fallback)
			if test.prop.Value == "20260308/P1D" {
				test.prop.Params.Set(ical.ParamValue, string(ical.ValueDate))
			}
			span, err := evaluator.Period(test.prop, test.prop.Value)
			if err != nil {
				t.Fatal(err)
			}
			requireInstant(t, span.Start, test.expectedStart)
			requireInstant(t, span.End, test.expectedEnd)
			if hours := int(span.End.Sub(span.Start) / time.Hour); hours != test.hours {
				t.Fatalf("period duration = %d hours, expected %d", hours, test.hours)
			}
		})
	}
}

func TestPeriodUnknownZoneAndInvalidValues(t *testing.T) {
	evaluator := mustEvaluator(t, nil, nil)
	if _, err := evaluator.Period(freeBusyProp("20260101T120000/PT1H", "Custom/Unknown"), "20260101T120000/PT1H"); StatusOf(err) != StatusUnknownZone {
		t.Fatalf("unknown zone status = %s, expected unknown-zone (error %v)", StatusOf(err), err)
	}
	for _, value := range []string{"", "20260101T120000", "20260101T120000Z/20260101T110000Z", "20260101T120000/20260101T130000Z", "20260101T120000/P0D"} {
		if _, err := evaluator.Period(freeBusyProp(value, ""), value); StatusOf(err) != StatusInvalidValue {
			t.Errorf("Period(%q) status = %s, expected invalid-value (error %v)", value, StatusOf(err), err)
		}
	}
}
