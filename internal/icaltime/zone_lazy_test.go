package icaltime

import (
	"testing"
	"time"

	"github.com/emersion/go-ical"
)

// dailyZone builds a single-observance zone whose STANDARD observance starts
// at dtstart with an open-ended FREQ=DAILY rule. Each onset transitions from
// fromOffset to toOffset; the offset in effect after any onset is toOffset.
func dailyZone(t *testing.T, tzid, dtstart, fromOffset, toOffset string) *ical.Component {
	t.Helper()
	obs := testObservance(t, ical.CompTimezoneStandard, dtstart, fromOffset, toOffset)
	obs.Props[ical.PropRecurrenceRule] = []ical.Prop{{Name: ical.PropRecurrenceRule, Value: "FREQ=DAILY"}}
	zone := zoneComponent(tzid)
	zone.Children = []*ical.Component{obs}
	return zone
}

// TestLazyExtensionAnswersNearDTSTART explains the core WP10.4 behavior: an
// open-ended rule is extended only far enough to answer the requested
// instant. A daily rule from 2000 exceeds the per-zone onset cap when
// materialized in full, but a lookup near DTSTART needs only a small prefix
// and succeeds.
func TestLazyExtensionAnswersNearDTSTART(t *testing.T) {
	zone := dailyZone(t, "Custom/Daily", "20000101T000000", "+0100", "+0200")
	evaluator := mustEvaluator(t, calendarWithZones(zone), nil)
	// Ten years of daily onsets is roughly 3650, well under MaxZoneOnsets.
	instant, err := evaluator.DateTime(temporalProp("20100101T120000", "Custom/Daily"))
	if err != nil {
		t.Fatal(err)
	}
	requireInstant(t, instant, "2010-01-01T10:00:00Z")
}

// TestLazyExtensionCapHorizon verifies that a lookup beyond the per-zone
// onset cap fails with limit-exceeded while an earlier lookup on the same
// zone succeeds.
func TestLazyExtensionCapHorizon(t *testing.T) {
	zone := dailyZone(t, "Custom/Daily", "20000101T000000", "+0100", "+0200")
	evaluator := mustEvaluator(t, calendarWithZones(zone), nil)
	// Roughly 27 years of daily onsets fits under the 10000-onset cap;
	// 80 years does not.
	if _, err := evaluator.DateTime(temporalProp("20200101T120000", "Custom/Daily")); err != nil {
		t.Fatalf("near lookup failed: %v", err)
	}
	// The far lookup exhausts the cap. Use a fresh evaluator so the near
	// lookup's cache does not mask the horizon.
	farEvaluator := mustEvaluator(t, calendarWithZones(dailyZone(t, "Custom/Daily", "20000101T000000", "+0100", "+0200")), nil)
	if _, err := farEvaluator.DateTime(temporalProp("20800101T120000", "Custom/Daily")); StatusOf(err) != StatusLimitExceeded {
		t.Fatalf("far lookup status = %s, expected limit-exceeded (error %v)", StatusOf(err), err)
	}
}

// TestLazyCacheIsPrefixDeterministic verifies that request order does not
// change authoritative answers: looking up a later instant first and then an
// earlier one gives the same earlier answer as the reverse order.
func TestLazyCacheIsPrefixDeterministic(t *testing.T) {
	newZone := func() *ical.Component {
		daylight := testObservance(t, ical.CompTimezoneDaylight, "20000312T020000", "-0500", "-0400")
		daylight.Props[ical.PropRecurrenceRule] = []ical.Prop{{Name: ical.PropRecurrenceRule, Value: "FREQ=YEARLY;BYMONTH=3;BYDAY=2SU"}}
		standard := testObservance(t, ical.CompTimezoneStandard, "20001105T020000", "-0400", "-0500")
		standard.Props[ical.PropRecurrenceRule] = []ical.Prop{{Name: ical.PropRecurrenceRule, Value: "FREQ=YEARLY;BYMONTH=11;BYDAY=1SU"}}
		zone := zoneComponent("Custom/DST")
		zone.Children = []*ical.Component{daylight, standard}
		return zone
	}
	walls := []string{"20260315T120000", "20260115T120000", "20260715T120000", "20260115T120000", "20260315T120000"}
	want := []string{
		"2026-03-15T16:00:00Z",
		"2026-01-15T17:00:00Z",
		"2026-07-15T16:00:00Z",
		"2026-01-15T17:00:00Z",
		"2026-03-15T16:00:00Z",
	}
	// Forward order: later lookups extend the cache; earlier lookups reuse it.
	evaluator := mustEvaluator(t, calendarWithZones(newZone()), nil)
	for i, wall := range walls {
		instant, err := evaluator.DateTime(temporalProp(wall, "Custom/DST"))
		if err != nil {
			t.Fatalf("lookup %d (%s): %v", i, wall, err)
		}
		requireInstant(t, instant, want[i])
	}
	// Reverse order on a fresh evaluator must give identical answers.
	reverseEvaluator := mustEvaluator(t, calendarWithZones(newZone()), nil)
	for i := len(walls) - 1; i >= 0; i-- {
		instant, err := reverseEvaluator.DateTime(temporalProp(walls[i], "Custom/DST"))
		if err != nil {
			t.Fatalf("reverse lookup %d (%s): %v", i, walls[i], err)
		}
		requireInstant(t, instant, want[i])
	}
}

// TestLazyCapExhaustionIsSticky verifies that once a zone exceeds its onset
// budget, it remains incomplete: even a lookup that would have succeeded
// before exhaustion now fails, rather than producing order-dependent answers.
func TestLazyCapExhaustionIsSticky(t *testing.T) {
	evaluator := mustEvaluator(t, calendarWithZones(dailyZone(t, "Custom/Daily", "20000101T000000", "+0100", "+0200")), nil)
	if _, err := evaluator.DateTime(temporalProp("20800101T120000", "Custom/Daily")); StatusOf(err) != StatusLimitExceeded {
		t.Fatalf("far lookup status = %s, expected limit-exceeded (error %v)", StatusOf(err), err)
	}
	// A near lookup that succeeds on a fresh evaluator must now fail too.
	if _, err := evaluator.DateTime(temporalProp("20100101T120000", "Custom/Daily")); StatusOf(err) != StatusLimitExceeded {
		t.Fatalf("post-exhaustion near lookup status = %s, expected sticky limit-exceeded (error %v)", StatusOf(err), err)
	}
}

// TestLazyConflictIsSticky verifies that a conflicting-onset error poisons
// the zone for all subsequent lookups.
func TestLazyConflictIsSticky(t *testing.T) {
	newZone := func() *ical.Component {
		obsA := testObservance(t, ical.CompTimezoneStandard, "20200101T000000", "+0100", "+0100")
		obsB := testObservance(t, ical.CompTimezoneStandard, "20200101T000000", "+0100", "+0200")
		zone := zoneComponent("Custom/Conflict")
		zone.Children = []*ical.Component{obsA, obsB}
		return zone
	}
	evaluator := mustEvaluator(t, calendarWithZones(newZone()), nil)
	if _, err := evaluator.DateTime(temporalProp("20260101T120000", "Custom/Conflict")); StatusOf(err) != StatusInvalidValue {
		t.Fatalf("status = %s, expected invalid-value (error %v)", StatusOf(err), err)
	}
	if _, err := evaluator.DateTime(temporalProp("20210101T120000", "Custom/Conflict")); StatusOf(err) != StatusInvalidValue {
		t.Fatalf("post-conflict status = %s, expected sticky invalid-value (error %v)", StatusOf(err), err)
	}
}

// TestLazyFiniteRuleExhausts verifies that a finite rule is marked exhausted
// once all onsets are generated, and lookups past its end still resolve
// using the final onset's offset.
func TestLazyFiniteRuleExhausts(t *testing.T) {
	obs := testObservance(t, ical.CompTimezoneStandard, "20000101T000000", "+0100", "+0200")
	obs.Props[ical.PropRecurrenceRule] = []ical.Prop{{Name: ical.PropRecurrenceRule, Value: "FREQ=DAILY;COUNT=5"}}
	zone := zoneComponent("Custom/Finite")
	zone.Children = []*ical.Component{obs}
	ez, err := parseEmbeddedZone(zone, "Custom/Finite")
	if err != nil {
		t.Fatal(err)
	}
	// Generate well past the final onset; the rule exhausts after 5 onsets.
	far := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := ez.ensureUntil(far); err != nil {
		t.Fatal(err)
	}
	if !ez.exhausted {
		t.Fatal("zone not marked exhausted after finite rule completed")
	}
	if len(ez.cache) != 5 {
		t.Fatalf("cache has %d onsets, expected 5", len(ez.cache))
	}
	// The offset after the final onset remains in effect.
	offset, err := ez.OffsetAt(far)
	if err != nil {
		t.Fatal(err)
	}
	if offset != 2*3600 {
		t.Fatalf("offset = %d, expected %d", offset, 2*3600)
	}
	// Further lookups perform no work and keep answering.
	if err := ez.ensureUntil(far.Add(24 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	if len(ez.cache) != 5 {
		t.Fatalf("cache grew to %d onsets after exhaustion", len(ez.cache))
	}
}

// TestLazyEvaluatorWorkCapSharedAcrossZones verifies the per-evaluator
// iterator-work budget: RRULE iterator steps across all embedded zones of
// one evaluator share a single capped counter.
func TestLazyEvaluatorWorkCapSharedAcrossZones(t *testing.T) {
	calendar := ical.NewCalendar()
	for _, tzid := range []string{"Custom/Z1", "Custom/Z2"} {
		calendar.Children = append(calendar.Children, dailyZone(t, tzid, "20000101T000000", "+0100", "+0200"))
	}
	evaluator := mustEvaluator(t, calendar, nil)
	for _, tzid := range []string{"Custom/Z1", "Custom/Z2"} {
		definition := evaluator.zones[tzid]
		if definition == nil || definition.embedded == nil {
			t.Fatalf("zone %s not embedded", tzid)
		}
		if definition.embedded.evalWork != &evaluator.zoneWork {
			t.Fatalf("zone %s not wired to the evaluator work counter", tzid)
		}
	}
	// Simulate prior iterator work consuming the shared budget. The next
	// RRULE pull on any zone exceeds the cap and poisons that zone.
	evaluator.zoneWork = MaxZoneWorkPerEvaluator
	if _, err := evaluator.DateTime(temporalProp("20100101T120000", "Custom/Z1")); StatusOf(err) != StatusLimitExceeded {
		t.Fatalf("status = %s, expected limit-exceeded (error %v)", StatusOf(err), err)
	}
	if _, err := evaluator.DateTime(temporalProp("20100101T120000", "Custom/Z2")); StatusOf(err) != StatusLimitExceeded {
		t.Fatalf("status = %s, expected limit-exceeded (error %v)", StatusOf(err), err)
	}
}

// TestLazyIteratorCapSparesFiniteZones verifies that exhausting the
// iterator-work budget does not affect zones whose onsets come only from
// DTSTART and RDATE (no RRULE iterator pulls).
func TestLazyIteratorCapSparesFiniteZones(t *testing.T) {
	finite := zoneComponent("Custom/Finite")
	finite.Children = []*ical.Component{testObservance(t, ical.CompTimezoneStandard, "20000101T000000", "+0100", "+0200")}
	calendar := calendarWithZones(dailyZone(t, "Custom/Daily", "20000101T000000", "+0100", "+0200"), finite)
	evaluator := mustEvaluator(t, calendar, nil)
	evaluator.zoneWork = MaxZoneWorkPerEvaluator
	// The RRULE-backed zone fails...
	if _, err := evaluator.DateTime(temporalProp("20100101T120000", "Custom/Daily")); StatusOf(err) != StatusLimitExceeded {
		t.Fatalf("status = %s, expected limit-exceeded (error %v)", StatusOf(err), err)
	}
	// ...but the finite zone still resolves: it performs no iterator work.
	instant, err := evaluator.DateTime(temporalProp("20100101T120000", "Custom/Finite"))
	if err != nil {
		t.Fatal(err)
	}
	requireInstant(t, instant, "2010-01-01T10:00:00Z")
}

// TestLazyFoldAndGapNearFirstOnset verifies fold/gap wall policies at the
// coverage boundary: the first onset's pre-transition offset must not be
// used before coverage begins, and gap resolution still applies the
// pre-transition offset for wall times after coverage starts.
func TestLazyFoldAndGapNearFirstOnset(t *testing.T) {
	// Single spring-forward transition: 2000-03-12 02:00 local, -0500 ->
	// -0400. Onset UTC = 02:00 - (-05:00) = 07:00 UTC. Before 07:00 UTC the
	// zone has no coverage; after it the offset is -0400.
	obs := testObservance(t, ical.CompTimezoneDaylight, "20000312T020000", "-0500", "-0400")
	zone := zoneComponent("Custom/Spring")
	zone.Children = []*ical.Component{obs}
	evaluator := mustEvaluator(t, calendarWithZones(zone), nil)

	// After coverage starts, a normal wall time resolves with -0400.
	instant, err := evaluator.DateTime(temporalProp("20000312T120000", "Custom/Spring"))
	if err != nil {
		t.Fatal(err)
	}
	requireInstant(t, instant, "2000-03-12T16:00:00Z")

	// A wall time whose candidate instants all precede the first onset is
	// outside coverage.
	if _, err := evaluator.DateTime(temporalProp("20000301T120000", "Custom/Spring")); StatusOf(err) != StatusZoneCoverage {
		t.Fatalf("pre-coverage status = %s, expected zone-coverage (error %v)", StatusOf(err), err)
	}

	// The gap 02:00-03:00 local does not exist. With the pre-transition
	// policy the wall time resolves using the offset from before the
	// transition: 02:30 at -0500 = 07:30 UTC.
	instant, err = evaluator.DateTime(temporalProp("20000312T023000", "Custom/Spring"))
	if err != nil {
		t.Fatal(err)
	}
	requireInstant(t, instant, "2000-03-12T07:30:00Z")
}

// TestLazyOpenEndedBeyond2038 verifies that open-ended YEARLY rules answer
// far-future lookups by extending the cache lazily rather than materializing
// every onset up front.
func TestLazyOpenEndedBeyond2038(t *testing.T) {
	daylight := testObservance(t, ical.CompTimezoneDaylight, "20000312T020000", "-0500", "-0400")
	daylight.Props[ical.PropRecurrenceRule] = []ical.Prop{{Name: ical.PropRecurrenceRule, Value: "FREQ=YEARLY;BYMONTH=3;BYDAY=2SU"}}
	standard := testObservance(t, ical.CompTimezoneStandard, "20001105T020000", "-0400", "-0500")
	standard.Props[ical.PropRecurrenceRule] = []ical.Prop{{Name: ical.PropRecurrenceRule, Value: "FREQ=YEARLY;BYMONTH=11;BYDAY=1SU"}}
	zone := zoneComponent("Custom/OpenEnded")
	zone.Children = []*ical.Component{daylight, standard}
	evaluator := mustEvaluator(t, calendarWithZones(zone), nil)
	for _, test := range []struct {
		wall     string
		expected string
	}{
		{"20400101T120000", "2040-01-01T17:00:00Z"},
		{"20400701T120000", "2040-07-01T16:00:00Z"},
		{"21000101T120000", "2100-01-01T17:00:00Z"},
		{"21000701T120000", "2100-07-01T16:00:00Z"},
	} {
		instant, err := evaluator.DateTime(temporalProp(test.wall, "Custom/OpenEnded"))
		if err != nil {
			t.Fatalf("lookup %s: %v", test.wall, err)
		}
		requireInstant(t, instant, test.expected)
	}
}

// TestLazyRDATEOnlyZoneExhaustsImmediately verifies that a zone with only
// finite RDATE onsets (no RRULE) exhausts after its first extension and
// answers lookups across its whole history.
func TestLazyRDATEOnlyZoneExhaustsImmediately(t *testing.T) {
	obs := testObservance(t, ical.CompTimezoneStandard, "20000101T000000", "+0200", "+0100")
	obs.Props[ical.PropRecurrenceDates] = []ical.Prop{{Name: ical.PropRecurrenceDates, Value: "20150101T000000"}}
	daylight := testObservance(t, ical.CompTimezoneDaylight, "20100101T000000", "+0100", "+0200")
	zone := zoneComponent("Custom/History")
	zone.Children = []*ical.Component{obs, daylight}
	ez, err := parseEmbeddedZone(zone, "Custom/History")
	if err != nil {
		t.Fatal(err)
	}
	if err := ez.ensureUntil(time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if !ez.exhausted {
		t.Fatal("RDATE-only zone not exhausted after full extension")
	}
	// Three distinct onsets: standard DTSTART (2000), daylight DTSTART
	// (2010), standard RDATE (2015).
	if len(ez.cache) != 3 {
		t.Fatalf("cache has %d onsets, expected 3", len(ez.cache))
	}
	// Onset UTC instants: standard DTSTART 1999-12-31T22:00Z (to +0100),
	// daylight DTSTART 2009-12-31T23:00Z (to +0200), standard RDATE
	// 2014-12-31T22:00Z (to +0100).
	for _, test := range []struct {
		instant  time.Time
		expected int
	}{
		{time.Date(2008, 1, 1, 12, 0, 0, 0, time.UTC), 1 * 3600},
		{time.Date(2012, 1, 1, 12, 0, 0, 0, time.UTC), 2 * 3600},
		{time.Date(2016, 1, 1, 12, 0, 0, 0, time.UTC), 1 * 3600},
	} {
		offset, err := ez.OffsetAt(test.instant)
		if err != nil {
			t.Fatal(err)
		}
		if offset != test.expected {
			t.Fatalf("OffsetAt(%s) = %d, expected %d", test.instant.Format(time.RFC3339), offset, test.expected)
		}
	}
}

// TestLazySecondResolutionOffsets verifies second-resolution UTC offsets
// survive the lazy engine.
func TestLazySecondResolutionOffsets(t *testing.T) {
	obs := testObservance(t, ical.CompTimezoneStandard, "19000101T000000", "+053045", "+053046")
	zone := zoneComponent("Custom/Seconds")
	zone.Children = []*ical.Component{obs}
	evaluator := mustEvaluator(t, calendarWithZones(zone), nil)
	instant, err := evaluator.DateTime(temporalProp("20260101T120000", "Custom/Seconds"))
	if err != nil {
		t.Fatal(err)
	}
	requireInstant(t, instant, "2026-01-01T06:29:14Z")
}
