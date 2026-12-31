package sched

import (
	"errors"
	"strings"
	"time"

	"github.com/emersion/go-ical"

	"github.com/Top-Ranger/whitegopher/internal/store"
)

// Errors from HandleOutbox, mapped to CalDAV preconditions by the caller.
var (
	ErrInvalidData      = errors.New("sched: invalid calendar data")
	ErrInvalidMessage   = errors.New("sched: invalid scheduling message")
	ErrInvalidOrganizer = errors.New("sched: originator is not the organizer/attendee")
)

// itipMethods are the scheduling methods (RFC 5546 3.2) an outbox POST may
// carry. The method is also written into outgoing email, so only these fixed
// tokens are accepted; anything else (including a METHOD with embedded
// control characters) is refused.
var itipMethods = map[string]bool{
	"PUBLISH": true, "REQUEST": true, "REPLY": true, "ADD": true,
	"CANCEL": true, "COUNTER": true, "DECLINECOUNTER": true, "REFRESH": true,
}

// OutboxResult is the outcome for one recipient of an outbox POST.
type OutboxResult struct {
	Recipient string
	Status    string // request-status code, e.g. "2.0"
	Data      []byte // free-busy reply, when applicable
}

// validateFreeBusyRequest enforces the RFC 5546 3.3.2 restrictions on a
// VFREEBUSY free-busy REQUEST posted to the outbox; RFC 6638 5.1 maps
// violations to 400 valid-scheduling-message.
func validateFreeBusyRequest(cal *ical.Calendar, fb *ical.Component) error {
	// Exactly one VFREEBUSY component; no other schedulable component, no
	// VTIMEZONE and no VALARM (RFC 5546 3.3.2 lists the allowed properties
	// and components).
	count := 0
	var walk func(comps []*ical.Component) error
	walk = func(comps []*ical.Component) error {
		for _, c := range comps {
			switch c.Name {
			case ical.CompFreeBusy:
				count++
			case ical.CompEvent, ical.CompToDo, ical.CompJournal, ical.CompTimezone, ical.CompAlarm:
				return ErrInvalidMessage
			}
			if err := walk(c.Children); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(cal.Children); err != nil {
		return err
	}
	if count != 1 {
		return ErrInvalidMessage
	}
	for _, name := range []string{ical.PropUID, ical.PropDateTimeStamp, ical.PropDateTimeStart, ical.PropDateTimeEnd, ical.PropOrganizer} {
		if len(fb.Props.Values(name)) != 1 {
			return ErrInvalidMessage
		}
	}
	if len(fb.Props.Values(ical.PropAttendee)) == 0 {
		return ErrInvalidMessage
	}
	if len(fb.Props.Values(ical.PropContact)) > 1 {
		return ErrInvalidMessage
	}
	for _, name := range []string{ical.PropFreeBusy, ical.PropDuration, "REQUEST-STATUS", ical.PropURL} {
		if len(fb.Props.Values(name)) != 0 {
			return ErrInvalidMessage
		}
	}
	// DTSTART/DTEND must be UTC date-times (RFC 5546 3.3.2).
	for _, name := range []string{ical.PropDateTimeStart, ical.PropDateTimeEnd} {
		p := fb.Props.Get(name)
		if _, err := time.Parse("20060102T150405Z", strings.TrimSpace(p.Value)); err != nil {
			return ErrInvalidMessage
		}
	}
	return nil
}

// HandleOutbox processes an iTIP message POSTed by u to their scheduling
// outbox (explicit scheduling, and free-busy requests). recipients, if
// non-empty, overrides the recipients derived from the message.
func (s *Service) HandleOutbox(u store.User, body []byte, recipients []string) ([]OutboxResult, error) {
	cal, err := decode(body)
	if err != nil {
		return nil, ErrInvalidData
	}
	methods := cal.Props.Values(ical.PropMethod)
	method := ""
	if len(methods) == 1 {
		method = strings.ToUpper(strings.TrimSpace(methods[0].Value))
	}
	comps := schedulable(cal)
	if len(methods) != 1 || !itipMethods[method] || len(comps) == 0 {
		return nil, ErrInvalidMessage
	}
	// RFC 5545 3.7.3/3.7.4: PRODID and VERSION MUST each be specified once
	// in the VCALENDAR component, VERSION with the value 2.0.
	if v := cal.Props.Values(ical.PropVersion); len(v) != 1 || strings.TrimSpace(v[0].Value) != "2.0" {
		return nil, ErrInvalidMessage
	}
	if p := cal.Props.Values(ical.PropProductID); len(p) != 1 || strings.TrimSpace(p[0].Value) == "" {
		return nil, ErrInvalidMessage
	}
	first := comps[0]
	// RFC 5546 3.2: every iTIP message MUST carry a UID in its component.
	if getValue(first, ical.PropUID) == "" {
		return nil, ErrInvalidMessage
	}
	// RFC 5545 3.6.1/3.6.2: DTEND and DURATION (VEVENT) resp. DUE and
	// DURATION (VTODO) are mutually exclusive.
	for _, c := range comps {
		if c.Name == ical.CompEvent && c.Props.Get(ical.PropDateTimeEnd) != nil && c.Props.Get(ical.PropDuration) != nil {
			return nil, ErrInvalidMessage
		}
		if c.Name == ical.CompToDo && c.Props.Get(ical.PropDue) != nil && c.Props.Get(ical.PropDuration) != nil {
			return nil, ErrInvalidMessage
		}
	}
	if first.Name == ical.CompFreeBusy {
		// A free-busy REQUEST must obey the RFC 5546 3.3.2 restrictions;
		// a REPLY is answered like a request (the server generates free-busy
		// replies itself, but accepts one posted back).
		if method == "REQUEST" {
			if err := validateFreeBusyRequest(cal, first); err != nil {
				return nil, err
			}
		} else if method != "REPLY" {
			return nil, ErrInvalidMessage
		}
	} else if first.Name == ical.CompEvent && method == "REQUEST" {
		// RFC 5546 3.2.1: a VEVENT REQUEST requires DTSTAMP, DTSTART,
		// ORGANIZER, SUMMARY, UID and at least one ATTENDEE.
		for _, name := range []string{ical.PropDateTimeStamp, ical.PropDateTimeStart, ical.PropOrganizer, ical.PropSummary} {
			if getValue(first, name) == "" {
				return nil, ErrInvalidMessage
			}
		}
		if len(first.Props.Values(ical.PropAttendee)) == 0 {
			return nil, ErrInvalidMessage
		}
	}

	var sender string
	var defaults []string
	switch method {
	case "REPLY":
		atts := first.Props.Values(ical.PropAttendee)
		if len(atts) != 1 || !s.isUser(atts[0].Value, u) {
			return nil, ErrInvalidOrganizer
		}
		sender = normAddr(atts[0].Value)
		if org := first.Props.Get(ical.PropOrganizer); org != nil {
			defaults = []string{normAddr(org.Value)}
		}
	default:
		org := first.Props.Get(ical.PropOrganizer)
		if org == nil || !s.isUser(org.Value, u) {
			return nil, ErrInvalidOrganizer
		}
		sender = normAddr(org.Value)
		for _, c := range comps {
			for _, a := range c.Props.Values(ical.PropAttendee) {
				n := normAddr(a.Value)
				// A free-busy request may be addressed to the sender themself
				// (querying one's own free-busy); other messages skip self.
				if n == sender && first.Name != ical.CompFreeBusy {
					continue
				}
				if !contains(defaults, n) {
					defaults = append(defaults, n)
				}
			}
		}
	}
	if len(recipients) == 0 {
		recipients = defaults
	}
	for i := range recipients {
		recipients[i] = normAddr(recipients[i])
	}

	var out []OutboxResult
	if first.Name == ical.CompFreeBusy {
		// RFC 5546 3.2.1 (free-busy REQUEST) and 3.2.3 (VFREEBUSY REPLY).
		if method != "REQUEST" && method != "REPLY" {
			return nil, ErrInvalidMessage
		}
		start, e1 := dateTime(first, ical.PropDateTimeStart)
		end, e2 := dateTime(first, ical.PropDateTimeEnd)
		if e1 != nil || e2 != nil || !end.After(start) {
			return nil, ErrInvalidMessage
		}
		uid := getValue(first, ical.PropUID)
		for _, r := range recipients {
			res := OutboxResult{Recipient: r}
			if to, ok := s.lookup(r); ok && to.HideFreeBusy && to.ID != u.ID {
				res.Status = StatusNoAuthority
			} else if ok {
				busy, tent, err := s.UserFreeBusy(to, start, end)
				if err != nil {
					res.Status = StatusUnavailable
				} else {
					res.Status = StatusSuccess
					res.Data = RenderFreeBusy("REPLY", uid, sender, r, start, end, s.now(), busy, tent)
				}
			} else {
				// Unknown recipient: RFC 6638 3.2.9 code 3.7 (address not
				// recognized as a valid calendar user).
				res.Status = StatusInvalidUser
			}
			out = append(out, res)
		}
		return out, nil
	}

	for _, r := range recipients {
		code := s.deliver(sender, r, method, cal)
		if code == StatusDelivered || code == StatusSent {
			code = StatusSuccess
		}
		out = append(out, OutboxResult{Recipient: r, Status: code})
	}
	return out, nil
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func dateTime(c *ical.Component, name string) (time.Time, error) {
	p := c.Props.Get(name)
	if p == nil {
		return time.Time{}, errors.New("missing " + name)
	}
	return p.DateTime(time.UTC)
}
