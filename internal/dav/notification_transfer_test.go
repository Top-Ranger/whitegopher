package dav_test

import (
	"testing"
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
	_, original, _ := b.req("GET", uris[0], "")
	copyPath := collection + "copy.xml"
	st, body, _ = b.req("COPY", uris[0], "", "Destination", copyPath)
	expect(t, st, 201, body)
	_, copied, _ := b.req("GET", copyPath, "")
	if copied != original {
		t.Fatalf("COPY changed notification data\noriginal:\n%s\ncopy:\n%s", original, copied)
	}
	_, body, _ = b.req("PROPFIND", copyPath, notes, "Depth", "0")
	has(t, body, `<S:invite-notification shared-type="calendar"/>`)
	movePath := collection + "moved.xml"
	st, body, _ = b.req("MOVE", copyPath, "", "Destination", movePath)
	expect(t, st, 201, body)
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
