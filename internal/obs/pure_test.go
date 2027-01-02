package obs

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCounterInc(t *testing.T) {
	var c Counter
	c.Inc()
	c.Inc()
	if c.value() != 2 {
		t.Fatalf("value = %d, want 2", c.value())
	}
}

func TestCounterNilSafe(t *testing.T) {
	var c *Counter
	c.Inc() // must not panic
}

func TestStatusWriterUnwrap(t *testing.T) {
	rec := httptest.NewRecorder()
	sw := &statusWriter{ResponseWriter: rec}
	if sw.Unwrap() != rec {
		t.Fatal("Unwrap did not return underlying writer")
	}
}

func TestStatusWriterDefaultsTo200(t *testing.T) {
	rec := httptest.NewRecorder()
	sw := &statusWriter{ResponseWriter: rec}
	sw.Write([]byte("hello"))
	if sw.status != http.StatusOK {
		t.Fatalf("status = %d, want 200", sw.status)
	}
	if sw.bytes != 5 {
		t.Fatalf("bytes = %d, want 5", sw.bytes)
	}
}

func TestStatusWriterWriteHeader(t *testing.T) {
	rec := httptest.NewRecorder()
	sw := &statusWriter{ResponseWriter: rec}
	sw.WriteHeader(http.StatusNotFound)
	if sw.status != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", sw.status)
	}
	// Second WriteHeader is ignored for status tracking.
	sw.WriteHeader(http.StatusInternalServerError)
	if sw.status != http.StatusNotFound {
		t.Fatalf("status changed: %d", sw.status)
	}
}

func TestMetricsWriteNoDB(t *testing.T) {
	m := New()
	m.observe("GET", 200, 1*time.Millisecond)
	m.observe("GET", 200, 500*time.Millisecond)
	m.observe("POST", 404, 2*time.Second)
	var b strings.Builder
	m.Write(&b, nil, "v1.0.0")
	out := b.String()
	for _, want := range []string{
		`whitegopher_build_info{version="v1.0.0"} 1`,
		`whitegopher_http_requests_total{method="GET",code="2xx"} 2`,
		`whitegopher_http_requests_total{method="POST",code="4xx"} 1`,
		`whitegopher_http_request_duration_seconds_count 3`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("metrics lack %q", want)
		}
	}
	// No DB gauges when db is nil.
	if strings.Contains(out, "db_connections") {
		t.Error("DB gauges present with nil db")
	}
}

func TestCalendarQueryMetrics(t *testing.T) {
	m := New()
	m.ObserveCalendarQuery(CalendarQueryStats{
		Candidates:   3,
		UnknownZones: 1,
		Incomplete: map[string]int{
			"unsupported":    2,
			"limit-exceeded": 1,
			"zone-coverage":  3,
			"Custom/Secret":  50,
		},
		Duration: 15 * time.Millisecond,
	})
	m.ObserveCalendarQuery(CalendarQueryStats{Duration: time.Millisecond})
	var b strings.Builder
	m.Write(&b, nil, "test")
	out := b.String()
	for _, want := range []string{
		`whitegopher_calendar_query_reports_total 2`,
		`whitegopher_calendar_query_candidates_total 3`,
		`whitegopher_calendar_query_unknown_zone_evaluations_total 1`,
		`whitegopher_calendar_query_incomplete_evaluations_total{status="unsupported"} 2`,
		`whitegopher_calendar_query_incomplete_evaluations_total{status="limit-exceeded"} 1`,
		`whitegopher_calendar_query_incomplete_evaluations_total{status="invalid-value"} 0`,
		`whitegopher_calendar_query_incomplete_evaluations_total{status="zone-coverage"} 3`,
		`whitegopher_calendar_query_incomplete_evaluations_total{status="error"} 0`,
		`whitegopher_calendar_query_evaluation_duration_seconds_bucket{le="+Inf"} 2`,
		`whitegopher_calendar_query_evaluation_duration_seconds_count 2`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("metrics lack %q\n%s", want, out)
		}
	}
	if strings.Contains(out, "Custom/Secret") {
		t.Fatalf("untrusted metric label leaked:\n%s", out)
	}
}

func TestCalendarQueryMetricsNilSafe(t *testing.T) {
	var m *Metrics
	m.ObserveCalendarQuery(CalendarQueryStats{Candidates: 1})
}

func TestHandlerServesMetrics(t *testing.T) {
	m := New()
	h := m.Handler(nil, "test-version")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/plain") {
		t.Fatalf("Content-Type = %q", ct)
	}
	if !strings.Contains(rec.Body.String(), `version="test-version"`) {
		t.Fatal("version missing from metrics output")
	}
}
