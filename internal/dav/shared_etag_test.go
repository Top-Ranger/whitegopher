package dav_test

import (
	"strings"
	"testing"
)

// multistatusETag extracts the getetag value of the response block for href
// from a multistatus body, without the surrounding quotes.
func multistatusETag(t *testing.T, body, href string) string {
	t.Helper()
	for _, block := range strings.Split(body, "<D:response>") {
		if !strings.Contains(block, "<D:href>"+href+"</D:href>") {
			continue
		}
		i := strings.Index(block, "<D:getetag>")
		if i < 0 {
			continue
		}
		rest := block[i+len("<D:getetag>"):]
		j := strings.Index(rest, "</D:getetag>")
		if j < 0 {
			continue
		}
		// xml.EscapeText writes quotes as &#34;.
		v := strings.ReplaceAll(rest[:j], "&#34;", `"`)
		return strings.Trim(v, `"`)
	}
	t.Fatalf("no getetag for %s in %s", href, body)
	return ""
}

func getETag(t *testing.T, h map[string][]string) string {
	t.Helper()
	if len(h["Etag"]) != 1 {
		t.Fatalf("want exactly one ETag header, got %v", h["Etag"])
	}
	return strings.Trim(h["Etag"][0], `"`)
}

const ownerAlarm = "BEGIN:VALARM\r\nACTION:DISPLAY\r\nTRIGGER:-PT5M\r\nDESCRIPTION:Owner alarm\r\nEND:VALARM\r\n"

// PROPFIND on a shared calendar must report the same per-user variant ETag
// as GET, not the base object's ETag (which only the owner sees).
func TestSharedPropfindProjectsVariantETag(t *testing.T) {
	e := newSchedEnv(t, nil)
	a, b := e.alice, e.bob
	st, body, _ := a.req("PUT", "/dav/calendars/alice/main/proj.ics", invite("proj", "Original", "0", "TRANSP:OPAQUE\r\n"+ownerAlarm))
	expect(t, st, 201, body)
	st, body, _ = a.req("POST", "/dav/calendars/alice/main/", shareBody("set", "mailto:bob@example.com", "<CS:read/>"), "Content-Type", "application/xml")
	expect(t, st, 200, body)

	_, _, ha := a.req("GET", "/dav/calendars/alice/main/proj.ics", "")
	ownerETag := getETag(t, ha)
	st, body, hb := b.req("GET", "/dav/calendars/bob/main/proj.ics", "")
	expect(t, st, 200, body)
	bobETag := getETag(t, hb)
	if ownerETag == bobETag {
		t.Fatal("test setup: owner and sharee ETags must differ (private data projection)")
	}

	// Depth 0 on the object and Depth 1 on the collection must both project.
	st, body, _ = b.req("PROPFIND", "/dav/calendars/bob/main/proj.ics", `<propfind xmlns="DAV:"><prop><getetag/></prop></propfind>`, "Depth", "0")
	expect(t, st, 207, body)
	if got := multistatusETag(t, body, "/dav/calendars/bob/main/proj.ics"); got != bobETag {
		t.Fatalf("object PROPFIND etag = %q, want sharee variant %q (base %q)", got, bobETag, ownerETag)
	}
	st, body, _ = b.req("PROPFIND", "/dav/calendars/bob/main/", `<propfind xmlns="DAV:"><prop><getetag/></prop></propfind>`, "Depth", "1")
	expect(t, st, 207, body)
	if got := multistatusETag(t, body, "/dav/calendars/bob/main/proj.ics"); got != bobETag {
		t.Fatalf("collection PROPFIND etag = %q, want sharee variant %q (base %q)", got, bobETag, ownerETag)
	}

	// The owner's own PROPFIND still reports the base ETag.
	st, body, _ = a.req("PROPFIND", "/dav/calendars/alice/main/proj.ics", `<propfind xmlns="DAV:"><prop><getetag/></prop></propfind>`, "Depth", "0")
	expect(t, st, 207, body)
	if got := multistatusETag(t, body, "/dav/calendars/alice/main/proj.ics"); got != ownerETag {
		t.Fatalf("owner PROPFIND etag = %q, want base %q", got, ownerETag)
	}
}

// DELETE on a shared calendar evaluates If-Match against the sharee's
// variant ETag (what GET/PROPFIND return), not the base object's ETag.
func TestSharedDeleteIfMatchUsesVariantETag(t *testing.T) {
	e := newSchedEnv(t, nil)
	a, b := e.alice, e.bob
	st, body, _ := a.req("PUT", "/dav/calendars/alice/main/del.ics", invite("del", "Original", "0", "TRANSP:OPAQUE\r\n"+ownerAlarm))
	expect(t, st, 201, body)
	st, body, _ = a.req("POST", "/dav/calendars/alice/main/", shareBody("set", "mailto:bob@example.com", "<CS:read-write/>"), "Content-Type", "application/xml")
	expect(t, st, 200, body)

	_, _, ha := a.req("GET", "/dav/calendars/alice/main/del.ics", "")
	ownerETag := getETag(t, ha)
	st, body, hb := b.req("GET", "/dav/calendars/bob/main/del.ics", "")
	expect(t, st, 200, body)
	bobETag := getETag(t, hb)
	if ownerETag == bobETag {
		t.Fatal("test setup: owner and sharee ETags must differ (private data projection)")
	}

	// A wrong ETag fails and leaves the object in place.
	st, body, _ = b.req("DELETE", "/dav/calendars/bob/main/del.ics", "", "If-Match", `"nope"`)
	expect(t, st, 412, body)
	st, body, _ = b.req("GET", "/dav/calendars/bob/main/del.ics", "")
	expect(t, st, 200, body)

	// The base ETag is not the sharee's ETag and must not satisfy If-Match.
	st, body, _ = b.req("DELETE", "/dav/calendars/bob/main/del.ics", "", "If-Match", `"`+ownerETag+`"`)
	expect(t, st, 412, body)
	st, body, _ = b.req("GET", "/dav/calendars/bob/main/del.ics", "")
	expect(t, st, 200, body)

	// The variant ETag the sharee actually holds satisfies If-Match.
	st, body, _ = b.req("DELETE", "/dav/calendars/bob/main/del.ics", "", "If-Match", `"`+bobETag+`"`)
	expect(t, st, 204, body)
	st, body, _ = a.req("GET", "/dav/calendars/alice/main/del.ics", "")
	expect(t, st, 404, body)
}

// Read-only shares allow exactly one write: a private-variant update that
// leaves the shared data unchanged. Creating objects and changing shared
// data are forbidden; read-write sharees can do both.
func TestSharedReadOnlyPutGate(t *testing.T) {
	e := newSchedEnv(t, nil)
	a, b := e.alice, e.bob
	st, body, _ := a.req("PUT", "/dav/calendars/alice/main/gate.ics", invite("gate", "Original", "0", "TRANSP:OPAQUE\r\n"+ownerAlarm))
	expect(t, st, 201, body)
	st, body, _ = a.req("POST", "/dav/calendars/alice/main/", shareBody("set", "mailto:bob@example.com", "<CS:read/>"), "Content-Type", "application/xml")
	expect(t, st, 200, body)

	// Creating an object is forbidden.
	st, body, _ = b.req("PUT", "/dav/calendars/bob/main/new.ics", invite("new", "Sneaky", "0", ""))
	expect(t, st, 403, body)
	has(t, body, "need-privileges")

	// Changing shared data is forbidden.
	st, body, _ = b.req("PUT", "/dav/calendars/bob/main/gate.ics", invite("gate", "Forbidden", "0", "TRANSP:OPAQUE\r\n"+ownerAlarm))
	expect(t, st, 403, body)
	has(t, body, "need-privileges")
	_, body, _ = a.req("GET", "/dav/calendars/alice/main/gate.ics", "")
	has(t, body, "SUMMARY:Original")
	lacks(t, body, "SUMMARY:Forbidden")

	// A private-only change (own TRANSP and VALARM, shared data untouched)
	// is allowed and stored as the sharee's own variant.
	_, projection, _ := b.req("GET", "/dav/calendars/bob/main/gate.ics", "")
	private := strings.Replace(projection, "END:VEVENT", "TRANSP:TRANSPARENT\r\n"+strings.Replace(ownerAlarm, "Owner alarm", "Bob alarm", 1)+"END:VEVENT", 1)
	st, body, _ = b.req("PUT", "/dav/calendars/bob/main/gate.ics", private)
	expect(t, st, 204, body)
	_, body, _ = a.req("GET", "/dav/calendars/alice/main/gate.ics", "")
	has(t, body, "TRANSP:OPAQUE", "Owner alarm")
	lacks(t, body, "TRANSP:TRANSPARENT", "Bob alarm")
	_, body, _ = b.req("GET", "/dav/calendars/bob/main/gate.ics", "")
	has(t, body, "TRANSP:TRANSPARENT", "Bob alarm")

	// Upgrading to read-write lets the sharee change shared data again.
	st, body, _ = a.req("POST", "/dav/calendars/alice/main/", shareBody("set", "mailto:bob@example.com", "<CS:read-write/>"), "Content-Type", "application/xml")
	expect(t, st, 200, body)
	st, body, _ = b.req("PUT", "/dav/calendars/bob/main/gate.ics", invite("gate", "Updated", "0", "TRANSP:OPAQUE\r\n"+ownerAlarm))
	expect(t, st, 204, body)
	_, body, _ = a.req("GET", "/dav/calendars/alice/main/gate.ics", "")
	has(t, body, "SUMMARY:Updated")
}

// PUT that changes shared data on a shared calendar evaluates If-Match and
// If-None-Match against the sharee's variant ETag, not the base object's.
func TestSharedPutPreconditionsUseVariantETag(t *testing.T) {
	e := newSchedEnv(t, nil)
	a, b := e.alice, e.bob
	st, body, _ := a.req("PUT", "/dav/calendars/alice/main/putpre.ics", invite("putpre", "Original", "0", "TRANSP:OPAQUE\r\n"+ownerAlarm))
	expect(t, st, 201, body)
	st, body, _ = a.req("POST", "/dav/calendars/alice/main/", shareBody("set", "mailto:bob@example.com", "<CS:read-write/>"), "Content-Type", "application/xml")
	expect(t, st, 200, body)

	_, _, ha := a.req("GET", "/dav/calendars/alice/main/putpre.ics", "")
	ownerETag := getETag(t, ha)
	st, body, hb := b.req("GET", "/dav/calendars/bob/main/putpre.ics", "")
	expect(t, st, 200, body)
	bobETag := getETag(t, hb)
	if ownerETag == bobETag {
		t.Fatal("test setup: owner and sharee ETags must differ (private data projection)")
	}
	changed := invite("putpre", "Changed", "0", "TRANSP:OPAQUE\r\n"+ownerAlarm)

	// A wrong ETag fails and leaves the object alone.
	st, body, _ = b.req("PUT", "/dav/calendars/bob/main/putpre.ics", changed, "If-Match", `"nope"`)
	expect(t, st, 412, body)

	// The base ETag is not the sharee's ETag and must not satisfy If-Match.
	st, body, _ = b.req("PUT", "/dav/calendars/bob/main/putpre.ics", changed, "If-Match", `"`+ownerETag+`"`)
	expect(t, st, 412, body)
	_, body, _ = a.req("GET", "/dav/calendars/alice/main/putpre.ics", "")
	has(t, body, "SUMMARY:Original")
	lacks(t, body, "SUMMARY:Changed")

	// The variant ETag the sharee holds satisfies If-Match.
	st, body, _ = b.req("PUT", "/dav/calendars/bob/main/putpre.ics", changed, "If-Match", `"`+bobETag+`"`)
	expect(t, st, 204, body)
	_, body, _ = a.req("GET", "/dav/calendars/alice/main/putpre.ics", "")
	has(t, body, "SUMMARY:Changed")

	// If-None-Match with the current variant ETag fails the precondition.
	_, _, hb = b.req("GET", "/dav/calendars/bob/main/putpre.ics", "")
	bobETag2 := getETag(t, hb)
	st, body, _ = b.req("PUT", "/dav/calendars/bob/main/putpre.ics", invite("putpre", "Again", "0", "TRANSP:OPAQUE\r\n"+ownerAlarm), "If-None-Match", `"`+bobETag2+`"`)
	expect(t, st, 412, body)
	_, body, _ = a.req("GET", "/dav/calendars/alice/main/putpre.ics", "")
	has(t, body, "SUMMARY:Changed")
	lacks(t, body, "SUMMARY:Again")
}

// MOVE within a shared calendar evaluates the source If-Match against the
// sharee's variant ETag, before anything is written.
func TestSharedMoveIfMatchUsesVariantETag(t *testing.T) {
	e := newSchedEnv(t, nil)
	a, b := e.alice, e.bob
	st, body, _ := a.req("PUT", "/dav/calendars/alice/main/movepre.ics", invite("movepre", "Original", "0", "TRANSP:OPAQUE\r\n"+ownerAlarm))
	expect(t, st, 201, body)
	st, body, _ = a.req("POST", "/dav/calendars/alice/main/", shareBody("set", "mailto:bob@example.com", "<CS:read-write/>"), "Content-Type", "application/xml")
	expect(t, st, 200, body)

	_, _, ha := a.req("GET", "/dav/calendars/alice/main/movepre.ics", "")
	ownerETag := getETag(t, ha)
	st, body, hb := b.req("GET", "/dav/calendars/bob/main/movepre.ics", "")
	expect(t, st, 200, body)
	bobETag := getETag(t, hb)
	if ownerETag == bobETag {
		t.Fatal("test setup: owner and sharee ETags must differ (private data projection)")
	}
	const dst = "/dav/calendars/bob/main/moved.ics"

	// A wrong ETag fails before anything is written.
	st, body, _ = b.req("MOVE", "/dav/calendars/bob/main/movepre.ics", "", "Destination", dst, "If-Match", `"nope"`)
	expect(t, st, 412, body)
	st, body, _ = b.req("GET", "/dav/calendars/bob/main/movepre.ics", "")
	expect(t, st, 200, body)
	st, body, _ = b.req("GET", dst, "")
	expect(t, st, 404, body)

	// The base ETag must not satisfy the sharee's If-Match either.
	st, body, _ = b.req("MOVE", "/dav/calendars/bob/main/movepre.ics", "", "Destination", dst, "If-Match", `"`+ownerETag+`"`)
	expect(t, st, 412, body)
	st, body, _ = b.req("GET", "/dav/calendars/bob/main/movepre.ics", "")
	expect(t, st, 200, body)
	st, body, _ = b.req("GET", dst, "")
	expect(t, st, 404, body)

	// The variant ETag the sharee holds satisfies If-Match.
	st, body, _ = b.req("MOVE", "/dav/calendars/bob/main/movepre.ics", "", "Destination", dst, "If-Match", `"`+bobETag+`"`)
	expect(t, st, 201, body)
	st, body, _ = b.req("GET", "/dav/calendars/bob/main/movepre.ics", "")
	expect(t, st, 404, body)
	st, body, _ = b.req("GET", dst, "")
	expect(t, st, 200, body)
	has(t, body, "SUMMARY:Original")
}
