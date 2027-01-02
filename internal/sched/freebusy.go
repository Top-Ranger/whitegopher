package sched

import (
	"sort"
	"strings"
	"time"

	"github.com/emersion/go-ical"

	"github.com/Top-Ranger/whitegopher/internal/icaltime"
	"github.com/Top-Ranger/whitegopher/internal/sharing"
	"github.com/Top-Ranger/whitegopher/internal/store"
)

// Period is a busy interval.
type Period struct {
	Start, End time.Time
	Tentative  bool
}

func overlapsWindow(s, e, rs, re time.Time) bool {
	if s.Equal(e) {
		return !s.Before(rs) && s.Before(re)
	}
	return s.Before(re) && e.After(rs)
}

func busyInstances(comps []*ical.Component, rs, re time.Time, isMe func(string) bool) []Period {
	cal := ical.NewCalendar()
	cal.Children = comps
	return busyCalendar(cal, rs, re, isMe, nil)
}

func eventSeriesMaster(comps []*ical.Component, override *ical.Component) *ical.Component {
	uid, err := override.Props.Text(ical.PropUID)
	if err != nil || uid == "" {
		return nil
	}
	for _, candidate := range comps {
		if candidate == override || candidate.Name != ical.CompEvent || candidate.Props.Get(ical.PropRecurrenceID) != nil {
			continue
		}
		otherUID, err := candidate.Props.Text(ical.PropUID)
		if err == nil && otherUID == uid {
			return candidate
		}
	}
	return nil
}

func busyComponent(c *ical.Component, isMe func(string) bool) (counts, tentative bool) {
	if strings.EqualFold(getValue(c, ical.PropTransparency), "TRANSPARENT") {
		return false, false
	}
	status := strings.ToUpper(getValue(c, ical.PropStatus))
	if status == "CANCELLED" {
		return false, false
	}
	tentative = status == "TENTATIVE"
	for _, a := range c.Props.Values(ical.PropAttendee) {
		if !isMe(a.Value) {
			continue
		}
		switch strings.ToUpper(a.Params.Get(ical.ParamParticipationStatus)) {
		case "DECLINED":
			return false, false
		case "TENTATIVE":
			tentative = true
		}
	}
	return true, tentative
}

func potentiallyBusySeries(comps []*ical.Component, master *ical.Component, isMe func(string) bool) bool {
	for _, candidate := range comps {
		if candidate.Name != ical.CompEvent || candidate != master && eventSeriesMaster(comps, candidate) != master {
			continue
		}
		if counts, _ := busyComponent(candidate, isMe); counts {
			return true
		}
	}
	return false
}

func busyCalendar(cal *ical.Calendar, rs, re time.Time, isMe func(string) bool, fallback *icaltime.Fallback) []Period {
	evaluator, evalErr := icaltime.NewEvaluator(cal, fallback)
	window := icaltime.Window{Start: rs, End: re}
	var out []Period
	process := func(master *ical.Component) {
		if evalErr != nil {
			if potentiallyBusySeries(cal.Children, master, isMe) {
				out = append(out, Period{Start: rs, End: re})
			}
			return
		}
		result := evaluator.Occurrences(master, window)
		if !result.Complete() {
			if potentiallyBusySeries(cal.Children, master, isMe) {
				out = append(out, Period{Start: rs, End: re})
			}
			return
		}
		for _, instance := range result.Instances {
			counts, tentative := busyComponent(instance.Source, isMe)
			if counts {
				out = append(out, Period{Start: instance.Start, End: instance.End, Tentative: tentative})
			}
		}
	}
	for _, c := range cal.Children {
		if c.Name != ical.CompEvent {
			continue
		}
		if c.Props.Get(ical.PropRecurrenceID) != nil && eventSeriesMaster(cal.Children, c) != nil {
			continue
		}
		process(c)
	}
	return out
}

// mergePeriods clamps to [rs, re], merges overlaps, and removes tentative
// time already covered by busy time.
func mergePeriods(ps []Period, rs, re time.Time) (busy, tentative []Period) {
	var b, t []Period
	for _, p := range ps {
		if p.Start.Before(rs) {
			p.Start = rs
		}
		if p.End.After(re) {
			p.End = re
		}
		if !p.End.After(p.Start) {
			continue
		}
		if p.Tentative {
			t = append(t, p)
		} else {
			b = append(b, p)
		}
	}
	b, t = union(b), union(t)
	// Subtract busy from tentative.
	for _, x := range b {
		var next []Period
		for _, y := range t {
			if !y.Start.Before(x.End) || !y.End.After(x.Start) {
				next = append(next, y)
				continue
			}
			if y.Start.Before(x.Start) {
				next = append(next, Period{y.Start, x.Start, true})
			}
			if y.End.After(x.End) {
				next = append(next, Period{x.End, y.End, true})
			}
		}
		t = next
	}
	return b, t
}

func union(ps []Period) []Period {
	sort.Slice(ps, func(i, j int) bool { return ps[i].Start.Before(ps[j].Start) })
	var out []Period
	for _, p := range ps {
		if n := len(out); n > 0 && !p.Start.After(out[n-1].End) {
			if p.End.After(out[n-1].End) {
				out[n-1].End = p.End
			}
			continue
		}
		out = append(out, p)
	}
	return out
}

func freeBusyFallback(c store.Collection) (*icaltime.Fallback, error) {
	if c.Timezone == "" {
		return nil, nil
	}
	zone, err := icaltime.ParseTimezone([]byte(c.Timezone))
	if err != nil {
		return nil, err
	}
	return &icaltime.Fallback{Zone: zone, Source: icaltime.ZoneSourceCollection}, nil
}

// FreeBusyObject computes the busy periods of a single calendar object
// within [start, end): RFC 4791 7.10 allows the free-busy-query REPORT to
// target a calendar object resource directly.
func (s *Service) FreeBusyObject(u store.User, c store.Collection, o store.Object, start, end time.Time) (busy, tentative []Period, err error) {
	cal, err := sharing.CalendarForUser(s.Store, u, c, o)
	if err != nil {
		return nil, nil, err
	}
	fallback, err := freeBusyFallback(c)
	if err != nil {
		return nil, nil, err
	}
	isMe := func(addr string) bool { return s.isUser(addr, u) }
	all := busyCalendar(cal, start, end, isMe, fallback)
	busy, tentative = mergePeriods(all, start, end)
	return busy, tentative, nil
}

// FreeBusy computes u's busy time in [start, end) over the given calendars.
// Transparent calendars are skipped.
func (s *Service) FreeBusy(u store.User, colls []store.Collection, start, end time.Time) (busy, tentative []Period, err error) {
	from, to := start.Unix(), end.Unix()
	isMe := func(addr string) bool { return s.isUser(addr, u) }
	var all []Period
	for _, c := range colls {
		if c.Kind != store.KindCalendar || c.Transparent {
			continue
		}
		fallback, err := freeBusyFallback(c)
		if err != nil {
			return nil, nil, err
		}
		objs, err := s.Store.QueryObjects(c.ID, "VEVENT", &from, &to)
		if err != nil {
			return nil, nil, err
		}
		for _, o := range objs {
			cal, err := sharing.CalendarForUser(s.Store, u, c, o)
			if err != nil {
				return nil, nil, err
			}
			all = append(all, busyCalendar(cal, start, end, isMe, fallback)...)
		}
	}
	busy, tentative = mergePeriods(all, start, end)
	return busy, tentative, nil
}

// UserFreeBusy computes availability over all of u's calendars.
func (s *Service) UserFreeBusy(u store.User, start, end time.Time) (busy, tentative []Period, err error) {
	colls, err := s.Store.ListCollections(u.ID, store.KindCalendar)
	if err != nil {
		return nil, nil, err
	}
	return s.FreeBusy(u, colls, start, end)
}

// RenderFreeBusy builds a VCALENDAR holding one VFREEBUSY. For replies to a
// free-busy request pass the METHOD, the organizer and the attendee.
func RenderFreeBusy(method, uid, organizer, attendee string, start, end, now time.Time, busy, tentative []Period) []byte {
	cal := newCalendar(method)
	fb := ical.NewComponent(ical.CompFreeBusy)
	setProp(fb, newProp(ical.PropUID, uid))
	setProp(fb, newProp(ical.PropDateTimeStamp, utc(now)))
	setProp(fb, newProp(ical.PropDateTimeStart, utc(start)))
	setProp(fb, newProp(ical.PropDateTimeEnd, utc(end)))
	if organizer != "" {
		setProp(fb, newProp(ical.PropOrganizer, organizer))
	}
	if attendee != "" {
		setProp(fb, newProp(ical.PropAttendee, attendee))
	}
	add := func(kind string, ps []Period) {
		if len(ps) == 0 {
			return
		}
		vals := make([]string, len(ps))
		for i, p := range ps {
			vals[i] = utc(p.Start) + "/" + utc(p.End)
		}
		fb.Props.Add(&ical.Prop{Name: ical.PropFreeBusy, Value: strings.Join(vals, ","), Params: ical.Params{"FBTYPE": {kind}}})
	}
	add("BUSY", busy)
	add("BUSY-TENTATIVE", tentative)
	cal.Children = append(cal.Children, fb)
	return encode(cal)
}
