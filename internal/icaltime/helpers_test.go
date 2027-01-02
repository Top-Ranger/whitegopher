package icaltime

import (
	"testing"
	"time"

	"github.com/emersion/go-ical"
)

func temporalProp(value, tzid string) *ical.Prop {
	prop := ical.NewProp(ical.PropDateTimeStart)
	prop.Value = value
	if tzid != "" {
		prop.Params.Set(ical.ParamTimezoneID, tzid)
	}
	return prop
}

func dateProp(value string) *ical.Prop {
	prop := temporalProp(value, "")
	prop.SetValueType(ical.ValueDate)
	return prop
}

func zoneComponent(tzid string) *ical.Component {
	zone := ical.NewComponent(ical.CompTimezone)
	zone.Props.SetText(ical.PropTimezoneID, tzid)
	return zone
}

func fixedZone(tzid, offset string) *ical.Component {
	zone := zoneComponent(tzid)
	observance := ical.NewComponent(ical.CompTimezoneStandard)
	observance.Props[ical.PropDateTimeStart] = []ical.Prop{{Name: ical.PropDateTimeStart, Value: "19700101T000000"}}
	observance.Props[ical.PropTimezoneOffsetFrom] = []ical.Prop{{Name: ical.PropTimezoneOffsetFrom, Value: offset}}
	observance.Props[ical.PropTimezoneOffsetTo] = []ical.Prop{{Name: ical.PropTimezoneOffsetTo, Value: offset}}
	zone.Children = []*ical.Component{observance}
	return zone
}

func calendarWithZones(zones ...*ical.Component) *ical.Calendar {
	calendar := ical.NewCalendar()
	calendar.Children = append(calendar.Children, zones...)
	return calendar
}

func mustEvaluator(t *testing.T, object *ical.Calendar, fallback *Fallback) *Evaluator {
	t.Helper()
	evaluator, err := NewEvaluator(object, fallback)
	if err != nil {
		t.Fatal(err)
	}
	return evaluator
}

func requireInstant(t *testing.T, actual time.Time, expected string) {
	t.Helper()
	want, err := time.Parse(time.RFC3339, expected)
	if err != nil {
		t.Fatal(err)
	}
	if !actual.UTC().Equal(want) {
		t.Fatalf("instant is %s, expected %s", actual.UTC().Format(time.RFC3339), expected)
	}
}
