package dav_test

import (
	"strings"
	"testing"
)

func TestCalendarQueryTimezoneMetrics(t *testing.T) {
	ts, metrics := newServerWithMetrics(t)
	c := &client{t, ts.URL}
	objects := map[string]string{
		"match.ics":       timezoneFilterObject("match", ":20260701T120000Z", ":20260701T130000Z", ""),
		"outside.ics":     timezoneFilterObject("outside", ":20270101T120000Z", ":20270101T130000Z", ""),
		"unknown.ics":     timezoneFilterObject("unknown", ";TZID=Custom/PrivateMetricValue:20260701T120000", ";TZID=Custom/PrivateMetricValue:20260701T130000", ""),
		"unsupported.ics": timezoneFilterObject("unsupported", ":20260701T120000Z", ":20260701T130000Z", "RDATE;VALUE=PERIOD:20260702T120000Z/20260702T130000Z\r\n"),
	}
	path := putTimezoneFilterCollection(t, c, "tzmetrics", "", objects)
	for range 2 {
		got := queryTimezoneFilterHrefs(t, c, path, "20260701T000000Z", "20260702T000000Z", "")
		requireTimezoneFilterHrefs(t, got, []string{"match.ics", "unknown.ics", "unsupported.ics"})
	}

	var out strings.Builder
	metrics.Write(&out, nil, "test")
	text := out.String()
	for _, want := range []string{
		`whitegopher_calendar_query_reports_total 2`,
		`whitegopher_calendar_query_candidates_total 6`,
		`whitegopher_calendar_query_unknown_zone_evaluations_total 2`,
		`whitegopher_calendar_query_incomplete_evaluations_total{status="unsupported"} 2`,
		`whitegopher_calendar_query_incomplete_evaluations_total{status="limit-exceeded"} 0`,
		`whitegopher_calendar_query_incomplete_evaluations_total{status="invalid-value"} 0`,
		`whitegopher_calendar_query_incomplete_evaluations_total{status="error"} 0`,
		`whitegopher_calendar_query_evaluation_duration_seconds_bucket{le="+Inf"} 2`,
		`whitegopher_calendar_query_evaluation_duration_seconds_count 2`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("metrics lack %q\n%s", want, text)
		}
	}
	if strings.Contains(text, "Custom/PrivateMetricValue") {
		t.Fatalf("raw TZID leaked into metrics:\n%s", text)
	}
}

// TestCalendarQueryZoneCoverageMetrics proves that an embedded zone whose
// covered interval does not include the event is recorded under the fixed
// zone-coverage label (not error), fails open, and never leaks the raw TZID.
func TestCalendarQueryZoneCoverageMetrics(t *testing.T) {
	ts, metrics := newServerWithMetrics(t)
	c := &client{t, ts.URL}
	late := "BEGIN:VTIMEZONE\r\nTZID:Custom/PrivateCoverage\r\n" +
		"BEGIN:STANDARD\r\nDTSTART:20300101T000000\r\nTZOFFSETFROM:+0900\r\nTZOFFSETTO:+1000\r\nEND:STANDARD\r\n" +
		"END:VTIMEZONE\r\n"
	objects := map[string]string{
		"coverage.ics": timezoneFilterEmbeddedObject("coverage", late,
			";TZID=Custom/PrivateCoverage:20260701T120000", ";TZID=Custom/PrivateCoverage:20260701T130000", ""),
		"match.ics": timezoneFilterObject("match", ":20260701T120000Z", ":20260701T130000Z", ""),
	}
	path := putTimezoneFilterCollection(t, c, "tzcoverage", "", objects)
	for range 2 {
		got := queryTimezoneFilterHrefs(t, c, path, "20260701T000000Z", "20260702T000000Z", "")
		requireTimezoneFilterHrefs(t, got, []string{"coverage.ics", "match.ics"})
	}

	var out strings.Builder
	metrics.Write(&out, nil, "test")
	text := out.String()
	for _, want := range []string{
		`whitegopher_calendar_query_reports_total 2`,
		`whitegopher_calendar_query_incomplete_evaluations_total{status="zone-coverage"} 2`,
		`whitegopher_calendar_query_incomplete_evaluations_total{status="error"} 0`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("metrics lack %q\n%s", want, text)
		}
	}
	if strings.Contains(text, "Custom/PrivateCoverage") {
		t.Fatalf("raw TZID leaked into metrics:\n%s", text)
	}
}
