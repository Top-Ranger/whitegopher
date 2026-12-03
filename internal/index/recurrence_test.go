package index

import (
	"bytes"
	"testing"
	"time"

	"github.com/emersion/go-ical"
)

func rruleSet(t *testing.T, rrule string) *ical.Component {
	t.Helper()
	cal, err := ical.NewDecoder(bytes.NewReader(ev("RRULE:" + rrule + "\r\n"))).Decode()
	if err != nil {
		t.Fatal(err)
	}
	return cal.Children[0] // VEVENT
}

func TestBetweenCapped(t *testing.T) {
	start := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	c := rruleSet(t, "FREQ=DAILY;COUNT=5")
	set, err := c.RecurrenceSet(time.UTC)
	if err != nil || set == nil {
		t.Fatal("no recurrence set")
	}
	// Window covers all five instances: complete.
	got, ok := BetweenCapped(set.Iterator(), start, start.AddDate(0, 0, 10), true, MaxRecurrenceInstances)
	if !ok || len(got) != 5 {
		t.Fatalf("complete: ok=%v n=%d, want 5", ok, len(got))
	}
	// Tiny cap: not complete.
	got, ok = BetweenCapped(set.Iterator(), start, start.AddDate(0, 0, 10), true, 3)
	if ok || len(got) != 3 {
		t.Fatalf("capped: ok=%v n=%d, want ok=false n=3", ok, len(got))
	}
	// A SECONDLY rule over a century with the default cap must terminate quickly.
	c = rruleSet(t, "FREQ=SECONDLY;UNTIL=21260301T100000Z")
	set, err = c.RecurrenceSet(time.UTC)
	if err != nil || set == nil {
		t.Fatal("no recurrence set")
	}
	got, ok = BetweenCapped(set.Iterator(), start, start.AddDate(100, 0, 0), true, MaxRecurrenceInstances)
	if ok || len(got) != MaxRecurrenceInstances {
		t.Fatalf("secondly: ok=%v n=%d, want ok=false n=%d", ok, len(got), MaxRecurrenceInstances)
	}
}

func TestAfterCapped(t *testing.T) {
	start := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	c := rruleSet(t, "FREQ=DAILY;COUNT=5")
	set, err := c.RecurrenceSet(time.UTC)
	if err != nil || set == nil {
		t.Fatal("no recurrence set")
	}
	got, ok := AfterCapped(set.Iterator(), start.AddDate(0, 0, 2), true, MaxRecurrenceInstances)
	if !ok || !got.Equal(start.AddDate(0, 0, 2)) {
		t.Fatalf("after: ok=%v t=%v", ok, got)
	}
	// Exhausted rule: zero time, but complete.
	got, ok = AfterCapped(set.Iterator(), start.AddDate(0, 0, 30), true, MaxRecurrenceInstances)
	if !ok || !got.IsZero() {
		t.Fatalf("exhausted: ok=%v t=%v, want ok=true zero", ok, got)
	}
	// Cap hit: not ok.
	c = rruleSet(t, "FREQ=SECONDLY;UNTIL=21260301T100000Z")
	set, err = c.RecurrenceSet(time.UTC)
	if err != nil || set == nil {
		t.Fatal("no recurrence set")
	}
	_, ok = AfterCapped(set.Iterator(), start.AddDate(100, 0, 0), true, MaxRecurrenceInstances)
	if ok {
		t.Fatal("secondly after far-future dt: want ok=false")
	}
}
