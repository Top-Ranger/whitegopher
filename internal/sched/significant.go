package sched

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"github.com/emersion/go-ical"

	"github.com/Top-Ranger/whitegopher/internal/store"
)

// significantProps are the properties whose change counts as a
// scheduling-significant change (RFC 6638 3.2.8): the time, recurrence and
// status of the event, its location, and the SEQUENCE the organizer bumps to
// ask attendees to answer again.
var significantProps = []string{
	ical.PropDateTimeStart, ical.PropDateTimeEnd, ical.PropDuration, ical.PropDue,
	ical.PropRecurrenceRule, ical.PropRecurrenceDates, ical.PropExceptionDates, "EXRULE",
	ical.PropStatus, ical.PropLocation, ical.PropSequence,
}

// significantChange reports whether nw differs from old in a way attendees
// must be told about: an instance added or removed, or a significant
// property changed in any instance.
func significantChange(old, nw *schedObject) bool {
	oldBy, newBy := byRID(old.comps), byRID(nw.comps)
	if len(oldBy) != len(newBy) {
		return true
	}
	for rid, nc := range newBy {
		oc, ok := oldBy[rid]
		if !ok {
			return true
		}
		for _, name := range significantProps {
			if propSignature(oc, name) != propSignature(nc, name) {
				return true
			}
		}
	}
	return false
}

func byRID(comps []*ical.Component) map[string]*ical.Component {
	m := map[string]*ical.Component{}
	for _, c := range comps {
		m[ridKey(c)] = c
	}
	return m
}

func componentSignature(c *ical.Component) string {
	names := make([]string, 0, len(c.Props))
	for name := range c.Props {
		names = append(names, name)
	}
	sort.Strings(names)
	var b strings.Builder
	b.WriteString(c.Name)
	for _, name := range names {
		b.WriteString("\n" + name + ":" + propSignature(c, name))
	}
	children := make([]string, 0, len(c.Children))
	for _, child := range c.Children {
		children = append(children, componentSignature(child))
	}
	sort.Strings(children)
	for _, child := range children {
		b.WriteString("\n" + child)
	}
	return b.String()
}

func attendeeStatusSignature(c *ical.Component) string {
	names := make([]string, 0, len(c.Props))
	for name := range c.Props {
		if name != ical.PropDateTimeStamp {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	var b strings.Builder
	b.WriteString(c.Name)
	for _, name := range names {
		if name != ical.PropAttendee {
			b.WriteString("\n" + name + ":" + propSignature(c, name))
			continue
		}
		var attendees []string
		for _, property := range c.Props.Values(name) {
			keys := make([]string, 0, len(property.Params))
			for key := range property.Params {
				switch key {
				case ical.ParamParticipationStatus, ical.ParamRSVP, "SCHEDULE-STATUS":
					continue
				}
				keys = append(keys, key)
			}
			sort.Strings(keys)
			var value strings.Builder
			value.WriteString(property.Value)
			for _, key := range keys {
				value.WriteString(";" + key + "=" + strings.Join(property.Params[key], ","))
			}
			attendees = append(attendees, value.String())
		}
		sort.Strings(attendees)
		b.WriteString("\n" + name + ":" + strings.Join(attendees, "\n"))
	}
	children := make([]string, 0, len(c.Children))
	for _, child := range c.Children {
		children = append(children, attendeeStatusSignature(child))
	}
	sort.Strings(children)
	for _, child := range children {
		b.WriteString("\n" + child)
	}
	return b.String()
}

func onlyAttendeeStatusChanges(oldData, newData []byte) bool {
	oldCalendar, oldErr := decode(oldData)
	newCalendar, newErr := decode(newData)
	if oldErr != nil || newErr != nil {
		return false
	}
	return attendeeStatusSignature(oldCalendar.Component) == attendeeStatusSignature(newCalendar.Component)
}

// propSignature canonicalises all values of a property, with their
// parameters, so equal sets compare equal whatever their order.
func propSignature(c *ical.Component, name string) string {
	var parts []string
	for _, p := range c.Props.Values(name) {
		keys := make([]string, 0, len(p.Params))
		for k := range p.Params {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var b strings.Builder
		for _, k := range keys {
			b.WriteString(";" + k + "=" + strings.Join(p.Params[k], ","))
		}
		parts = append(parts, b.String()+":"+p.Value)
	}
	sort.Strings(parts)
	return strings.Join(parts, "\n")
}

func (s *Service) AllowsMissingDTSTAMP(u store.User, oldData, newData []byte) bool {
	if oldData == nil {
		return false
	}
	old := parseSched(oldData)
	nw := parseSched(newData)
	if old == nil || nw == nil || old.uid != nw.uid || normAddr(old.organizer.Value) != normAddr(nw.organizer.Value) {
		return false
	}
	return !s.isUser(old.organizer.Value, u) && !s.isUser(nw.organizer.Value, u)
}

// Classify says how a PUT by u of newData over oldData (nil for a new
// object) bears on the Schedule-Tag. scheduling is false for objects that
// take no part in scheduling. For the organizer's copy, significant says the
// tag must change; an attendee's copy changes tag only when the organizer's
// messages update it.
func (s *Service) Classify(u store.User, oldData, newData []byte) (scheduling, significant bool) {
	nw := parseSched(newData)
	if nw == nil {
		return false, false
	}
	if !s.isUser(nw.organizer.Value, u) {
		return true, false
	}
	if oldData == nil {
		return true, true
	}
	old := parseSched(oldData)
	return true, old == nil || significantChange(old, nw)
}

// NewScheduleTag returns a fresh random Schedule-Tag. A failure of the
// system RNG is returned as an error: the caller must fail the operation
// rather than store an object with an empty tag.
func NewScheduleTag() (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("sched: crypto/rand failure: %w", err)
	}
	return hex.EncodeToString(b), nil
}
