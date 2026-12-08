package dav_test

import (
	"strings"
	"testing"
	"time"

	"github.com/Top-Ranger/whitegopher/internal/netx"
)

// One user cannot make the server send more than the configured number of
// emails per window; the rest are reported as not delivered (5.1).
func TestOutgoingMailLimit(t *testing.T) {
	mail := &captureMail{}
	e := newSchedEnv(t, mail)
	e.svc.MailLimit = netx.NewLimiter(2, time.Hour)
	a := e.alice
	ev := invite("spam", "Offer", "0", "",
		"ATTENDEE:mailto:x1@external.org", "ATTENDEE:mailto:x2@external.org", "ATTENDEE:mailto:x3@external.org")
	st, body, _ := a.req("PUT", "/dav/calendars/alice/main/spam.ics", ev, "Content-Type", "text/calendar")
	expect(t, st, 201, body)
	if n := mail.count(); n != 2 {
		t.Fatalf("%d emails sent, want 2", n)
	}
	_, got, _ := a.req("GET", "/dav/calendars/alice/main/spam.ics", "")
	has(t, unfold(got), "SCHEDULE-STATUS=5.1:mailto:x3@external.org")

	// Another sender has their own allowance.
	ev = invite("bobs", "Hi", "0", "", "ATTENDEE:mailto:y@external.org")
	ev = replaceOrganizer(ev, "mailto:bob@example.com")
	st, body, _ = e.bob.req("PUT", "/dav/calendars/bob/bobcal/bobs.ics", ev, "Content-Type", "text/calendar")
	expect(t, st, 201, body)
	if n := mail.count(); n != 3 {
		t.Fatalf("%d emails sent, want 3", n)
	}
}

func replaceOrganizer(ics, addr string) string {
	return strings.Replace(ics, "ORGANIZER;CN=Alice:mailto:alice@example.com", "ORGANIZER:"+addr, 1)
}
