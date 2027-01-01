package store_test

import (
	"database/sql"
	"testing"

	"github.com/Top-Ranger/whitegopher/internal/icaltime"
	"github.com/Top-Ranger/whitegopher/internal/store"
	"github.com/Top-Ranger/whitegopher/internal/storetest"
)

func TestTimeIndexVersionRoundTripAndLegacyDefault(t *testing.T) {
	st := storetest.New(t)
	collection := newCollection(t, st, "alice")
	first := sql.NullInt64{Int64: 100, Valid: true}
	last := sql.NullInt64{Int64: 200, Valid: true}
	current := store.Object{
		CollectionID: collection.ID, URI: "current.ics", UID: "current", ETag: "current", Data: []byte("current"), Component: "VEVENT",
		FirstOcc: first, LastOcc: last, TimeIndexVersion: icaltime.CurrentIndexVersion,
	}
	if _, err := st.PutObject(current, store.PutCond{}); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetObject(collection.ID, current.URI)
	if err != nil || got.TimeIndexVersion != icaltime.CurrentIndexVersion || got.FirstOcc != first || got.LastOcc != last {
		t.Fatalf("current object = %+v, err = %v", got, err)
	}
	_, found, err := st.FindByUID(collection.OwnerID, current.UID)
	if err != nil || found.TimeIndexVersion != icaltime.CurrentIndexVersion || found.FirstOcc != first || found.LastOcc != last {
		t.Fatalf("FindByUID object = %+v, err = %v", found, err)
	}

	for _, object := range []store.Object{
		{CollectionID: collection.ID, URI: "zero.ics", UID: "zero", ETag: "zero", Data: []byte("zero"), Component: "VEVENT", FirstOcc: first, LastOcc: last},
		{CollectionID: collection.ID, URI: "legacy-write.ics", UID: "legacy-write", ETag: "legacy", Data: []byte("legacy"), Component: "VEVENT", FirstOcc: first, LastOcc: last, TimeIndexVersion: 1},
	} {
		if _, err := st.PutObject(object, store.PutCond{}); err != nil {
			t.Fatal(err)
		}
		got, err := st.GetObject(collection.ID, object.URI)
		if err != nil || got.TimeIndexVersion != icaltime.CurrentIndexVersion || got.FirstOcc.Valid || got.LastOcc.Valid {
			t.Fatalf("normalized object = %+v, err = %v", got, err)
		}
	}

	if _, err := st.DB.Exec(`INSERT INTO objects (collection_id, uri, uid, etag, data, component, first_occ, last_occ, schedule_tag)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, collection.ID, "legacy.ics", "legacy", "legacy", []byte("legacy"), "VEVENT", first, last, ""); err != nil {
		t.Fatal(err)
	}
	legacy, err := st.GetObject(collection.ID, "legacy.ics")
	if err != nil || legacy.TimeIndexVersion != 1 || legacy.FirstOcc != first || legacy.LastOcc != last {
		t.Fatalf("legacy row = %+v, err = %v", legacy, err)
	}
}
