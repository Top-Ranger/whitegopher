package store

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/Top-Ranger/whitegopher/internal/icaltime"
)

func TestNormalizeTimeIndex(t *testing.T) {
	bounds := sql.NullInt64{Int64: 123, Valid: true}
	for _, test := range []struct {
		name     string
		version  int
		preserve bool
	}{
		{"zero value", 0, false},
		{"legacy", 1, false},
		{"future", icaltime.CurrentIndexVersion + 1, false},
		{"current", icaltime.CurrentIndexVersion, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := normalizeTimeIndex(Object{TimeIndexVersion: test.version, FirstOcc: bounds, LastOcc: bounds})
			if got.TimeIndexVersion != icaltime.CurrentIndexVersion {
				t.Fatalf("version = %d, want %d", got.TimeIndexVersion, icaltime.CurrentIndexVersion)
			}
			if test.preserve {
				if !got.FirstOcc.Valid || !got.LastOcc.Valid || got.FirstOcc.Int64 != 123 || got.LastOcc.Int64 != 123 {
					t.Fatalf("current bounds were not preserved: %+v", got)
				}
			} else if got.FirstOcc.Valid || got.LastOcc.Valid {
				t.Fatalf("stale bounds were relabeled current: %+v", got)
			}
		})
	}
}

func TestTimeIndexMigrationIsEmbedded(t *testing.T) {
	body, err := migrationFS.ReadFile("migrations/0021_time_index_version.sql")
	if err != nil {
		t.Fatal(err)
	}
	statements := splitStatements(string(body))
	if len(statements) != 1 {
		t.Fatalf("migration statements = %d, want 1", len(statements))
	}
	for _, fragment := range []string{"time_index_version", "NOT NULL DEFAULT 1"} {
		if !strings.Contains(statements[0], fragment) {
			t.Errorf("migration does not contain %q: %s", fragment, statements[0])
		}
	}
}
