package icaltime

import (
	"testing"
	"time"

	"github.com/emersion/go-ical"
)

func testEvent(start *ical.Prop) *ical.Component {
	component := ical.NewComponent(ical.CompEvent)
	component.Props.SetText(ical.PropUID, "u")
	if start != nil {
		component.Props[ical.PropDateTimeStart] = []ical.Prop{*start}
	}
	return component
}

func testProperty(component *ical.Component, name, value string) {
	component.Props[name] = []ical.Prop{{Name: name, Value: value, Params: make(ical.Params)}}
}

func testTemporalProperty(component *ical.Component, name, value, tzid string) {
	prop := temporalProp(value, tzid)
	prop.Name = name
	component.Props[name] = []ical.Prop{*prop}
}

func testDateProperty(component *ical.Component, name, value string) {
	prop := dateProp(value)
	prop.Name = name
	component.Props[name] = []ical.Prop{*prop}
}

func requireResultStarts(t *testing.T, result Result, expected ...string) {
	t.Helper()
	if len(result.Instances) != len(expected) {
		t.Fatalf("got %d instances, expected %d: %+v (status %s, error %v)", len(result.Instances), len(expected), result.Instances, result.Status, result.Err)
	}
	for i, instance := range result.Instances {
		requireInstant(t, instance.Start, expected[i])
	}
}

func requireResultStatus(t *testing.T, result Result, status Status) {
	t.Helper()
	if result.Status != status || result.Complete() != (status == StatusResolved) {
		t.Fatalf("result status/complete = %s/%v, expected %s/%v (error %v)", result.Status, result.Complete(), status, status == StatusResolved, result.Err)
	}
	if status != StatusResolved && StatusOf(result.Err) != status {
		t.Fatalf("error status = %s, expected %s (error %v)", StatusOf(result.Err), status, result.Err)
	}
}

func utcWindow(start, end string) Window {
	parse := func(value string) time.Time {
		parsed, err := time.Parse(time.RFC3339, value)
		if err != nil {
			panic(err)
		}
		return parsed
	}
	return Window{Start: parse(start), End: parse(end)}
}
