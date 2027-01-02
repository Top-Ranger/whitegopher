package obs

import (
	"testing"

	"github.com/Top-Ranger/whitegopher/internal/icaltime"
)

// TestCalendarQueryIncompleteStatusesGuard asserts that the pre-declared
// incomplete-evaluation metric labels cover exactly the statuses that
// filterStats reports under the incomplete map: every status except
// "resolved" (no error) and "unknown-zone" (dedicated counter). A new status
// in icaltime.AllStatuses fails this test until a deliberate labeling
// decision is made.
func TestCalendarQueryIncompleteStatusesGuard(t *testing.T) {
	want := map[string]bool{}
	for _, status := range icaltime.AllStatuses {
		switch status {
		case icaltime.StatusResolved, icaltime.StatusUnknownZone:
		default:
			want[string(status)] = true
		}
	}
	if len(calendarQueryIncompleteStatuses) != len(want) {
		t.Fatalf("calendarQueryIncompleteStatuses = %v, want labels %v", calendarQueryIncompleteStatuses, want)
	}
	for _, label := range calendarQueryIncompleteStatuses {
		if !want[label] {
			t.Errorf("calendarQueryIncompleteStatuses lists %q, which no status maps to", label)
		}
	}
}
