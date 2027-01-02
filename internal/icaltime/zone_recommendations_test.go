package icaltime

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/emersion/go-ical"
)

func recommendationObservance(name, start, from, to string) *ical.Component {
	observance := ical.NewComponent(name)
	testProperty(observance, ical.PropDateTimeStart, start)
	testProperty(observance, ical.PropTimezoneOffsetFrom, from)
	testProperty(observance, ical.PropTimezoneOffsetTo, to)
	return observance
}

func recommendationZone(tzid string, observances ...*ical.Component) *ical.Component {
	zone := zoneComponent(tzid)
	zone.Children = observances
	return zone
}

func recommendationResolveError(object *ical.Calendar, prop *ical.Prop) error {
	evaluator, err := NewEvaluator(object, nil)
	if err != nil {
		return err
	}
	_, err = evaluator.DateTime(prop)
	return err
}

func recommendationDSTZone(tzid string) *ical.Component {
	daylight := recommendationObservance(ical.CompTimezoneDaylight, "20000312T020000", "-0500", "-0400")
	testProperty(daylight, ical.PropRecurrenceRule, "FREQ=YEARLY;BYMONTH=3;BYDAY=2SU")
	standard := recommendationObservance(ical.CompTimezoneStandard, "20001105T020000", "-0400", "-0500")
	testProperty(standard, ical.PropRecurrenceRule, "FREQ=YEARLY;BYMONTH=11;BYDAY=1SU")
	return recommendationZone(tzid, daylight, standard)
}

func TestRecommendation1EmbeddedDefinitionPrecedesNamedZones(t *testing.T) {
	for _, tzid := range []string{"America/New_York", "Eastern Standard Time"} {
		t.Run(tzid, func(t *testing.T) {
			zone := recommendationZone(tzid,
				recommendationObservance(ical.CompTimezoneStandard, "20260101T000000", "+0900", "+0900"),
				recommendationObservance(ical.CompTimezoneDaylight, "20260401T000000", "+0900", "+1000"),
			)
			evaluator := mustEvaluator(t, calendarWithZones(zone), nil)
			instant, err := evaluator.DateTime(temporalProp("20260701T120000", tzid))
			if err != nil {
				t.Fatal(err)
			}
			requireInstant(t, instant, "2026-07-01T02:00:00Z")
		})
	}
}

func TestRecommendation2UnsupportedEmbeddedZoneNeverFallsBackToNamedLocation(t *testing.T) {
	const tzid = "America/New_York"
	t.Run("pre-first coverage", func(t *testing.T) {
		zone := recommendationZone(tzid,
			recommendationObservance(ical.CompTimezoneStandard, "20300101T000000", "+0900", "+1000"),
		)
		err := recommendationResolveError(calendarWithZones(zone), temporalProp("20260101T120000", tzid))
		if status := StatusOf(err); status != Status("zone-coverage") {
			t.Fatalf("status = %s, expected zone-coverage (error %v)", status, err)
		}
	})
	t.Run("work cap", func(t *testing.T) {
		observance := recommendationObservance(ical.CompTimezoneStandard, "20000101T000000", "+0100", "+0200")
		testProperty(observance, ical.PropRecurrenceRule, "FREQ=SECONDLY")
		err := recommendationResolveError(calendarWithZones(recommendationZone(tzid, observance)), temporalProp("20260101T120000", tzid))
		if status := StatusOf(err); status != StatusLimitExceeded {
			t.Fatalf("status = %s, expected %s (error %v)", status, StatusLimitExceeded, err)
		}
	})
	t.Run("conflicting onsets", func(t *testing.T) {
		zone := recommendationZone(tzid,
			recommendationObservance(ical.CompTimezoneStandard, "20200101T000000", "+0100", "+0100"),
			recommendationObservance(ical.CompTimezoneStandard, "20200101T000000", "+0100", "+0200"),
		)
		err := recommendationResolveError(calendarWithZones(zone), temporalProp("20260101T120000", tzid))
		if status := StatusOf(err); status != StatusInvalidValue {
			t.Fatalf("status = %s, expected %s (error %v)", status, StatusInvalidValue, err)
		}
	})
}

func TestRecommendation3EmbeddedZonesAreEvaluatorScoped(t *testing.T) {
	const tzid = "Custom/Shared"
	zoneA := recommendationZone(tzid,
		recommendationObservance(ical.CompTimezoneStandard, "20200101T000000", "+0100", "+0200"),
	)
	zoneB := recommendationZone(tzid,
		recommendationObservance(ical.CompTimezoneStandard, "20200101T000000", "+0300", "+0400"),
	)
	evaluatorA := mustEvaluator(t, calendarWithZones(zoneA), nil)
	evaluatorB := mustEvaluator(t, calendarWithZones(zoneB), nil)
	for _, test := range []struct {
		name      string
		evaluator *Evaluator
		expected  string
	}{
		{"first A", evaluatorA, "2026-01-01T10:00:00Z"},
		{"B", evaluatorB, "2026-01-01T08:00:00Z"},
		{"second A", evaluatorA, "2026-01-01T10:00:00Z"},
	} {
		t.Run(test.name, func(t *testing.T) {
			instant, err := test.evaluator.DateTime(temporalProp("20260101T120000", tzid))
			if err != nil {
				t.Fatal(err)
			}
			requireInstant(t, instant, test.expected)
		})
	}
}

func TestRecommendation4NaiveRecurrenceAndTransitionWallPolicies(t *testing.T) {
	t.Run("naive local recurrence", func(t *testing.T) {
		const tzid = "Custom/DST"
		master := testEvent(temporalProp("20260307T090000", tzid))
		testProperty(master, ical.PropRecurrenceRule, "FREQ=DAILY;COUNT=4")
		evaluator := mustEvaluator(t, calendarWithZones(recommendationDSTZone(tzid), master), nil)
		result := evaluator.Occurrences(master, Window{})
		requireResultStatus(t, result, StatusResolved)
		requireResultStarts(t, result,
			"2026-03-07T14:00:00Z",
			"2026-03-08T13:00:00Z",
			"2026-03-09T13:00:00Z",
			"2026-03-10T13:00:00Z",
		)
	})
	t.Run("fold uses earliest instant", func(t *testing.T) {
		const tzid = "Custom/DST"
		evaluator := mustEvaluator(t, calendarWithZones(recommendationDSTZone(tzid)), nil)
		instant, err := evaluator.DateTime(temporalProp("20261101T013000", tzid))
		if err != nil {
			t.Fatal(err)
		}
		requireInstant(t, instant, "2026-11-01T05:30:00Z")
	})
	t.Run("gap uses pre-transition offset", func(t *testing.T) {
		const tzid = "Custom/DST"
		evaluator := mustEvaluator(t, calendarWithZones(recommendationDSTZone(tzid)), nil)
		instant, err := evaluator.DateTime(temporalProp("20260308T023000", tzid))
		if err != nil {
			t.Fatal(err)
		}
		requireInstant(t, instant, "2026-03-08T07:30:00Z")
	})
	t.Run("historical RDATE", func(t *testing.T) {
		const tzid = "Custom/History"
		standard := recommendationObservance(ical.CompTimezoneStandard, "20000101T000000", "+0200", "+0100")
		testProperty(standard, ical.PropRecurrenceDates, "20150101T000000")
		daylight := recommendationObservance(ical.CompTimezoneDaylight, "20100101T000000", "+0100", "+0200")
		evaluator := mustEvaluator(t, calendarWithZones(recommendationZone(tzid, standard, daylight)), nil)
		for _, test := range []struct {
			wall     string
			expected string
		}{
			{"20080101T120000", "2008-01-01T11:00:00Z"},
			{"20120101T120000", "2012-01-01T10:00:00Z"},
			{"20160101T120000", "2016-01-01T11:00:00Z"},
		} {
			instant, err := evaluator.DateTime(temporalProp(test.wall, tzid))
			if err != nil {
				t.Fatal(err)
			}
			requireInstant(t, instant, test.expected)
		}
	})
	t.Run("open ended rules beyond 2038", func(t *testing.T) {
		const tzid = "Custom/OpenEnded"
		evaluator := mustEvaluator(t, calendarWithZones(recommendationDSTZone(tzid)), nil)
		for _, test := range []struct {
			wall     string
			expected string
		}{
			{"20400101T120000", "2040-01-01T17:00:00Z"},
			{"20400701T120000", "2040-07-01T16:00:00Z"},
		} {
			instant, err := evaluator.DateTime(temporalProp(test.wall, tzid))
			if err != nil {
				t.Fatal(err)
			}
			requireInstant(t, instant, test.expected)
		}
	})
	t.Run("second resolution offsets", func(t *testing.T) {
		const tzid = "Custom/Seconds"
		zone := recommendationZone(tzid,
			recommendationObservance(ical.CompTimezoneStandard, "19000101T000000", "+053045", "+053046"),
		)
		evaluator := mustEvaluator(t, calendarWithZones(zone), nil)
		instant, err := evaluator.DateTime(temporalProp("20260101T120000", tzid))
		if err != nil {
			t.Fatal(err)
		}
		requireInstant(t, instant, "2026-01-01T06:29:14Z")
	})
}

func TestRecommendation5ValidUnsupportedRuleIsIncompleteNotInvalidOrApproximated(t *testing.T) {
	const tzid = "Custom/Unsupported"
	observance := recommendationObservance(ical.CompTimezoneStandard, "20200106T000000", "+0100", "+0200")
	testProperty(observance, ical.PropRecurrenceRule, "FREQ=YEARLY;BYWEEKNO=2;BYDAY=MO;COUNT=3")
	err := recommendationResolveError(calendarWithZones(recommendationZone(tzid, observance)), temporalProp("20260101T120000", tzid))
	if status := StatusOf(err); status != StatusUnsupported {
		t.Fatalf("status = %s, expected %s rather than invalid, unknown, or approximated (error %v)", status, StatusUnsupported, err)
	}
}

func TestRecommendation6TZURLIsPreservedAndNotDereferenced(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		http.Error(w, "unexpected TZURL retrieval", http.StatusInternalServerError)
	}))
	defer server.Close()
	zone := fixedZone("Custom/TZURL", "+0530")
	zone.Props.SetText(ical.PropTimezoneURL, server.URL)
	evaluator := mustEvaluator(t, calendarWithZones(zone), nil)
	instant, err := evaluator.DateTime(temporalProp("20260701T120000", "Custom/TZURL"))
	if err != nil {
		t.Fatal(err)
	}
	requireInstant(t, instant, "2026-07-01T06:30:00Z")
	if got := zone.Props.Get(ical.PropTimezoneURL).Value; got != server.URL {
		t.Fatalf("TZURL = %q, expected %q", got, server.URL)
	}
	if got := requests.Load(); got != 0 {
		t.Fatalf("TZURL received %d requests, expected none", got)
	}
}

func TestRecommendation7ZoneIndexVersionIsIndependentOfTimeRangeMatrix(t *testing.T) {
	if CurrentIndexVersion != 3 {
		t.Errorf("CurrentIndexVersion = %d, expected 3 after embedded-zone semantics change", CurrentIndexVersion)
	}
	master := testEvent(temporalProp("20260101T100000Z", ""))
	testTemporalProperty(master, ical.PropDateTimeEnd, "20260101T110000Z", "")
	evaluator := mustEvaluator(t, calendarWithZones(master), nil)
	result := evaluator.Occurrences(master, utcWindow("2026-01-01T09:30:00Z", "2026-01-01T10:30:00Z"))
	requireResultStatus(t, result, StatusResolved)
	requireResultStarts(t, result, "2026-01-01T10:00:00Z")
}
