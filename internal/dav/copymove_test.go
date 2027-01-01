package dav_test

import (
	"strings"
	"testing"
)

func TestCopyMoveObjects(t *testing.T) {
	c := &client{t, newServer(t).URL}
	mkcal := `<c:mkcalendar xmlns:c="urn:ietf:params:xml:ns:caldav" xmlns:d="DAV:" xmlns:i="http://apple.com/ns/ical/"><d:set><d:prop>
		<d:displayname>Src</d:displayname>
		<c:supported-calendar-component-set><c:comp name="VEVENT"/></c:supported-calendar-component-set></d:prop></d:set></c:mkcalendar>`
	st, b, _ := c.req("MKCALENDAR", "/dav/calendars/alice/src/", mkcal)
	expect(t, st, 201, b)
	st, b, _ = c.req("MKCALENDAR", "/dav/calendars/alice/dst/", mkcal)
	expect(t, st, 201, b)
	st, b, _ = c.req("PUT", "/dav/calendars/alice/src/ev1.ics", ics)
	expect(t, st, 201, b)

	// COPY to a new URI in another collection: 201 Created.
	st, b, _ = c.req("COPY", "/dav/calendars/alice/src/ev1.ics", "",
		"Destination", c.url+"/dav/calendars/alice/dst/copy1.ics")
	expect(t, st, 201, b)
	st, b, _ = c.req("GET", "/dav/calendars/alice/dst/copy1.ics", "")
	expect(t, st, 200, b)
	if !strings.Contains(b, "UID:ev1") {
		t.Fatal(b)
	}
	// Source still exists after COPY.
	st, b, _ = c.req("GET", "/dav/calendars/alice/src/ev1.ics", "")
	expect(t, st, 200, b)

	// COPY onto an existing destination without Overwrite: F -> 412.
	st, b, _ = c.req("COPY", "/dav/calendars/alice/src/ev1.ics", "",
		"Destination", c.url+"/dav/calendars/alice/dst/copy1.ics", "Overwrite", "F")
	expect(t, st, 412, b)

	// COPY with Overwrite: T onto existing -> 204.
	st, b, _ = c.req("COPY", "/dav/calendars/alice/src/ev1.ics", "",
		"Destination", c.url+"/dav/calendars/alice/dst/copy1.ics", "Overwrite", "T")
	expect(t, st, 204, b)

	// MOVE to a new URI in a different collection (dst already has UID
	// ev1 from the COPY above, so use a fresh source with a different UID).
	ics2 := strings.Replace(ics, "UID:ev1", "UID:ev2", 1)
	st, b, _ = c.req("PUT", "/dav/calendars/alice/src/ev2.ics", ics2)
	expect(t, st, 201, b)
	st, b, _ = c.req("MOVE", "/dav/calendars/alice/src/ev2.ics", "",
		"Destination", c.url+"/dav/calendars/alice/dst/moved.ics")
	expect(t, st, 201, b)
	st, b, _ = c.req("GET", "/dav/calendars/alice/src/ev2.ics", "")
	expect(t, st, 404, b)
	st, b, _ = c.req("GET", "/dav/calendars/alice/dst/moved.ics", "")
	expect(t, st, 200, b)

	// Missing Destination header -> 400.
	ics3 := strings.Replace(ics, "UID:ev1", "UID:ev3", 1)
	st, b, _ = c.req("PUT", "/dav/calendars/alice/src/ev3.ics", ics3)
	expect(t, st, 201, b)
	st, b, _ = c.req("COPY", "/dav/calendars/alice/src/ev3.ics", "")
	expect(t, st, 400, b)

	// Same source and destination -> 403 (RFC 4918 9.9.4).
	st, b, _ = c.req("COPY", "/dav/calendars/alice/src/ev3.ics", "",
		"Destination", c.url+"/dav/calendars/alice/src/ev3.ics")
	expect(t, st, 403, b)

	// Destination outside this user's tree -> 403.
	st, b, _ = c.req("COPY", "/dav/calendars/alice/src/ev3.ics", "",
		"Destination", c.url+"/dav/calendars/bob/cal/x.ics")
	expect(t, st, 403, b)

	// Destination on another origin -> 400.
	st, b, _ = c.req("COPY", "/dav/calendars/alice/src/ev3.ics", "",
		"Destination", "http://evil.example.com/dav/calendars/alice/dst/x.ics")
	expect(t, st, 400, b)

	st, b, _ = c.req("COPY", "/dav/calendars/alice/src/", "",
		"Destination", c.url+"/dav/calendars/alice/dst2/")
	expect(t, st, 201, b)
	st, b, _ = c.req("GET", "/dav/calendars/alice/dst2/ev3.ics", "")
	expect(t, st, 200, b)
	st, b, _ = c.req("GET", "/dav/calendars/alice/src/ev3.ics", "")
	expect(t, st, 200, b)

	// Cross-kind destination: calendar event into an address book -> 403.
	st, b, _ = c.req("MKCOL", "/dav/addressbooks/alice/ab/", `<mkcol xmlns="DAV:" xmlns:c="urn:ietf:params:xml:ns:carddav"><set><prop>
		<resourcetype><collection/><c:addressbook/></resourcetype>
		<displayname>AB</displayname></prop></set></mkcol>`)
	expect(t, st, 201, b)
	st, b, _ = c.req("COPY", "/dav/calendars/alice/src/ev3.ics", "",
		"Destination", c.url+"/dav/addressbooks/alice/ab/ev.ics")
	expect(t, st, 403, b)

	// MOVE with If-Match on stale etag -> 412.
	st, b, _ = c.req("MOVE", "/dav/calendars/alice/src/ev3.ics", "",
		"Destination", c.url+"/dav/calendars/alice/dst/ev3moved.ics", "If-Match", `"stale"`)
	expect(t, st, 412, b)
}

func TestCopyMoveAddressBook(t *testing.T) {
	c := &client{t, newServer(t).URL}
	mkab := `<mkcol xmlns="DAV:" xmlns:c="urn:ietf:params:xml:ns:carddav"><set><prop>
		<resourcetype><collection/><c:addressbook/></resourcetype>
		<displayname>AB1</displayname></prop></set></mkcol>`
	st, b, _ := c.req("MKCOL", "/dav/addressbooks/alice/ab1/", mkab)
	expect(t, st, 201, b)
	st, b, _ = c.req("MKCOL", "/dav/addressbooks/alice/ab2/", mkab)
	expect(t, st, 201, b)
	st, b, _ = c.req("PUT", "/dav/addressbooks/alice/ab1/c1.vcf", vcf, "Content-Type", "text/vcard")
	expect(t, st, 201, b)

	// COPY a vCard to another address book.
	st, b, _ = c.req("COPY", "/dav/addressbooks/alice/ab1/c1.vcf", "",
		"Destination", c.url+"/dav/addressbooks/alice/ab2/c2.vcf")
	expect(t, st, 201, b)
	st, b, _ = c.req("GET", "/dav/addressbooks/alice/ab2/c2.vcf", "")
	expect(t, st, 200, b)
	if !strings.Contains(b, "UID:c1") {
		t.Fatal(b)
	}

	// Card into a calendar -> 403.
	st, b, _ = c.req("MKCALENDAR", "/dav/calendars/alice/cal/", "")
	expect(t, st, 201, b)
	st, b, _ = c.req("COPY", "/dav/addressbooks/alice/ab1/c1.vcf", "",
		"Destination", c.url+"/dav/calendars/alice/cal/c1.vcf")
	expect(t, st, 403, b)
	st, b, _ = c.req("COPY", "/dav/addressbooks/alice/ab1/", "",
		"Destination", c.url+"/dav/addressbooks/alice/abcopy/", "Depth", "0")
	expect(t, st, 201, b)
	st, b, _ = c.req("GET", "/dav/addressbooks/alice/abcopy/c1.vcf", "")
	expect(t, st, 404, b)
	st, b, _ = c.req("MOVE", "/dav/addressbooks/alice/abcopy/", "",
		"Destination", c.url+"/dav/addressbooks/alice/abmoved/")
	expect(t, st, 201, b)
	st, b, _ = c.req("GET", "/dav/addressbooks/alice/abmoved/c1.vcf", "")
	expect(t, st, 404, b)
	st, b, _ = c.req("COPY", "/dav/addressbooks/alice/ab1/", "",
		"Destination", c.url+"/dav/addressbooks/alice/abfull/", "Depth", "infinity")
	expect(t, st, 201, b)
	st, b, _ = c.req("GET", "/dav/addressbooks/alice/abfull/c1.vcf", "")
	expect(t, st, 200, b)
}

func TestCopyMoveScheduleTag(t *testing.T) {
	e := newSchedEnv(t, nil)
	a := e.alice
	st, b, _ := a.req("MKCALENDAR", "/dav/calendars/alice/other/", "")
	expect(t, st, 201, b)
	src := "/dav/calendars/alice/main/meet.ics"
	st, body, h := a.req("PUT", src, invite("cpymv", "Planning", "0", "", bobAtt))
	expect(t, st, 201, body)
	tag1 := tagOf(h)
	if tag1 == "" {
		t.Fatal("no Schedule-Tag on a new scheduling object")
	}
	dst := a.url + "/dav/calendars/alice/other/copy.ics"

	// RFC 6638 3.2.10: If-Schedule-Tag-Match guards COPY and MOVE too.
	st, body, _ = a.req("COPY", src, "", "Destination", dst, "If-Schedule-Tag-Match", `"stale"`)
	expect(t, st, 412, body)
	st, body, _ = a.req("GET", "/dav/calendars/alice/other/copy.ics", "")
	expect(t, st, 404, body)
	st, body, _ = a.req("MOVE", src, "", "Destination", dst, "If-Schedule-Tag-Match", `"stale"`)
	expect(t, st, 412, body)
	st, body, h = a.req("GET", src, "")
	expect(t, st, 200, body)
	if tagOf(h) != tag1 {
		t.Fatalf("stale COPY/MOVE changed the source tag: %q -> %q", tag1, tagOf(h))
	}

	// A cross-collection COPY succeeds; the copy is a new scheduling object
	// resource and gets its own tag (RFC 6638 3.2.10).
	st, body, h = a.req("COPY", src, "", "Destination", dst)
	expect(t, st, 201, body)
	tag2 := tagOf(h)
	if tag2 == "" || tag2 == tag1 {
		t.Fatalf("COPY did not mint a fresh tag: %q -> %q", tag1, tag2)
	}
	st, body, h = a.req("GET", "/dav/calendars/alice/other/copy.ics", "")
	expect(t, st, 200, body)
	if tagOf(h) != tag2 {
		t.Fatalf("GET tag %q, COPY response tag %q", tagOf(h), tag2)
	}

	// COPY within one collection keeps the UID in use by the source, which
	// fails no-uid-conflict (RFC 4791 5.3.2.1).
	st, body, _ = a.req("COPY", src, "", "Destination", a.url+"/dav/calendars/alice/main/dup.ics")
	expect(t, st, 409, body)
	has(t, body, "no-uid-conflict")

	// MOVE within one collection renames the object: the source URI stops
	// existing, so it must not count as a UID conflict.
	renamed := "/dav/calendars/alice/other/renamed.ics"
	st, body, h = a.req("MOVE", "/dav/calendars/alice/other/copy.ics", "", "Destination", a.url+renamed)
	expect(t, st, 201, body)
	tag3 := tagOf(h)
	if tag3 == "" || tag3 == tag2 {
		t.Fatalf("MOVE did not mint a fresh tag: %q -> %q", tag2, tag3)
	}
	st, body, _ = a.req("GET", "/dav/calendars/alice/other/copy.ics", "")
	expect(t, st, 404, body)
	st, body, h = a.req("GET", renamed, "")
	expect(t, st, 200, body)
	if tagOf(h) != tag3 {
		t.Fatalf("GET tag %q, MOVE response tag %q", tagOf(h), tag3)
	}

	// Overwriting an existing object that has a different UID fails
	// no-uid-conflict, and neither side changes.
	existing := "/dav/calendars/alice/other/existing.ics"
	st, body, _ = a.req("PUT", existing, event("other-uid", "Other", "20260310T100000Z", "20260310T110000Z", ""))
	expect(t, st, 201, body)
	st, body, _ = a.req("MOVE", src, "", "Destination", a.url+existing)
	expect(t, st, 409, body)
	has(t, body, "no-uid-conflict")
	st, body, _ = a.req("GET", existing, "")
	expect(t, st, 200, body)
	has(t, body, "UID:other-uid")
	st, body, _ = a.req("GET", src, "")
	expect(t, st, 200, body)
}

func TestCopyMoveFlatCollections(t *testing.T) {
	c := &client{t, newServer(t).URL}
	st, b, _ := c.req("MKCALENDAR", "/dav/calendars/alice/source/", `<c:mkcalendar xmlns:c="urn:ietf:params:xml:ns:caldav" xmlns:d="DAV:"><d:set><d:prop><d:displayname>Source name</d:displayname><c:supported-calendar-component-set><c:comp name="VEVENT"/></c:supported-calendar-component-set></d:prop></d:set></c:mkcalendar>`)
	expect(t, st, 201, b)
	st, b, _ = c.req("PUT", "/dav/calendars/alice/source/one.ics", event("one", "first", "20260301T120000Z", "20260301T130000Z", ""))
	expect(t, st, 201, b)
	sourceToken := syncTokenOf(t, c, "/dav/calendars/alice/source/")
	assertCurrentSync := func(path string) {
		t.Helper()
		token := syncTokenOf(t, c, path)
		body := `<d:sync-collection xmlns:d="DAV:"><d:sync-token>` + token + `</d:sync-token><d:sync-level>1</d:sync-level><d:prop><d:getetag/></d:prop></d:sync-collection>`
		st, b, _ := c.req("REPORT", path, body, "Depth", "0")
		expect(t, st, 207, b)
		lacks(t, b, ".ics")
	}

	st, b, _ = c.req("COPY", "/dav/calendars/alice/source/", "", "Destination", c.url+"/dav/calendars/alice/copy/", "Depth", "0")
	expect(t, st, 201, b)
	if after := syncTokenOf(t, c, "/dav/calendars/alice/source/"); after != sourceToken {
		t.Fatalf("COPY changed source token %q -> %q", sourceToken, after)
	}
	if destinationToken := syncTokenOf(t, c, "/dav/calendars/alice/copy/"); destinationToken == sourceToken {
		t.Fatalf("COPY reused source collection token %q", sourceToken)
	}
	st, b, _ = c.req("GET", "/dav/calendars/alice/copy/one.ics", "")
	expect(t, st, 404, b)
	st, b, _ = c.req("PROPFIND", "/dav/calendars/alice/copy/", `<d:propfind xmlns:d="DAV:"><d:prop><d:displayname/></d:prop></d:propfind>`, "Depth", "0")
	expect(t, st, 207, b)
	has(t, b, "Source name")
	assertCurrentSync("/dav/calendars/alice/copy/")

	st, b, _ = c.req("COPY", "/dav/calendars/alice/source/", "", "Destination", c.url+"/dav/calendars/alice/copy/", "Overwrite", "F")
	expect(t, st, 412, b)
	st, b, _ = c.req("PUT", "/dav/calendars/alice/source/one.ics", event("one", "updated", "20260301T120000Z", "20260301T130000Z", ""))
	expect(t, st, 204, b)
	st, b, _ = c.req("COPY", "/dav/calendars/alice/source/", "", "Destination", c.url+"/dav/calendars/alice/copy/", "Overwrite", "T")
	expect(t, st, 204, b)
	st, b, _ = c.req("GET", "/dav/calendars/alice/copy/one.ics", "")
	expect(t, st, 200, b)
	has(t, b, "updated")

	st, b, _ = c.req("MOVE", "/dav/calendars/alice/source/", "", "Destination", c.url+"/dav/calendars/alice/moved/", "Depth", "infinity")
	expect(t, st, 201, b)
	st, b, _ = c.req("PROPFIND", "/dav/calendars/alice/source/", "", "Depth", "0")
	expect(t, st, 404, b)
	st, b, _ = c.req("GET", "/dav/calendars/alice/moved/one.ics", "")
	expect(t, st, 200, b)
	assertCurrentSync("/dav/calendars/alice/moved/")
	st, b, _ = c.req("MOVE", "/dav/calendars/alice/moved/", "", "Destination", c.url+"/dav/calendars/alice/copy/", "Overwrite", "F")
	expect(t, st, 412, b)
	st, b, _ = c.req("MOVE", "/dav/calendars/alice/moved/", "", "Destination", c.url+"/dav/calendars/alice/copy/", "Overwrite", "T")
	expect(t, st, 204, b)
	st, b, _ = c.req("PROPFIND", "/dav/calendars/alice/moved/", "", "Depth", "0")
	expect(t, st, 404, b)
	assertCurrentSync("/dav/calendars/alice/copy/")

	for _, test := range []struct {
		name        string
		method      string
		path        string
		destination string
		headers     []string
		want        int
	}{
		{name: "missing destination", method: "COPY", path: "/dav/calendars/alice/copy/", want: 400},
		{name: "same collection", method: "COPY", path: "/dav/calendars/alice/copy/", destination: c.url + "/dav/calendars/alice/copy/", want: 403},
		{name: "other origin", method: "COPY", path: "/dav/calendars/alice/copy/", destination: "http://evil.example.com/dav/calendars/alice/other/", want: 400},
		{name: "cross user", method: "COPY", path: "/dav/calendars/alice/copy/", destination: c.url + "/dav/calendars/bob/other/", want: 403},
		{name: "cross kind", method: "COPY", path: "/dav/calendars/alice/copy/", destination: c.url + "/dav/addressbooks/alice/other/", want: 403},
		{name: "invalid slug", method: "COPY", path: "/dav/calendars/alice/copy/", destination: c.url + "/dav/calendars/alice/inbox/", want: 403},
		{name: "copy depth", method: "COPY", path: "/dav/calendars/alice/copy/", destination: c.url + "/dav/calendars/alice/other/", headers: []string{"Depth", "1"}, want: 400},
		{name: "move depth", method: "MOVE", path: "/dav/calendars/alice/copy/", destination: c.url + "/dav/calendars/alice/other/", headers: []string{"Depth", "0"}, want: 400},
		{name: "overwrite", method: "COPY", path: "/dav/calendars/alice/copy/", destination: c.url + "/dav/calendars/alice/other/", headers: []string{"Overwrite", "yes"}, want: 400},
		{name: "special source", method: "COPY", path: "/dav/calendars/alice/inbox/", destination: c.url + "/dav/calendars/alice/other/", want: 403},
	} {
		t.Run(test.name, func(t *testing.T) {
			headers := []string{}
			if test.destination != "" {
				headers = append(headers, "Destination", test.destination)
			}
			headers = append(headers, test.headers...)
			st, b, _ := c.req(test.method, test.path, "", headers...)
			expect(t, st, test.want, b)
		})
	}
}

func TestCopyMoveCollectionScheduleTags(t *testing.T) {
	e := newSchedEnv(t, nil)
	a := e.alice
	source := "/dav/calendars/alice/main/"
	st, body, h := a.req("PUT", source+"one.ics", invite("collection-one", "One", "0", "", bobAtt))
	expect(t, st, 201, body)
	firstTag := tagOf(h)
	if firstTag == "" {
		t.Fatal("missing first schedule tag")
	}
	copyPath := "/dav/calendars/alice/collection-copy/"
	st, body, _ = a.req("COPY", source, "", "Destination", a.url+copyPath, "If-Schedule-Tag-Match", `"stale"`)
	expect(t, st, 412, body)
	st, body, _ = a.req("PROPFIND", copyPath, "", "Depth", "0")
	expect(t, st, 404, body)
	st, body, _ = a.req("COPY", source, "", "Destination", a.url+copyPath, "If-Schedule-Tag-Match", firstTag)
	expect(t, st, 201, body)
	st, body, h = a.req("GET", copyPath+"one.ics", "")
	expect(t, st, 200, body)
	copiedTag := tagOf(h)
	if copiedTag == "" || copiedTag == firstTag {
		t.Fatalf("collection COPY tags %q -> %q", firstTag, copiedTag)
	}
	st, body, h = a.req("GET", source+"one.ics", "")
	expect(t, st, 200, body)
	if tagOf(h) != firstTag {
		t.Fatalf("collection COPY changed source tag %q -> %q", firstTag, tagOf(h))
	}

	st, body, h = a.req("PUT", source+"two.ics", invite("collection-two", "Two", "0", "", bobAtt))
	expect(t, st, 201, body)
	secondTag := tagOf(h)
	movePath := "/dav/calendars/alice/collection-moved/"
	st, body, _ = a.req("MOVE", source, "", "Destination", a.url+movePath, "If-Schedule-Tag-Match", firstTag)
	expect(t, st, 412, body)
	st, body, _ = a.req("PROPFIND", movePath, "", "Depth", "0")
	expect(t, st, 404, body)
	st, body, h = a.req("GET", source+"two.ics", "")
	expect(t, st, 200, body)
	if tagOf(h) != secondTag {
		t.Fatalf("failed collection MOVE changed second tag %q -> %q", secondTag, tagOf(h))
	}
	st, body, _ = a.req("MOVE", source, "", "Destination", a.url+movePath, "If-Schedule-Tag-Match", "*")
	expect(t, st, 201, body)
	st, body, _ = a.req("PROPFIND", source, "", "Depth", "0")
	expect(t, st, 404, body)
	for _, test := range []struct {
		uri    string
		oldTag string
	}{
		{uri: "one.ics", oldTag: firstTag},
		{uri: "two.ics", oldTag: secondTag},
	} {
		st, body, h = a.req("GET", movePath+test.uri, "")
		expect(t, st, 200, body)
		if tag := tagOf(h); tag == "" || tag == test.oldTag {
			t.Errorf("collection MOVE %s tag %q -> %q", test.uri, test.oldTag, tag)
		}
	}
}

func TestCopyMoveCollectionRefusesSharedMounts(t *testing.T) {
	e := newSchedEnv(t, nil)
	a, b := e.alice, e.bob
	st, body, _ := a.req("POST", "/dav/calendars/alice/main/", shareBody("set", "mailto:bob@example.com", "<CS:read-write/>"), "Content-Type", "application/xml")
	expect(t, st, 200, body)
	for _, method := range []string{"COPY", "MOVE"} {
		st, body, _ = b.req(method, "/dav/calendars/bob/main/", "", "Destination", b.url+"/dav/calendars/bob/copy/")
		expect(t, st, 403, body)
	}
	st, body, _ = b.req("POST", "/dav/calendars/bob/bobcal/", shareBody("set", "mailto:alice@example.com", "<CS:read-write/>"), "Content-Type", "application/xml")
	expect(t, st, 200, body)
	st, body, _ = a.req("COPY", "/dav/calendars/alice/main/", "", "Destination", a.url+"/dav/calendars/alice/bobcal/")
	expect(t, st, 403, body)
}
