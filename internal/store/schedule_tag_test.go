package store_test

import (
	"database/sql"
	"errors"
	"testing"

	"github.com/Top-Ranger/whitegopher/internal/icaltime"
	"github.com/Top-Ranger/whitegopher/internal/store"
	"github.com/Top-Ranger/whitegopher/internal/storetest"
)

func TestScheduleTagMergeUsesCurrentObject(t *testing.T) {
	st := storetest.New(t)
	collection := newCollection(t, st, "alice")
	original := store.Object{CollectionID: collection.ID, URI: "event.ics", UID: "event", ETag: "old-etag", Data: []byte("old"), ScheduleTag: "old-tag"}
	if _, err := st.PutObject(original, store.PutCond{}); err != nil {
		t.Fatal(err)
	}
	replacement := original
	replacement.ETag = "new-etag"
	replacement.Data = []byte("new")
	replacement.ScheduleTag = "new-tag"
	replacement.FirstOcc = sql.NullInt64{Int64: 100, Valid: true}
	replacement.LastOcc = sql.NullInt64{Int64: 200, Valid: true}
	replacement.TimeIndexVersion = 1
	called := false
	created, err := st.PutObject(replacement, store.PutCond{
		IfScheduleTag: func(tag string) bool { return tag == "old-tag" },
		MergeScheduleTag: func(current store.Object) store.Object {
			called = true
			if string(current.Data) != "old" || current.ScheduleTag != "old-tag" {
				t.Errorf("merge received stale object: %+v", current)
			}
			replacement.Data = []byte("merged")
			replacement.ETag = "merged-etag"
			return replacement
		},
	})
	if err != nil || created || !called {
		t.Fatalf("created=%v called=%v err=%v", created, called, err)
	}
	got, err := st.GetObject(collection.ID, original.URI)
	if err != nil {
		t.Fatal(err)
	}
	if string(got.Data) != "merged" || got.ETag != "merged-etag" || got.ScheduleTag != "new-tag" {
		t.Fatalf("merged object = %+v", got)
	}
	if got.TimeIndexVersion != icaltime.CurrentIndexVersion || got.FirstOcc.Valid || got.LastOcc.Valid {
		t.Fatalf("merge relabeled stale bounds: %+v", got)
	}

	staleCalled := false
	stale := replacement
	stale.Data = []byte("stale")
	_, err = st.PutObject(stale, store.PutCond{
		IfScheduleTag: func(tag string) bool { return tag == "old-tag" },
		MergeScheduleTag: func(current store.Object) store.Object {
			staleCalled = true
			return stale
		},
	})
	if !errors.Is(err, store.ErrPrecondition) || staleCalled {
		t.Fatalf("staleCalled=%v err=%v", staleCalled, err)
	}
	got, err = st.GetObject(collection.ID, original.URI)
	if err != nil {
		t.Fatal(err)
	}
	if string(got.Data) != "merged" || got.ScheduleTag != "new-tag" {
		t.Fatalf("stale PUT changed object: %+v", got)
	}
}
