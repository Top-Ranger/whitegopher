package dav_test

import (
	"strings"
	"testing"
)

func TestSharedPerUserDataAndResourceNotifications(t *testing.T) {
	e := newSchedEnv(t, nil)
	a, b := e.alice, e.bob
	alarm := "BEGIN:VALARM\r\nACTION:DISPLAY\r\nTRIGGER:-PT5M\r\nDESCRIPTION:Owner alarm\r\nEND:VALARM\r\n"
	original := invite("per-user", "Original", "0", "TRANSP:OPAQUE\r\n"+alarm)
	st, body, _ := a.req("PUT", "/dav/calendars/alice/main/per-user.ics", original)
	expect(t, st, 201, body)
	st, body, _ = a.req("POST", "/dav/calendars/alice/main/", shareBody("set", "mailto:bob@example.com", "<CS:read/>"), "Content-Type", "application/xml")
	expect(t, st, 200, body)

	st, body, _ = b.req("GET", "/dav/calendars/bob/main/per-user.ics", "")
	expect(t, st, 200, body)
	lacks(t, body, "TRANSP:", "BEGIN:VALARM")
	has(t, body, "SUMMARY:Original")
	shareeProjection := body

	notify := func(who who, enabled bool) {
		value := "false"
		if enabled {
			value = "true"
		}
		body := `<propertyupdate xmlns="DAV:" xmlns:cs="http://calendarserver.org/ns/"><set><prop><cs:notify-changes><cs:` + value + `/></cs:notify-changes></prop></set></propertyupdate>`
		st, response, _ := who.req("PROPPATCH", "/dav/calendars/"+who.user+"/main/", body)
		expect(t, st, 207, response)
		has(t, response, "200 OK")
	}
	notify(b, false)
	_, body, _ = b.req("PROPFIND", "/dav/calendars/bob/main/", `<propfind xmlns="DAV:" xmlns:cs="http://calendarserver.org/ns/"><prop><cs:notify-changes/></prop></propfind>`, "Depth", "0")
	has(t, body, "<S:false/>")
	_, body, _ = a.req("PROPFIND", "/dav/calendars/alice/main/", `<propfind xmlns="DAV:" xmlns:cs="http://calendarserver.org/ns/"><prop><cs:notify-changes/></prop></propfind>`, "Depth", "0")
	lacks(t, body, "<S:true/>", "<S:false/>")

	private := strings.Replace(shareeProjection, "END:VEVENT", "TRANSP:TRANSPARENT\r\n"+strings.Replace(alarm, "Owner alarm", "Bob alarm", 1)+"END:VEVENT", 1)
	st, body, _ = b.req("PUT", "/dav/calendars/bob/main/per-user.ics", private)
	expect(t, st, 204, body)
	_, body, _ = a.req("GET", "/dav/calendars/alice/main/per-user.ics", "")
	has(t, body, "TRANSP:OPAQUE", "Owner alarm")
	lacks(t, body, "TRANSP:TRANSPARENT", "Bob alarm")
	_, body, _ = b.req("GET", "/dav/calendars/bob/main/per-user.ics", "")
	has(t, body, "TRANSP:TRANSPARENT", "Bob alarm")

	updated := invite("per-user", "Updated", "0", "TRANSP:OPAQUE\r\n"+alarm)
	st, body, _ = a.req("PUT", "/dav/calendars/alice/main/per-user.ics", updated)
	expect(t, st, 204, body)
	_, body, _ = b.req("GET", "/dav/calendars/bob/main/per-user.ics", "")
	has(t, body, "SUMMARY:Updated", "TRANSP:TRANSPARENT", "Bob alarm")

	resourceChanges := func(who who) int {
		nc, err := e.st.Notifications(mustUser(t, e, who.user))
		if err != nil {
			t.Fatal(err)
		}
		objects, err := e.st.ListObjects(nc.ID)
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, o := range objects {
			if strings.HasPrefix(o.Component, "resource-change:") {
				count++
			}
		}
		return count
	}
	if got := resourceChanges(b); got != 0 {
		t.Fatalf("disabled sharee got %d resource changes", got)
	}
	if got := resourceChanges(a); got != 0 {
		t.Fatalf("owner got %d self resource changes", got)
	}

	notify(b, true)
	notified := invite("per-user", "Notified", "0", "TRANSP:OPAQUE\r\n"+alarm)
	st, body, _ = a.req("PUT", "/dav/calendars/alice/main/per-user.ics", notified)
	expect(t, st, 204, body)
	if got := resourceChanges(b); got != 1 {
		t.Fatalf("enabled sharee got %d resource changes, want 1", got)
	}
	if got := resourceChanges(a); got != 0 {
		t.Fatalf("owner got %d self resource changes", got)
	}
	_, body, _ = b.req("GET", "/dav/calendars/bob/main/per-user.ics", "")
	has(t, body, "SUMMARY:Notified", "TRANSP:TRANSPARENT", "Bob alarm")

	private = invite("per-user", "Notified", "0", "TRANSP:OPAQUE\r\n"+strings.Replace(alarm, "Owner alarm", "Bob alarm", 1))
	st, body, _ = b.req("PUT", "/dav/calendars/bob/main/per-user.ics", private)
	expect(t, st, 204, body)
	if got := resourceChanges(a); got != 0 {
		t.Fatalf("private-only sharee write generated %d owner notifications", got)
	}
	forbidden := invite("per-user", "Forbidden", "0", "TRANSP:TRANSPARENT\r\n")
	st, body, _ = b.req("PUT", "/dav/calendars/bob/main/per-user.ics", forbidden)
	expect(t, st, 403, body)
	_, body, _ = a.req("GET", "/dav/calendars/alice/main/per-user.ics", "")
	has(t, body, "SUMMARY:Notified")
	lacks(t, body, "SUMMARY:Forbidden")
}
