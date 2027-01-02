package icaltime

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/emersion/go-ical"
)

// tzurlCountingServer returns an httptest server that counts every request and
// would serve a conflicting timezone definition if it were ever contacted. Any
// dereference of TZURL increments the counter and is caught by the tests.
func tzurlCountingServer(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		// A conflicting definition: had the client fetched this, it would
		// override the embedded rules with a bogus offset.
		w.Header().Set("Content-Type", "text/calendar")
		_, _ = w.Write([]byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VTIMEZONE\r\nTZID:Custom/TZURL\r\nBEGIN:STANDARD\r\nDTSTART:19700101T000000\r\nTZOFFSETFROM:+1200\r\nTZOFFSETTO:+1200\r\nEND:STANDARD\r\nEND:VTIMEZONE\r\nEND:VCALENDAR\r\n"))
	}))
	t.Cleanup(server.Close)
	return server, &requests
}

// TestTZURLNotDereferencedAcrossEvaluations proves WP10.6 §5.5: TZURL is
// preserved as data but never dereferenced during any evaluation operation.
// A loopback-sensitive URL stands in for a remote definition; every operation
// must complete with zero requests and must use the embedded rules rather than
// anything the URL could serve.
func TestTZURLNotDereferencedAcrossEvaluations(t *testing.T) {
	server, requests := tzurlCountingServer(t)

	// Embedded US-style DST zone carrying a TZURL. July offset is -0400.
	zone := recommendationDSTZone("Custom/TZURL")
	zone.Props.SetText(ical.PropTimezoneURL, server.URL)
	master := testEvent(temporalProp("20260307T090000", "Custom/TZURL"))
	testTemporalProperty(master, ical.PropDateTimeEnd, "20260307T100000", "Custom/TZURL")
	testProperty(master, ical.PropRecurrenceRule, "FREQ=DAILY;COUNT=3")
	object := calendarWithZones(zone, master)

	evaluator := mustEvaluator(t, object, nil)

	// DateTime resolution.
	instant, err := evaluator.DateTime(temporalProp("20260701T120000", "Custom/TZURL"))
	if err != nil {
		t.Fatal(err)
	}
	requireInstant(t, instant, "2026-07-01T16:00:00Z") // embedded -0400, not the URL's +1200

	// Recurrence expansion across the spring transition.
	var event *ical.Component
	for _, child := range object.Children {
		if child.Name == ical.CompEvent {
			event = child
		}
	}
	result := evaluator.Occurrences(event, Window{})
	if !result.Complete() {
		t.Fatalf("occurrences incomplete: %s", result.Status)
	}
	if len(result.Instances) != 3 {
		t.Fatalf("instances = %d, want 3", len(result.Instances))
	}
	// 03-07 standard -0500 -> 14:00 UTC; 03-08/09 daylight -0400 -> 13:00 UTC.
	requireInstant(t, result.Instances[0].Start, "2026-03-07T14:00:00Z")
	requireInstant(t, result.Instances[1].Start, "2026-03-08T13:00:00Z")

	// FREEBUSY period resolution.
	fbProp := temporalProp("", "Custom/TZURL")
	period, err := evaluator.Period(fbProp, "20260701T120000/20260701T130000")
	if err != nil {
		t.Fatal(err)
	}
	requireInstant(t, period.Start, "2026-07-01T16:00:00Z")

	// Direct wall-time resolution.
	wall, err := ParseWallTime(temporalProp("20260115T120000", "Custom/TZURL"))
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := evaluator.ResolveWallTime(wall)
	if err != nil {
		t.Fatal(err)
	}
	requireInstant(t, resolved.Instant, "2026-01-15T17:00:00Z") // winter -0500

	// TZURL is preserved as data on the component.
	if got := zone.Props.Get(ical.PropTimezoneURL).Value; got != server.URL {
		t.Fatalf("TZURL = %q, expected %q", got, server.URL)
	}

	// No operation performed a network request.
	if got := requests.Load(); got != 0 {
		t.Fatalf("TZURL received %d requests across evaluations, expected none", got)
	}
}

// TestExchangeEmbeddedZonePrecedesCLDRAlias proves WP10.6 §5.6: an
// Exchange-style Windows TZID whose embedded observances diverge from the CLDR
// default mapping is evaluated from its embedded rules, while a bare Windows
// TZID keeps the documented CLDR territory="001" approximation.
func TestExchangeEmbeddedZonePrecedesCLDRAlias(t *testing.T) {
	const tzid = "Eastern Standard Time" // CLDR default maps to America/New_York

	// Sanity: the vendored CLDR default for this Windows name is New York.
	if target, ok := windowsZoneDefault(tzid); !ok || target != "America/New_York" {
		t.Fatalf("windowsZoneDefault(%q) = %q, %v; want America/New_York, true", tzid, target, ok)
	}

	// Embedded definition deliberately diverges from the CLDR alias: a fixed
	// +0900 observance instead of New York's -0500/-0400 rules. This mirrors an
	// Exchange payload whose embedded rules reflect a different territory or
	// historical period than the default mapping.
	diverging := recommendationZone(tzid,
		recommendationObservance(ical.CompTimezoneStandard, "20200101T000000", "+0900", "+0900"),
	)
	evaluator := mustEvaluator(t, calendarWithZones(diverging), nil)
	instant, err := evaluator.DateTime(temporalProp("20260701T120000", tzid))
	if err != nil {
		t.Fatal(err)
	}
	// Embedded +0900: 12:00 local = 03:00 UTC. The CLDR alias (New York, July
	// -0400) would give 16:00 UTC.
	requireInstant(t, instant, "2026-07-01T03:00:00Z")

	// A bare Windows TZID with no embedded definition keeps the documented CLDR
	// default approximation (America/New_York): 12:00 July local = 16:00 UTC.
	bareEvaluator := mustEvaluator(t, calendarWithZones(), nil)
	bareInstant, err := bareEvaluator.DateTime(temporalProp("20260701T120000", tzid))
	if err != nil {
		t.Fatal(err)
	}
	requireInstant(t, bareInstant, "2026-07-01T16:00:00Z")

	// The two must differ, proving the embedded definition (not the alias)
	// drove the first result.
	if instant.Equal(bareInstant) {
		t.Fatal("embedded and bare-alias resolutions unexpectedly agree")
	}
}

// TestExchangeEmbeddedHistoricalRulesDiverseFromAlias proves that embedded
// Exchange observances carrying territory-specific historical rules are
// evaluated directly, including a historical offset change that the CLDR
// default alias does not reproduce.
func TestExchangeEmbeddedHistoricalRulesDiverseFromAlias(t *testing.T) {
	const tzid = "GMT Standard Time" // CLDR default maps to Europe/London
	if target, ok := windowsZoneDefault(tzid); !ok || target != "Europe/London" {
		t.Fatalf("windowsZoneDefault(%q) = %q, %v; want Europe/London, true", tzid, target, ok)
	}

	// Embedded rules: a historical standard offset of +0530 before 2010, then a
	// switch to +0000. Europe/London would be +0000/+0100 (GMT/BST) instead.
	historical := recommendationZone(tzid,
		recommendationObservance(ical.CompTimezoneStandard, "19700101T000000", "+0530", "+0530"),
		recommendationObservance(ical.CompTimezoneStandard, "20100101T000000", "+0530", "+0000"),
	)
	evaluator := mustEvaluator(t, calendarWithZones(historical), nil)
	for _, test := range []struct {
		wall     string
		expected string
	}{
		// Before the 2010 transition the embedded +0530 applies.
		{"20080101T120000", "2008-01-01T06:30:00Z"},
		// After it the embedded +0000 applies.
		{"20120101T120000", "2012-01-01T12:00:00Z"},
	} {
		instant, err := evaluator.DateTime(temporalProp(test.wall, tzid))
		if err != nil {
			t.Fatalf("lookup %s: %v", test.wall, err)
		}
		requireInstant(t, instant, test.expected)
	}
}

// TestTZURLOnFallbackZoneNotDereferenced proves that a query/collection
// fallback zone carrying a TZURL is likewise never dereferenced when it
// resolves floating or DATE values.
func TestTZURLOnFallbackZoneNotDereferenced(t *testing.T) {
	server, requests := tzurlCountingServer(t)
	zone := recommendationDSTZone("Custom/Fallback")
	zone.Props.SetText(ical.PropTimezoneURL, server.URL)
	fallback := &Fallback{Zone: zone, Source: ZoneSourceCollection}
	evaluator := mustEvaluator(t, nil, fallback)

	// Floating value resolves through the fallback's embedded rules (July
	// -0400): 12:00 floating = 16:00 UTC.
	instant, err := evaluator.DateTime(temporalProp("20260701T120000", ""))
	if err != nil {
		t.Fatal(err)
	}
	requireInstant(t, instant, "2026-07-01T16:00:00Z")

	// DATE value resolves through the same fallback.
	span, err := evaluator.DateSpan(dateProp("20260701"), nil)
	if err != nil {
		t.Fatal(err)
	}
	requireInstant(t, span.Start, "2026-07-01T04:00:00Z")

	if got := requests.Load(); got != 0 {
		t.Fatalf("fallback TZURL received %d requests, expected none", got)
	}
}
