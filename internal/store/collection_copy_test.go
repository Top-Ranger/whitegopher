package store_test

import (
	"database/sql"
	"errors"
	"fmt"
	"testing"

	"github.com/Top-Ranger/whitegopher/internal/icaltime"
	"github.com/Top-Ranger/whitegopher/internal/store"
	"github.com/Top-Ranger/whitegopher/internal/storetest"
)

func collectionTags(prefix string) func() (string, error) {
	n := 0
	return func() (string, error) {
		n++
		return fmt.Sprintf("%s-%d", prefix, n), nil
	}
}

func failingCollectionTags() func() (string, error) {
	n := 0
	return func() (string, error) {
		n++
		if n > 1 {
			return "", errors.New("tag generation failed")
		}
		return "new-tag", nil
	}
}

func TestCollectionCopyMovePreservesAndIsolates(t *testing.T) {
	st := storetest.New(t)
	aliceID, err := st.CreateUser(store.User{Username: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	bobID, err := st.CreateUser(store.User{Username: "bob"})
	if err != nil {
		t.Fatal(err)
	}
	source := store.Collection{OwnerID: aliceID, Kind: store.KindCalendar, Slug: "source", DisplayName: "Source", Description: "Description", Color: "#112233", SortOrder: 7, Components: "VEVENT", Timezone: "timezone", Transparent: true}
	source.ID, err = st.CreateCollection(source)
	if err != nil {
		t.Fatal(err)
	}
	for _, object := range []store.Object{
		{CollectionID: source.ID, URI: "one.ics", UID: "one", ETag: "one", Data: []byte("first"), Component: "VEVENT", ScheduleTag: "old-one"},
		{CollectionID: source.ID, URI: "two.ics", UID: "two", ETag: "two", Data: []byte("second"), Component: "VEVENT"},
	} {
		if _, err := st.PutObject(object, store.PutCond{}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.SetShare(source, bobID, store.AccessReadWrite, false); err != nil {
		t.Fatal(err)
	}
	publicToken, err := st.NewPublicLink(source.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.PutUserObject(source.ID, "one.ics", bobID, "variant", []byte("private")); err != nil {
		t.Fatal(err)
	}
	enabled := false
	if err := st.SetNotifyChanges(source.ID, bobID, &enabled); err != nil {
		t.Fatal(err)
	}
	if err := st.StorePublicFeed(source.ID, "cache-key", []byte("cached")); err != nil {
		t.Fatal(err)
	}

	created, err := st.CopyMoveCollection(source, store.CollectionCopyMoveOptions{DestinationSlug: "copy", Overwrite: true, QuotaBytes: 1 << 20, NewScheduleTag: collectionTags("copy")})
	if err != nil || !created {
		t.Fatalf("COPY created = %v, err = %v", created, err)
	}
	copied, err := st.GetCollection(aliceID, store.KindCalendar, "copy")
	if err != nil {
		t.Fatal(err)
	}
	if copied.ID == source.ID || copied.DisplayName != source.DisplayName || copied.Description != source.Description || copied.Color != source.Color || copied.SortOrder != source.SortOrder || copied.Components != source.Components || copied.Timezone != source.Timezone || copied.Transparent != source.Transparent {
		t.Fatalf("COPY collection mismatch: source %+v, copied %+v", source, copied)
	}
	copiedOne, err := st.GetObject(copied.ID, "one.ics")
	if err != nil || string(copiedOne.Data) != "first" || copiedOne.ScheduleTag == "" || copiedOne.ScheduleTag == "old-one" {
		t.Fatalf("copied object = %+v, err = %v", copiedOne, err)
	}
	copiedTwo, err := st.GetObject(copied.ID, "two.ics")
	if err != nil || string(copiedTwo.Data) != "second" || copiedTwo.ScheduleTag != "" {
		t.Fatalf("copied untagged object = %+v, err = %v", copiedTwo, err)
	}
	sourceOne, _ := st.GetObject(source.ID, "one.ics")
	if sourceOne.ScheduleTag != "old-one" {
		t.Fatalf("COPY changed source tag to %q", sourceOne.ScheduleTag)
	}
	if _, err := st.ShareFor(copied.ID, bobID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("COPY copied share: %v", err)
	}
	if _, err := st.PublicLink(copied.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("COPY copied public link: %v", err)
	}
	if variants, err := st.ListUserObjects(copied.ID, "one.ics"); err != nil || len(variants) != 0 {
		t.Fatalf("COPY copied variants: %+v, %v", variants, err)
	}
	if present, _, err := st.NotifyChanges(copied.ID, bobID); err != nil || present {
		t.Fatalf("COPY copied notification settings: present %v, %v", present, err)
	}
	seq, err := st.SyncSeq(copied.ID)
	if err != nil || seq == 0 {
		t.Fatalf("COPY sync sequence = %d, %v", seq, err)
	}
	if uris, err := st.ChangedURIs(copied.ID, seq, seq); err != nil || len(uris) != 0 {
		t.Fatalf("current COPY token reports %v, %v", uris, err)
	}
	if uris, err := st.ChangedURIs(copied.ID, 0, seq); err != nil || len(uris) != 2 {
		t.Fatalf("initial COPY sync reports %v, %v", uris, err)
	}

	if _, err := st.PutObject(store.Object{CollectionID: source.ID, URI: "one.ics", UID: "one", ETag: "updated", Data: []byte("updated"), Component: "VEVENT", ScheduleTag: "old-one"}, store.PutCond{}); err != nil {
		t.Fatal(err)
	}
	copiedOne, _ = st.GetObject(copied.ID, "one.ics")
	if string(copiedOne.Data) != "first" {
		t.Fatalf("source update changed COPY data to %q", copiedOne.Data)
	}
	if err := st.SetDefaultCalendar(aliceID, source.Slug); err != nil {
		t.Fatal(err)
	}
	seqBeforeMove, err := st.SyncSeq(source.ID)
	if err != nil {
		t.Fatal(err)
	}
	created, err = st.CopyMoveCollection(source, store.CollectionCopyMoveOptions{DestinationSlug: "moved", Move: true, Overwrite: true, QuotaBytes: 1, NewScheduleTag: collectionTags("move")})
	if err != nil || !created {
		t.Fatalf("MOVE created = %v, err = %v", created, err)
	}
	if _, err := st.GetCollection(aliceID, store.KindCalendar, "source"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("MOVE source still exists: %v", err)
	}
	moved, err := st.GetCollection(aliceID, store.KindCalendar, "moved")
	if err != nil {
		t.Fatal(err)
	}
	if moved.ID != source.ID {
		t.Fatalf("MOVE changed collection ID %d -> %d", source.ID, moved.ID)
	}
	if _, err := st.ShareFor(moved.ID, bobID); err != nil {
		t.Fatalf("MOVE lost share: %v", err)
	}
	if token, err := st.PublicLink(moved.ID); err != nil || token != publicToken {
		t.Fatalf("MOVE public token %q, %v, want %q", token, err, publicToken)
	}
	variant, err := st.GetUserObject(moved.ID, "one.ics", bobID)
	if err != nil || string(variant.Data) != "private" {
		t.Fatalf("MOVE lost variant: %+v, %v", variant, err)
	}
	if present, enabled, err := st.NotifyChanges(moved.ID, bobID); err != nil || !present || enabled {
		t.Fatalf("MOVE notification settings present %v enabled %v, %v", present, enabled, err)
	}
	alice, err := st.UserByID(aliceID)
	if err != nil || alice.DefaultCalendar != "moved" {
		t.Fatalf("MOVE default calendar = %q, %v", alice.DefaultCalendar, err)
	}
	var cacheRows int
	if err := st.DB.QueryRow(`SELECT count(*) FROM public_cache WHERE collection_id = ?`, moved.ID).Scan(&cacheRows); err != nil || cacheRows != 0 {
		t.Fatalf("MOVE left %d cache rows, %v", cacheRows, err)
	}
	movedOne, err := st.GetObject(moved.ID, "one.ics")
	if err != nil || string(movedOne.Data) != "updated" || movedOne.ScheduleTag == "" || movedOne.ScheduleTag == "old-one" || movedOne.ScheduleTag == copiedOne.ScheduleTag {
		t.Fatalf("MOVE object = %+v, %v", movedOne, err)
	}
	seq, err = st.SyncSeq(moved.ID)
	if err != nil {
		t.Fatal(err)
	}
	if seq != seqBeforeMove {
		t.Fatalf("MOVE changed sync sequence %d -> %d", seqBeforeMove, seq)
	}
	if uris, err := st.ChangedURIs(moved.ID, seq, seq); err != nil || len(uris) != 0 {
		t.Fatalf("current MOVE token reports %v, %v", uris, err)
	}
}

func TestCollectionCopyDoesNotRelabelOldBounds(t *testing.T) {
	st := storetest.New(t)
	ownerID, err := st.CreateUser(store.User{Username: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	source := store.Collection{OwnerID: ownerID, Kind: store.KindCalendar, Slug: "source"}
	source.ID, err = st.CreateCollection(source)
	if err != nil {
		t.Fatal(err)
	}
	old := store.Object{CollectionID: source.ID, URI: "old.ics", UID: "old", ETag: "old", Data: []byte("old"), Component: "VEVENT"}
	if _, err := st.PutObject(old, store.PutCond{}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB.Exec(`UPDATE objects SET time_index_version = 1, first_occ = 100, last_occ = 200 WHERE collection_id = ? AND uri = ?`, source.ID, old.URI); err != nil {
		t.Fatal(err)
	}
	current := store.Object{
		CollectionID: source.ID, URI: "current.ics", UID: "current", ETag: "current", Data: []byte("current"), Component: "VEVENT",
		FirstOcc: sql.NullInt64{Int64: 300, Valid: true}, LastOcc: sql.NullInt64{Int64: 400, Valid: true}, TimeIndexVersion: icaltime.CurrentIndexVersion,
	}
	if _, err := st.PutObject(current, store.PutCond{}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CopyMoveCollection(source, store.CollectionCopyMoveOptions{DestinationSlug: "copy"}); err != nil {
		t.Fatal(err)
	}
	copied, err := st.GetCollection(ownerID, store.KindCalendar, "copy")
	if err != nil {
		t.Fatal(err)
	}
	copiedOld, err := st.GetObject(copied.ID, old.URI)
	if err != nil || copiedOld.TimeIndexVersion != icaltime.CurrentIndexVersion || copiedOld.FirstOcc.Valid || copiedOld.LastOcc.Valid {
		t.Fatalf("copied old object = %+v, err = %v", copiedOld, err)
	}
	copiedCurrent, err := st.GetObject(copied.ID, current.URI)
	if err != nil || copiedCurrent.TimeIndexVersion != icaltime.CurrentIndexVersion || copiedCurrent.FirstOcc != current.FirstOcc || copiedCurrent.LastOcc != current.LastOcc {
		t.Fatalf("copied current object = %+v, err = %v", copiedCurrent, err)
	}
	sourceOld, err := st.GetObject(source.ID, old.URI)
	if err != nil || sourceOld.TimeIndexVersion != 1 || sourceOld.FirstOcc.Int64 != 100 || sourceOld.LastOcc.Int64 != 200 {
		t.Fatalf("COPY changed source old object = %+v, err = %v", sourceOld, err)
	}
}

func TestCollectionCopyMoveOverwriteAndRollback(t *testing.T) {
	st := storetest.New(t)
	ownerID, err := st.CreateUser(store.User{Username: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	source := store.Collection{OwnerID: ownerID, Kind: store.KindCalendar, Slug: "source"}
	source.ID, err = st.CreateCollection(source)
	if err != nil {
		t.Fatal(err)
	}
	destination := store.Collection{OwnerID: ownerID, Kind: store.KindCalendar, Slug: "destination"}
	destination.ID, err = st.CreateCollection(destination)
	if err != nil {
		t.Fatal(err)
	}
	for _, object := range []store.Object{
		{CollectionID: source.ID, URI: "a.ics", UID: "a", ETag: "a", Data: []byte("source-a"), ScheduleTag: "old-a"},
		{CollectionID: source.ID, URI: "b.ics", UID: "b", ETag: "b", Data: []byte("source-b"), ScheduleTag: "old-b"},
		{CollectionID: destination.ID, URI: "old.ics", UID: "old", ETag: "old", Data: []byte("destination-old")},
	} {
		if _, err := st.PutObject(object, store.PutCond{}); err != nil {
			t.Fatal(err)
		}
	}
	sourceSeq, err := st.SyncSeq(source.ID)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := st.CopyMoveCollection(source, store.CollectionCopyMoveOptions{DestinationSlug: "new", Overwrite: true, NewScheduleTag: failingCollectionTags()}); err == nil {
		t.Fatal("COPY with failing tag generator succeeded")
	}
	if _, err := st.GetCollection(ownerID, store.KindCalendar, "new"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("rolled back COPY left destination: %v", err)
	}
	for uri, want := range map[string]string{"a.ics": "old-a", "b.ics": "old-b"} {
		object, _ := st.GetObject(source.ID, uri)
		if object.ScheduleTag != want {
			t.Errorf("rolled back COPY changed %s tag to %q", uri, object.ScheduleTag)
		}
	}
	if seq, _ := st.SyncSeq(source.ID); seq != sourceSeq {
		t.Fatalf("rolled back COPY changed source sequence %d -> %d", sourceSeq, seq)
	}
	if _, err := st.CopyMoveCollection(source, store.CollectionCopyMoveOptions{DestinationSlug: "destination", Overwrite: false, NewScheduleTag: collectionTags("copy")}); !errors.Is(err, store.ErrPrecondition) {
		t.Fatalf("Overwrite F error = %v", err)
	}
	if _, err := st.CopyMoveCollection(source, store.CollectionCopyMoveOptions{DestinationSlug: "destination", Overwrite: true, NewScheduleTag: failingCollectionTags()}); err == nil {
		t.Fatal("overwriting COPY with failing tag generator succeeded")
	}
	if current, _ := st.GetCollection(ownerID, store.KindCalendar, "destination"); current.ID != destination.ID {
		t.Fatalf("rolled back COPY replaced destination ID %d -> %d", destination.ID, current.ID)
	}
	if object, _ := st.GetObject(destination.ID, "old.ics"); string(object.Data) != "destination-old" {
		t.Fatalf("rolled back COPY changed destination data to %q", object.Data)
	}
	if _, err := st.CopyMoveCollection(source, store.CollectionCopyMoveOptions{DestinationSlug: "destination", Move: true, Overwrite: true, NewScheduleTag: failingCollectionTags()}); err == nil {
		t.Fatal("overwriting MOVE with failing tag generator succeeded")
	}
	if current, _ := st.GetCollection(ownerID, store.KindCalendar, "source"); current.ID != source.ID {
		t.Fatalf("rolled back MOVE removed source")
	}
	if current, _ := st.GetCollection(ownerID, store.KindCalendar, "destination"); current.ID != destination.ID {
		t.Fatalf("rolled back MOVE replaced destination")
	}

	created, err := st.CopyMoveCollection(source, store.CollectionCopyMoveOptions{DestinationSlug: "destination", Overwrite: true, QuotaBytes: 1 << 20, NewScheduleTag: collectionTags("copy")})
	if err != nil || created {
		t.Fatalf("overwriting COPY created = %v, err = %v", created, err)
	}
	copied, _ := st.GetCollection(ownerID, store.KindCalendar, "destination")
	if copied.ID == destination.ID || copied.ID == source.ID {
		t.Fatalf("overwriting COPY ID = %d", copied.ID)
	}
	if _, err := st.GetObject(copied.ID, "old.ics"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("overwriting COPY retained old object: %v", err)
	}
	if _, err := st.GetObject(source.ID, "a.ics"); err != nil {
		t.Fatalf("overwriting COPY removed source: %v", err)
	}
	created, err = st.CopyMoveCollection(source, store.CollectionCopyMoveOptions{DestinationSlug: "destination", Move: true, Overwrite: true, NewScheduleTag: collectionTags("move")})
	if err != nil || created {
		t.Fatalf("overwriting MOVE created = %v, err = %v", created, err)
	}
	moved, _ := st.GetCollection(ownerID, store.KindCalendar, "destination")
	if moved.ID != source.ID {
		t.Fatalf("overwriting MOVE ID = %d, want %d", moved.ID, source.ID)
	}
	if _, err := st.GetCollection(ownerID, store.KindCalendar, "source"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("overwriting MOVE retained source: %v", err)
	}
}

func TestCollectionCopyDepthZero(t *testing.T) {
	st := storetest.New(t)
	ownerID, err := st.CreateUser(store.User{Username: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	source := store.Collection{OwnerID: ownerID, Kind: store.KindCalendar, Slug: "source", DisplayName: "Source"}
	source.ID, err = st.CreateCollection(source)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.PutObject(store.Object{CollectionID: source.ID, URI: "one.ics", UID: "one", ETag: "one", Data: []byte("12345"), Component: "VEVENT", ScheduleTag: "old"}, store.PutCond{}); err != nil {
		t.Fatal(err)
	}
	created, err := st.CopyMoveCollection(source, store.CollectionCopyMoveOptions{
		DestinationSlug: "properties-only",
		Depth:           "0",
		Overwrite:       true,
		QuotaBytes:      5,
		IfScheduleTag:   func(string) bool { return false },
		NewScheduleTag:  func() (string, error) { return "", errors.New("unexpected schedule tag generation") },
	})
	if err != nil || !created {
		t.Fatalf("Depth 0 COPY created = %v, err = %v", created, err)
	}
	copied, err := st.GetCollection(ownerID, store.KindCalendar, "properties-only")
	if err != nil || copied.DisplayName != "Source" {
		t.Fatalf("Depth 0 collection = %+v, %v", copied, err)
	}
	if _, err := st.GetObject(copied.ID, "one.ics"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("Depth 0 COPY copied a member: %v", err)
	}
	if seq, err := st.SyncSeq(copied.ID); err != nil || seq != 0 {
		t.Fatalf("Depth 0 COPY sync sequence = %d, %v", seq, err)
	}
	if object, err := st.GetObject(source.ID, "one.ics"); err != nil || object.ScheduleTag != "old" {
		t.Fatalf("Depth 0 COPY changed source = %+v, %v", object, err)
	}
}
