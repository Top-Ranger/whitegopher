package dav_test

import (
	"fmt"
	"strings"
	"testing"
)

func TestPublicLinks(t *testing.T) {
	e := newSchedEnv(t, nil)
	a := e.alice
	tzEvent := func(uid string) string {
		return "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VTIMEZONE\r\nTZID:Europe/Berlin\r\nBEGIN:STANDARD\r\nDTSTART:19701025T030000\r\nTZOFFSETFROM:+0200\r\nTZOFFSETTO:+0100\r\nEND:STANDARD\r\nEND:VTIMEZONE\r\n" +
			"BEGIN:VEVENT\r\nUID:" + uid + "\r\nDTSTAMP:20260101T000000Z\r\nDTSTART;TZID=Europe/Berlin:20260310T100000\r\nDTEND;TZID=Europe/Berlin:20260310T110000\r\nSUMMARY:" + uid + "\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	}
	for _, uid := range []string{"one", "two"} {
		st, body, _ := a.req("PUT", "/dav/calendars/alice/main/"+uid+".ics", tzEvent(uid))
		expect(t, st, 201, body)
	}
	st, body, _ := a.req("MKCOL", "/dav/addressbooks/alice/people/", `<D:mkcol xmlns:D="DAV:" xmlns:A="urn:ietf:params:xml:ns:carddav"><D:set><D:prop><D:resourcetype><D:collection/><A:addressbook/></D:resourcetype></D:prop></D:set></D:mkcol>`)
	expect(t, st, 201, body)
	st, body, _ = a.req("PUT", "/dav/addressbooks/alice/people/bob.vcf", "BEGIN:VCARD\r\nVERSION:3.0\r\nFN:Bob B\r\nN:B;Bob;;;\r\nUID:bob\r\nEND:VCARD\r\n")
	expect(t, st, 201, body)

	alice, _ := e.st.UserByName("alice")
	cal, _ := e.st.GetCollection(alice.ID, "calendar", "main")
	book, _ := e.st.GetCollection(alice.ID, "addressbook", "people")
	anon := who{t, e.url, "", ""}
	get := func(path string, hdr ...string) (int, string, map[string][]string) {
		return anon.req("GET", path, "", hdr...)
	}

	// No link, no access.
	st, _, _ = get("/public/" + strings.Repeat("a", 32) + ".ics")
	expect(t, st, 404, "")

	tok, err := e.st.NewPublicLink(cal.ID)
	if err != nil {
		t.Fatal(err)
	}
	st, feed, h := get("/public/" + tok + ".ics")
	expect(t, st, 200, feed)
	if !strings.HasPrefix(h["Content-Type"][0], "text/calendar") {
		t.Fatal(h["Content-Type"])
	}
	if got := strings.Join(h["X-Content-Type-Options"], ","); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options: %q", got)
	}
	if got := strings.Join(h["Content-Security-Policy"], ","); got == "" {
		t.Fatal("missing Content-Security-Policy")
	}
	if got := strings.Join(h["Referrer-Policy"], ","); got != "no-referrer" {
		t.Fatalf("Referrer-Policy: %q", got)
	}
	if got := strings.Join(h["Cache-Control"], ","); got != "no-cache" {
		t.Fatalf("Cache-Control: %q", got)
	}
	feed = unfold(feed)
	has(t, feed, "X-WR-CALNAME:main", "SUMMARY:one", "SUMMARY:two", "TZID=Europe/Berlin:20260310T100000")
	if strings.Count(feed, "BEGIN:VCALENDAR") != 1 || strings.Count(feed, "BEGIN:VTIMEZONE") != 1 {
		t.Fatalf("not merged into one calendar with one zone:\n%s", feed)
	}
	// The extension is optional, but must match the kind.
	st, _, _ = get("/public/" + tok)
	expect(t, st, 200, "")
	st, _, _ = get("/public/" + tok + ".vcf")
	expect(t, st, 404, "")

	// Conditional requests.
	etag := h["Etag"][0]
	st, _, _ = get("/public/"+tok+".ics", "If-None-Match", etag)
	expect(t, st, 304, "")
	// If-None-Match uses weak comparison, so W/ validators and lists match too.
	st, _, _ = get("/public/"+tok+".ics", "If-None-Match", "W/"+etag)
	expect(t, st, 304, "")
	st, _, _ = get("/public/"+tok+".ics", "If-None-Match", `"other", W/`+etag)
	expect(t, st, 304, "")
	st, feed, _ = get("/public/"+tok+".ics", "If-None-Match", `W/"other"`)
	expect(t, st, 200, feed)
	a.req("PUT", "/dav/calendars/alice/main/three.ics", tzEvent("three"))
	st, feed, _ = get("/public/"+tok+".ics", "If-None-Match", etag)
	expect(t, st, 200, feed)
	has(t, feed, "SUMMARY:three")

	// Address books come out as one vCard file.
	btok, _ := e.st.NewPublicLink(book.ID)
	st, vcf, h := get("/public/" + btok + ".vcf")
	expect(t, st, 200, vcf)
	has(t, vcf, "FN:Bob B")
	if !strings.HasPrefix(h["Content-Type"][0], "text/vcard") {
		t.Fatal(h["Content-Type"])
	}

	// A new address replaces the old one; turning it off ends access.
	tok2, _ := e.st.NewPublicLink(cal.ID)
	if tok2 == tok {
		t.Fatal("token not renewed")
	}
	st, _, _ = get("/public/" + tok + ".ics")
	expect(t, st, 404, "")
	st, _, _ = get("/public/" + tok2 + ".ics")
	expect(t, st, 200, "")
	e.st.DeletePublicLink(cal.ID)
	st, _, _ = get("/public/" + tok2 + ".ics")
	expect(t, st, 404, "")

	// Guessing is slowed down; every guess counts, even malformed shapes.
	limited := false
	for i := 0; i < 40 && !limited; i++ {
		guess := fmt.Sprintf("bbbbb-bbbbb-bbbbb-bbbbb-b%04x", i)
		if i%2 == 0 {
			guess = "not-a-token"
		}
		st, _, _ = get("/public/" + guess + ".ics")
		limited = st == 429
	}
	if !limited {
		t.Fatal("token guessing is not rate limited")
	}
}

func TestPublicFeedCache(t *testing.T) {
	e := newSchedEnv(t, nil)
	a := e.alice
	ev := func(uid, summary string) string {
		return "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VEVENT\r\nUID:" + uid +
			"\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260310T100000Z\r\nDTEND:20260310T110000Z\r\nSUMMARY:" +
			summary + "\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	}
	st, body, _ := a.req("PUT", "/dav/calendars/alice/main/one.ics", ev("one", "one"))
	expect(t, st, 201, body)
	alice, _ := e.st.UserByName("alice")
	cal, _ := e.st.GetCollection(alice.ID, "calendar", "main")
	tok, err := e.st.NewPublicLink(cal.ID)
	if err != nil {
		t.Fatal(err)
	}
	anon := who{t, e.url, "", ""}
	cacheRows := func() int {
		t.Helper()
		var n int
		if err := e.st.DB.QueryRow(`SELECT count(*) FROM public_cache WHERE collection_id = ?`, cal.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	st, feed, _ := anon.req("GET", "/public/"+tok+".ics", "")
	expect(t, st, 200, feed)
	has(t, unfold(feed), "SUMMARY:one")
	if cacheRows() != 1 {
		t.Fatal("feed was not cached on access")
	}

	// A direct data change that does not bump the sync sequence still serves
	// the cached rendering.
	if _, err := e.st.DB.Exec(`UPDATE objects SET data = ? WHERE collection_id = ? AND uri = 'one.ics'`,
		[]byte(ev("one", "changed")), cal.ID); err != nil {
		t.Fatal(err)
	}
	st, feed, _ = anon.req("GET", "/public/"+tok+".ics", "")
	expect(t, st, 200, feed)
	has(t, unfold(feed), "SUMMARY:one")
	if strings.Contains(feed, "SUMMARY:changed") {
		t.Fatal("stale cache key: feed regenerated without a sync-sequence change")
	}

	// A real change bumps the sequence, invalidates the cache and is served.
	st, body, _ = a.req("PUT", "/dav/calendars/alice/main/two.ics", ev("two", "two"))
	expect(t, st, 201, body)
	st, feed, _ = anon.req("GET", "/public/"+tok+".ics", "")
	expect(t, st, 200, feed)
	// The direct DB edit above is real data: the re-render picks it up.
	has(t, unfold(feed), "SUMMARY:changed", "SUMMARY:two")
	if cacheRows() != 1 {
		t.Fatal("cache did not replace the outdated rendering")
	}

	// Turning the link off drops the cached copy.
	if err := e.st.DeletePublicLink(cal.ID); err != nil {
		t.Fatal(err)
	}
	if cacheRows() != 0 {
		t.Fatal("cache survived DeletePublicLink")
	}
}
