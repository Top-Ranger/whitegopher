package dav_test

import (
	"strings"
	"testing"
	"time"

	"github.com/Top-Ranger/whitegopher/internal/index"
	"github.com/Top-Ranger/whitegopher/internal/store"
)

func requireDAVTimeIndex(t *testing.T, st *store.Store, collectionID int64, uri string, first, last time.Time) store.Object {
	t.Helper()
	object, err := st.GetObject(collectionID, uri)
	if err != nil {
		t.Fatal(err)
	}
	if object.TimeIndexVersion != index.CurrentIndexVersion {
		t.Fatalf("%s: version = %d, want %d", uri, object.TimeIndexVersion, index.CurrentIndexVersion)
	}
	if object.FirstOcc.Valid == first.IsZero() || (!first.IsZero() && object.FirstOcc.Int64 != first.Unix()) {
		t.Fatalf("%s: first = %+v, want %v", uri, object.FirstOcc, first)
	}
	if object.LastOcc.Valid == last.IsZero() || (!last.IsZero() && object.LastOcc.Int64 != last.Unix()) {
		t.Fatalf("%s: last = %+v, want %v", uri, object.LastOcc, last)
	}
	return object
}

func TestDAVObjectWritesTimeIndexMetadata(t *testing.T) {
	e := newSchedEnv(t, nil)
	a := e.alice
	st, body, _ := a.req("PUT", "/dav/calendars/alice/main/ev1.ics", ics)
	expect(t, st, 201, body)
	aliceUser, err := e.st.UserByName("alice")
	if err != nil {
		t.Fatal(err)
	}
	main, err := e.st.GetCollection(aliceUser.ID, store.KindCalendar, "main")
	if err != nil {
		t.Fatal(err)
	}
	first := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	last := first.Add(time.Hour)
	requireDAVTimeIndex(t, e.st, main.ID, "ev1.ics", first, last)

	floating := strings.NewReplacer(
		"UID:ev1", "UID:floating",
		"DTSTART:20260301T100000Z", "DTSTART:20260301T100000",
		"DTEND:20260301T110000Z", "DTEND:20260301T110000").Replace(ics)
	st, body, _ = a.req("PUT", "/dav/calendars/alice/main/floating.ics", floating)
	expect(t, st, 201, body)
	requireDAVTimeIndex(t, e.st, main.ID, "floating.ics", time.Time{}, time.Time{})

	st, body, _ = a.req("MKCALENDAR", "/dav/calendars/alice/archive/", "")
	expect(t, st, 201, body)
	archive, err := e.st.GetCollection(aliceUser.ID, store.KindCalendar, "archive")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.DB.Exec(`UPDATE objects SET time_index_version = 1, first_occ = 1, last_occ = 2 WHERE collection_id = ? AND uri = ?`, main.ID, "ev1.ics"); err != nil {
		t.Fatal(err)
	}
	st, body, _ = a.req("COPY", "/dav/calendars/alice/main/ev1.ics", "", "Destination", e.url+"/dav/calendars/alice/archive/copy.ics")
	expect(t, st, 201, body)
	requireDAVTimeIndex(t, e.st, archive.ID, "copy.ics", first, last)
	source, err := e.st.GetObject(main.ID, "ev1.ics")
	if err != nil || source.TimeIndexVersion != 1 || source.FirstOcc.Int64 != 1 || source.LastOcc.Int64 != 2 {
		t.Fatalf("COPY changed source metadata: %+v, %v", source, err)
	}

	if _, err := e.st.DB.Exec(`UPDATE objects SET time_index_version = 1, first_occ = 3, last_occ = 4 WHERE collection_id = ? AND uri = ?`, archive.ID, "copy.ics"); err != nil {
		t.Fatal(err)
	}
	st, body, _ = a.req("MOVE", "/dav/calendars/alice/archive/copy.ics", "", "Destination", e.url+"/dav/calendars/alice/archive/moved.ics")
	expect(t, st, 201, body)
	requireDAVTimeIndex(t, e.st, archive.ID, "moved.ics", first, last)

	st, body, _ = a.req("PUT", "/dav/calendars/alice/main/meet.ics", invite("meet", "Planning", "0", "", bobAtt))
	expect(t, st, 201, body)
	meeting := requireDAVTimeIndex(t, e.st, main.ID, "meet.ics",
		time.Date(2026, 3, 10, 10, 0, 0, 0, time.UTC),
		time.Date(2026, 3, 10, 11, 0, 0, 0, time.UTC))
	if !strings.Contains(string(meeting.Data), "SCHEDULE-STATUS") {
		t.Fatalf("test did not exercise the scheduling rewrite: %s", meeting.Data)
	}
}
