package sched

import (
	"testing"

	"github.com/emersion/go-ical"
)

func addTestCalendar(method, sequence, stamp, start, summary string) *ical.Calendar {
	cal := newCalendar(method)
	component := ical.NewComponent(ical.CompEvent)
	setProp(component, newProp(ical.PropUID, "u"))
	setProp(component, newProp(ical.PropSequence, sequence))
	setProp(component, newProp(ical.PropDateTimeStamp, stamp))
	setProp(component, newProp(ical.PropDateTimeStart, start))
	setProp(component, newProp(ical.PropSummary, summary))
	cal.Children = []*ical.Component{component}
	return cal
}

func TestMergeAdd(t *testing.T) {
	existing := addTestCalendar("", "7", "20260202T000000Z", "20260202T090000Z", "Master")
	setProp(existing.Children[0], newProp(ical.PropRecurrenceRule, "FREQ=WEEKLY;COUNT=3"))
	incoming := addTestCalendar("ADD", "8", "20260203T000000Z", "20260209T090000Z", "Added instance")
	merged, changed := mergeAdd(existing, incoming)
	if !changed {
		t.Fatal("ADD did not change the existing object")
	}
	components := schedulable(merged)
	if len(components) != 2 {
		t.Fatalf("components = %d, want master and override", len(components))
	}
	master := components[0]
	if getValue(master, ical.PropSummary) != "Master" || getValue(master, ical.PropRecurrenceRule) != "FREQ=WEEKLY;COUNT=3" {
		t.Fatalf("master properties were not preserved: %+v", master.Props)
	}
	if getValue(master, ical.PropSequence) != "8" || getValue(master, ical.PropDateTimeStamp) != "20260203T000000Z" {
		t.Fatalf("master revision = %q/%q", getValue(master, ical.PropSequence), getValue(master, ical.PropDateTimeStamp))
	}
	rdates := master.Props.Values(ical.PropRecurrenceDates)
	if len(rdates) != 1 || rdates[0].Value != "20260209T090000Z" {
		t.Fatalf("RDATE = %+v", rdates)
	}
	override := components[1]
	if ridKey(override) != "20260209T090000Z" || getValue(override, ical.PropSummary) != "Added instance" {
		t.Fatalf("override = %+v", override.Props)
	}
	if _, changed := mergeAdd(merged, incoming); changed {
		t.Fatal("repeated ADD was not idempotent")
	}
	stale := addTestCalendar("ADD", "6", "20260204T000000Z", "20260210T090000Z", "Stale instance")
	if _, changed := mergeAdd(existing, stale); changed {
		t.Fatal("stale ADD changed the existing object")
	}
}
