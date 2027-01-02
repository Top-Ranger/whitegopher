package dav

import (
	"testing"

	"github.com/Top-Ranger/whitegopher/internal/icaltime"
)

// TestStatusClassificationGuard audits every status in icaltime.AllStatuses
// against the deliberate classifications in calfilter.go. Adding a new status
// to icaltime.AllStatuses without a corresponding entry in the maps below
// fails this test, forcing a conscious decision about fail-open matching and
// metrics labeling instead of silently inheriting a default.
func TestStatusClassificationGuard(t *testing.T) {
	failOpen := map[icaltime.Status]bool{
		icaltime.StatusResolved:      false,
		icaltime.StatusInvalidValue:  false,
		icaltime.StatusUnknownZone:   true,
		icaltime.StatusUnsupported:   true,
		icaltime.StatusLimitExceeded: true,
		icaltime.StatusZoneCoverage:  true,
		icaltime.StatusError:         true,
	}
	// metricsLabel is the incomplete-evaluations label filterStats.observe
	// records for the status. Statuses with a dedicated counter or no
	// recording map to "" and are asserted separately below.
	metricsLabel := map[icaltime.Status]string{
		icaltime.StatusResolved:      "",
		icaltime.StatusInvalidValue:  "invalid-value",
		icaltime.StatusUnknownZone:   "",
		icaltime.StatusUnsupported:   "unsupported",
		icaltime.StatusLimitExceeded: "limit-exceeded",
		icaltime.StatusZoneCoverage:  "zone-coverage",
		icaltime.StatusError:         "error",
	}

	seen := make(map[icaltime.Status]bool, len(icaltime.AllStatuses))
	for _, status := range icaltime.AllStatuses {
		if seen[status] {
			t.Errorf("duplicate status %q in icaltime.AllStatuses", status)
		}
		seen[status] = true

		wantFailOpen, ok := failOpen[status]
		err := &icaltime.EvalError{Status: status}
		if !ok {
			t.Errorf("status %q has no deliberate fail-open classification; add it to the failOpen map", status)
		} else if timeEvaluationFailsOpen(err) != wantFailOpen {
			t.Errorf("timeEvaluationFailsOpen(%q) = %v, want %v", status, !wantFailOpen, wantFailOpen)
		}

		label, ok := metricsLabel[status]
		if !ok {
			t.Errorf("status %q has no deliberate metrics classification; add it to the metricsLabel map", status)
			continue
		}
		stats := &filterStats{}
		stats.observe(&icaltime.EvalError{Status: status})
		switch status {
		case icaltime.StatusResolved:
			if stats.unknownZones != 0 || len(stats.incomplete) != 0 {
				t.Errorf("observe(resolved) recorded metrics: %+v", stats)
			}
		case icaltime.StatusUnknownZone:
			if stats.unknownZones != 1 || len(stats.incomplete) != 0 {
				t.Errorf("observe(unknown-zone) = %+v, want only unknownZones incremented", stats)
			}
		default:
			if len(stats.incomplete) != 1 || stats.incomplete[label] != 1 || stats.unknownZones != 0 {
				t.Errorf("observe(%q) = %+v, want only incomplete[%q] incremented", status, stats, label)
			}
		}
	}
	for status := range failOpen {
		if !seen[status] {
			t.Errorf("failOpen map lists %q, which is not in icaltime.AllStatuses", status)
		}
	}
	for status := range metricsLabel {
		if !seen[status] {
			t.Errorf("metricsLabel map lists %q, which is not in icaltime.AllStatuses", status)
		}
	}
}
