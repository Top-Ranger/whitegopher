package store_test

import (
	"bytes"
	"context"
	"database/sql"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Top-Ranger/whitegopher/internal/index"
	"github.com/Top-Ranger/whitegopher/internal/store"
	"github.com/Top-Ranger/whitegopher/internal/storetest"
)

func reindexBound(value int64) sql.NullInt64 {
	return sql.NullInt64{Int64: value, Valid: true}
}

func reindexEvent(uid, start, end, extra string) []byte {
	return []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VEVENT\r\nUID:" + uid + "\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:" + start + "\r\nDTEND:" + end + "\r\n" + extra + "END:VEVENT\r\nEND:VCALENDAR\r\n")
}

func putReindexObject(t *testing.T, st *store.Store, collection store.Collection, uri string, data []byte, version int, first, last sql.NullInt64) store.Object {
	t.Helper()
	component := "VEVENT"
	if collection.Kind == store.KindAddressBook {
		component = "VCARD"
	} else if collection.Special == store.SpecialNotification {
		component = "notification"
	}
	object := store.Object{
		CollectionID: collection.ID, URI: uri, UID: strings.TrimSuffix(uri, ".ics"), ETag: "etag-" + uri, Data: data, Component: component,
		FirstOcc: first, LastOcc: last, TimeIndexVersion: index.CurrentIndexVersion,
	}
	if _, err := st.PutObject(object, store.PutCond{}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB.Exec(`UPDATE objects SET time_index_version = ?, first_occ = ?, last_occ = ? WHERE collection_id = ? AND uri = ?`, version, first, last, collection.ID, uri); err != nil {
		t.Fatal(err)
	}
	stored, err := st.GetObject(collection.ID, uri)
	if err != nil {
		t.Fatal(err)
	}
	return stored
}

func requireReindexMetadata(t *testing.T, st *store.Store, collectionID int64, uri string, version int, first, last sql.NullInt64) store.Object {
	t.Helper()
	object, err := st.GetObject(collectionID, uri)
	if err != nil {
		t.Fatal(err)
	}
	if object.TimeIndexVersion != version || object.FirstOcc != first || object.LastOcc != last {
		t.Fatalf("%s: metadata = version %d, first %+v, last %+v; want version %d, first %+v, last %+v", uri, object.TimeIndexVersion, object.FirstOcc, object.LastOcc, version, first, last)
	}
	return object
}

func runReindexPass(t *testing.T, st *store.Store, batchSize int) {
	t.Helper()
	var afterID int64
	for {
		lastID, processed, err := st.ReindexTimeIndexBatch(context.Background(), afterID, batchSize)
		if err != nil {
			t.Fatal(err)
		}
		if processed == 0 {
			return
		}
		if lastID <= afterID {
			t.Fatalf("reindex made no progress: after %d, last %d, processed %d", afterID, lastID, processed)
		}
		afterID = lastID
	}
}

func TestQueryObjectsTimeIndexVersions(t *testing.T) {
	st := storetest.New(t)
	collection := newCollection(t, st, "alice")
	from, to := int64(1000), int64(2000)
	current := index.CurrentIndexVersion
	tests := []struct {
		uri     string
		version int
		first   sql.NullInt64
		last    sql.NullInt64
		want    bool
	}{
		{uri: "current-match.ics", version: current, first: reindexBound(1500), last: reindexBound(1600), want: true},
		{uri: "current-after.ics", version: current, first: reindexBound(3000), last: reindexBound(4000)},
		{uri: "current-before.ics", version: current, first: reindexBound(100), last: reindexBound(200)},
		{uri: "current-null.ics", version: current, want: true},
		{uri: "old-after.ics", version: 1, first: reindexBound(3000), last: reindexBound(4000), want: true},
		{uri: "old-before.ics", version: 1, first: reindexBound(100), last: reindexBound(200), want: true},
		{uri: "future-after.ics", version: current + 1, first: reindexBound(3000), last: reindexBound(4000), want: true},
		{uri: "future-before.ics", version: current + 1, first: reindexBound(100), last: reindexBound(200), want: true},
	}
	for _, test := range tests {
		putReindexObject(t, st, collection, test.uri, []byte(test.uri), test.version, test.first, test.last)
	}
	objects, err := st.QueryObjects(collection.ID, "VEVENT", &from, &to)
	if err != nil {
		t.Fatal(err)
	}
	got := make(map[string]store.Object, len(objects))
	for _, object := range objects {
		got[object.URI] = object
	}
	wantCount := 0
	for _, test := range tests {
		object, ok := got[test.uri]
		if ok != test.want {
			t.Errorf("%s: present = %v, want %v", test.uri, ok, test.want)
		}
		if ok && object.TimeIndexVersion != test.version {
			t.Errorf("%s: version = %d, want %d", test.uri, object.TimeIndexVersion, test.version)
		}
		if test.want {
			wantCount++
		}
	}
	if len(objects) != wantCount {
		t.Fatalf("QueryObjects returned %d objects, want %d: %+v", len(objects), wantCount, objects)
	}
}

func TestReindexTimeIndexBatchAndRepeatedPasses(t *testing.T) {
	st := storetest.New(t)
	collection := newCollection(t, st, "alice")
	invalid := putReindexObject(t, st, collection, "invalid.ics", []byte("not a calendar"), 1, reindexBound(11), reindexBound(12))
	valid := putReindexObject(t, st, collection, "valid.ics", reindexEvent("valid", "20260301T100000Z", "20260301T110000Z", ""), 1, reindexBound(1), reindexBound(2))
	floatingData := strings.NewReplacer("DTSTART:20260301T100000Z", "DTSTART:20260301T100000", "DTEND:20260301T110000Z", "DTEND:20260301T110000").Replace(string(reindexEvent("floating", "20260301T100000Z", "20260301T110000Z", "")))
	floating := putReindexObject(t, st, collection, "floating.ics", []byte(floatingData), 1, reindexBound(3), reindexBound(4))
	unknownData := strings.NewReplacer("DTSTART:20260301T100000Z", "DTSTART;TZID=Custom/Unknown:20260301T100000", "DTEND:20260301T110000Z", "DTEND;TZID=Custom/Unknown:20260301T110000").Replace(string(reindexEvent("unknown", "20260301T100000Z", "20260301T110000Z", "")))
	unknown := putReindexObject(t, st, collection, "unknown.ics", []byte(unknownData), 1, reindexBound(5), reindexBound(6))
	current := putReindexObject(t, st, collection, "current.ics", reindexEvent("current", "20260501T100000Z", "20260501T110000Z", ""), index.CurrentIndexVersion, reindexBound(123), reindexBound(456))
	future := putReindexObject(t, st, collection, "future.ics", reindexEvent("future", "20260601T100000Z", "20260601T110000Z", ""), index.CurrentIndexVersion+1, reindexBound(789), reindexBound(900))

	var afterID int64
	for _, expected := range []store.Object{invalid, valid, floating, unknown} {
		lastID, processed, err := st.ReindexTimeIndexBatch(context.Background(), afterID, 1)
		if err != nil {
			t.Fatal(err)
		}
		if processed != 1 || lastID != expected.ID {
			t.Fatalf("batch after %d: last %d, processed %d; want last %d, processed 1", afterID, lastID, processed, expected.ID)
		}
		afterID = lastID
	}
	if lastID, processed, err := st.ReindexTimeIndexBatch(context.Background(), afterID, 10); err != nil || processed != 0 {
		t.Fatalf("current/future batch: last %d, processed %d, err %v", lastID, processed, err)
	}

	requireReindexMetadata(t, st, collection.ID, invalid.URI, 1, reindexBound(11), reindexBound(12))
	first := reindexBound(time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC).Unix())
	last := reindexBound(time.Date(2026, 3, 1, 11, 0, 0, 0, time.UTC).Unix())
	requireReindexMetadata(t, st, collection.ID, valid.URI, index.CurrentIndexVersion, first, last)
	requireReindexMetadata(t, st, collection.ID, floating.URI, index.CurrentIndexVersion, sql.NullInt64{}, sql.NullInt64{})
	requireReindexMetadata(t, st, collection.ID, unknown.URI, index.CurrentIndexVersion, sql.NullInt64{}, sql.NullInt64{})
	requireReindexMetadata(t, st, collection.ID, current.URI, index.CurrentIndexVersion, reindexBound(123), reindexBound(456))
	requireReindexMetadata(t, st, collection.ID, future.URI, index.CurrentIndexVersion+1, reindexBound(789), reindexBound(900))

	var changesBefore int
	if err := st.DB.QueryRow(`SELECT count(*) FROM changes WHERE collection_id = ?`, collection.ID).Scan(&changesBefore); err != nil {
		t.Fatal(err)
	}
	var modifiedBefore int64
	if err := st.DB.QueryRow(`SELECT UNIX_TIMESTAMP(updated_at) FROM objects WHERE id = ?`, valid.ID).Scan(&modifiedBefore); err != nil {
		t.Fatal(err)
	}
	runReindexPass(t, st, 2)
	runReindexPass(t, st, 2)
	requireReindexMetadata(t, st, collection.ID, invalid.URI, 1, reindexBound(11), reindexBound(12))
	requireReindexMetadata(t, st, collection.ID, valid.URI, index.CurrentIndexVersion, first, last)
	var changesAfter int
	var modifiedAfter int64
	if err := st.DB.QueryRow(`SELECT count(*) FROM changes WHERE collection_id = ?`, collection.ID).Scan(&changesAfter); err != nil {
		t.Fatal(err)
	}
	if err := st.DB.QueryRow(`SELECT UNIX_TIMESTAMP(updated_at) FROM objects WHERE id = ?`, valid.ID).Scan(&modifiedAfter); err != nil {
		t.Fatal(err)
	}
	if changesAfter != changesBefore || modifiedAfter != modifiedBefore {
		t.Fatalf("repeated reindex changed sync metadata: changes %d -> %d, modified %d -> %d", changesBefore, changesAfter, modifiedBefore, modifiedAfter)
	}
}

func TestReindexTimeIndexNonCalendarObjects(t *testing.T) {
	st := storetest.New(t)
	calendar := newCollection(t, st, "alice")
	book := store.Collection{OwnerID: calendar.OwnerID, Kind: store.KindAddressBook, Slug: "book"}
	var err error
	book.ID, err = st.CreateCollection(book)
	if err != nil {
		t.Fatal(err)
	}
	notifications, err := st.Notifications(calendar.OwnerID)
	if err != nil {
		t.Fatal(err)
	}
	putReindexObject(t, st, book, "card.vcf", []byte("card"), 1, reindexBound(1), reindexBound(2))
	putReindexObject(t, st, notifications, "notice.xml", []byte("<notification/>"), 1, reindexBound(3), reindexBound(4))
	runReindexPass(t, st, 1)
	requireReindexMetadata(t, st, book.ID, "card.vcf", index.CurrentIndexVersion, sql.NullInt64{}, sql.NullInt64{})
	requireReindexMetadata(t, st, notifications.ID, "notice.xml", index.CurrentIndexVersion, sql.NullInt64{}, sql.NullInt64{})
}

func TestReindexTimeIndexConcurrentWrite(t *testing.T) {
	st := storetest.New(t)
	collection := newCollection(t, st, "alice")
	oldData := reindexEvent("race", "20260301T100000Z", "20260301T110000Z", "")
	newData := reindexEvent("race", "20260401T120000Z", "20260401T130000Z", "")
	parsed, bad := index.Calendar(newData, []string{"VEVENT"})
	if bad != "" {
		t.Fatal(bad)
	}
	original := putReindexObject(t, st, collection, "race.ics", oldData, 1, reindexBound(1), reindexBound(2))
	for iteration := 0; iteration < 12; iteration++ {
		if _, err := st.DB.Exec(`UPDATE objects SET data = ?, etag = 'old', first_occ = 1, last_occ = 2, time_index_version = 1 WHERE id = ?`, oldData, original.ID); err != nil {
			t.Fatal(err)
		}
		start := make(chan struct{})
		errs := make(chan error, 3)
		var wg sync.WaitGroup
		for range 2 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_, _, err := st.ReindexTimeIndexBatch(context.Background(), 0, 10)
				errs <- err
			}()
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := st.PutObject(store.Object{
				CollectionID: collection.ID, URI: original.URI, UID: parsed.UID, ETag: "new", Data: newData, Component: parsed.Component,
				FirstOcc: parsed.First, LastOcc: parsed.Last, TimeIndexVersion: parsed.TimeIndexVersion,
			}, store.PutCond{})
			errs <- err
		}()
		close(start)
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatal(err)
			}
		}
		object, err := st.GetObject(collection.ID, original.URI)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(object.Data, newData) || object.ETag != "new" || object.TimeIndexVersion != index.CurrentIndexVersion || object.FirstOcc != parsed.First || object.LastOcc != parsed.Last {
			t.Fatalf("iteration %d: concurrent reindex overwrote writer: %+v", iteration, object)
		}
	}
}

// TestReindexTimeIndexEmbeddedZoneBounds proves the WP10.5 index integration:
// an object whose embedded custom zone was unknown under the previous index
// version (NULL bounds) is reindexed by backfill to the current version with
// authoritative bounds derived from the embedded observances, and the stale
// version-mismatch row remains a query candidate in the meantime.
func TestReindexTimeIndexEmbeddedZoneBounds(t *testing.T) {
	st := storetest.New(t)
	collection := newCollection(t, st, "alice")
	zone := "BEGIN:VTIMEZONE\r\nTZID:Custom/DST\r\n" +
		"BEGIN:DAYLIGHT\r\nDTSTART:20000312T020000\r\nTZOFFSETFROM:-0500\r\nTZOFFSETTO:-0400\r\nRRULE:FREQ=YEARLY;BYMONTH=3;BYDAY=2SU\r\nEND:DAYLIGHT\r\n" +
		"BEGIN:STANDARD\r\nDTSTART:20001105T020000\r\nTZOFFSETFROM:-0400\r\nTZOFFSETTO:-0500\r\nRRULE:FREQ=YEARLY;BYMONTH=11;BYDAY=1SU\r\nEND:STANDARD\r\n" +
		"END:VTIMEZONE\r\n"
	event := "BEGIN:VEVENT\r\nUID:embedded\r\nDTSTAMP:20260101T000000Z\r\n" +
		"DTSTART;TZID=Custom/DST:20260307T090000\r\nDTEND;TZID=Custom/DST:20260307T100000\r\n" +
		"RRULE:FREQ=DAILY;COUNT=4\r\nEND:VEVENT\r\n"
	data := []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\n" + zone + event + "END:VCALENDAR\r\n")

	// Current semantics evaluate the embedded rules: 03-07 is standard
	// (-0500), 03-08..10 are daylight (-0400).
	wantFirst := reindexBound(time.Date(2026, 3, 7, 14, 0, 0, 0, time.UTC).Unix())
	wantLast := reindexBound(time.Date(2026, 3, 10, 14, 0, 0, 0, time.UTC).Unix())
	parsed, bad := index.Calendar(data, []string{"VEVENT"})
	if bad != "" {
		t.Fatal(bad)
	}
	if parsed.First != wantFirst || parsed.Last != wantLast {
		t.Fatalf("embedded bounds = %+v/%+v, want %+v/%+v", parsed.First, parsed.Last, wantFirst, wantLast)
	}

	// Simulate a row written under the previous index version, when the custom
	// zone was unknown and the bounds were NULL.
	const oldVersion = 2
	object := putReindexObject(t, st, collection, "embedded.ics", data, oldVersion, sql.NullInt64{}, sql.NullInt64{})
	requireReindexMetadata(t, st, collection.ID, object.URI, oldVersion, sql.NullInt64{}, sql.NullInt64{})

	// The version-mismatch row remains a candidate for a window that only the
	// embedded-zone bounds would satisfy.
	from, to := wantFirst.Int64, wantLast.Int64
	objects, err := st.QueryObjects(collection.ID, "VEVENT", &from, &to)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, o := range objects {
		if o.URI == object.URI {
			found = true
		}
	}
	if !found {
		t.Fatal("version-mismatch embedded-zone row was not a query candidate")
	}

	// Backfill reindexes the stale row to the current version with the
	// embedded-zone bounds.
	runReindexPass(t, st, 10)
	requireReindexMetadata(t, st, collection.ID, object.URI, index.CurrentIndexVersion, wantFirst, wantLast)
}

func TestRunTimeIndexReindexerStartsAndStops(t *testing.T) {
	st := storetest.New(t)
	collection := newCollection(t, st, "alice")
	putReindexObject(t, st, collection, "background.ics", reindexEvent("background", "20260301T100000Z", "20260301T110000Z", ""), 1, reindexBound(1), reindexBound(2))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		st.RunTimeIndexReindexer(ctx)
		close(done)
	}()
	deadline := time.Now().Add(10 * time.Second)
	for {
		object, err := st.GetObject(collection.ID, "background.ics")
		if err != nil {
			t.Fatal(err)
		}
		if object.TimeIndexVersion == index.CurrentIndexVersion {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("background reindex did not finish: %+v", object)
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("background reindexer did not stop")
	}
	first := reindexBound(time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC).Unix())
	last := reindexBound(time.Date(2026, 3, 1, 11, 0, 0, 0, time.UTC).Unix())
	requireReindexMetadata(t, st, collection.ID, "background.ics", index.CurrentIndexVersion, first, last)
}
