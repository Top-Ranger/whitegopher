package dav_test

import (
	"strings"
	"testing"
	"time"
)

func TestNotificationCopyMovePreservesTypeAndData(t *testing.T) {
	e := newSchedEnv(t, nil)
	a, b := e.alice, e.bob
	st, body, _ := a.req("PUT", "/dav/calendars/alice/main/ev.ics", invite("ev", "Standup", "0", ""))
	expect(t, st, 201, body)
	st, body, _ = a.req("POST", "/dav/calendars/alice/main/", shareBody("set", "mailto:bob@example.com", "<CS:read-write/>"), "Content-Type", "application/xml")
	expect(t, st, 200, body)
	const collection = "/dav/calendars/bob/notification/"
	notes := `<propfind xmlns="DAV:" xmlns:cs="http://calendarserver.org/ns/"><prop><cs:notificationtype/></prop></propfind>`
	st, body, _ = b.req("PROPFIND", collection, notes, "Depth", "1")
	expect(t, st, 207, body)
	uris := notificationURIs(body)
	if len(uris) != 1 {
		t.Fatalf("notifications: %v", uris)
	}
	bobUser, err := e.st.UserByName("bob")
	if err != nil {
		t.Fatal(err)
	}
	notesCollection, err := e.st.Notifications(bobUser.ID)
	if err != nil {
		t.Fatal(err)
	}
	sourceURI := strings.TrimPrefix(uris[0], collection)
	requireDAVTimeIndex(t, e.st, notesCollection.ID, sourceURI, time.Time{}, time.Time{})
	if _, err := e.st.DB.Exec(`UPDATE objects SET time_index_version = 1, first_occ = 1, last_occ = 2 WHERE collection_id = ? AND uri = ?`, notesCollection.ID, sourceURI); err != nil {
		t.Fatal(err)
	}
	_, original, _ := b.req("GET", uris[0], "")
	copyPath := collection + "copy.xml"
	st, body, _ = b.req("COPY", uris[0], "", "Destination", copyPath)
	expect(t, st, 201, body)
	requireDAVTimeIndex(t, e.st, notesCollection.ID, "copy.xml", time.Time{}, time.Time{})
	_, copied, _ := b.req("GET", copyPath, "")
	if copied != original {
		t.Fatalf("COPY changed notification data\noriginal:\n%s\ncopy:\n%s", original, copied)
	}
	_, body, _ = b.req("PROPFIND", copyPath, notes, "Depth", "0")
	has(t, body, `<S:invite-notification shared-type="calendar"/>`)
	movePath := collection + "moved.xml"
	if _, err := e.st.DB.Exec(`UPDATE objects SET time_index_version = 1, first_occ = 3, last_occ = 4 WHERE collection_id = ? AND uri = ?`, notesCollection.ID, "copy.xml"); err != nil {
		t.Fatal(err)
	}
	st, body, _ = b.req("MOVE", copyPath, "", "Destination", movePath)
	expect(t, st, 201, body)
	requireDAVTimeIndex(t, e.st, notesCollection.ID, "moved.xml", time.Time{}, time.Time{})
	st, body, _ = b.req("GET", copyPath, "")
	expect(t, st, 404, body)
	_, moved, _ := b.req("GET", movePath, "")
	if moved != original {
		t.Fatalf("MOVE changed notification data")
	}
	st, body, _ = b.req("GET", uris[0], "")
	expect(t, st, 200, body)
	st, body, _ = b.req("COPY", uris[0], "", "Destination", "/dav/calendars/bob/main/not-allowed.xml")
	expect(t, st, 403, body)
}
