package sched

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-ical"

	"github.com/Top-Ranger/whitegopher/internal/icaltime"
	"github.com/Top-Ranger/whitegopher/internal/store"
)

var errInvalidRevision = errors.New("sched: invalid SEQUENCE revision")

func validateRevisionUpdate(oldData []byte, incoming *ical.Calendar) error {
	existing, err := decode(oldData)
	if err != nil {
		return nil
	}
	method := strings.ToUpper(strings.TrimSpace(getValue(incoming.Component, ical.PropMethod)))
	existingByRID := byRID(schedulable(existing))
	for rid, component := range byRID(schedulable(incoming)) {
		previous := existingByRID[rid]
		if previous == nil {
			continue
		}
		inSequence, existingSequence := sequenceOf(component), sequenceOf(previous)
		switch method {
		case "REPLY", "COUNTER", "DECLINECOUNTER":
			if inSequence > existingSequence {
				return errInvalidRevision
			}
		case "ADD", "CANCEL":
			if inSequence == existingSequence && revisionCompare(component, previous) >= 0 {
				return errInvalidRevision
			}
		case "REQUEST":
			for _, attendee := range component.Props.Values(ical.PropAttendee) {
				if attendee.Params.Get(ical.ParamDelegatedTo) != "" && inSequence > existingSequence {
					return errInvalidRevision
				}
			}
		}
		if method == "REQUEST" || method == "PUBLISH" {
			changed := false
			for _, name := range []string{ical.PropDateTimeStart, ical.PropDateTimeEnd, ical.PropDuration, ical.PropDue, ical.PropRecurrenceRule, ical.PropRecurrenceDates, ical.PropExceptionDates, ical.PropStatus} {
				if propSignature(previous, name) != propSignature(component, name) {
					changed = true
					break
				}
			}
			if changed && sequenceOf(component) == sequenceOf(previous) && revisionCompare(component, previous) >= 0 {
				return errInvalidRevision
			}
		}
		if method == "REPLY" && revisionCompare(component, previous) >= 0 && !replyOptionalPropertiesEqual(previous, component) {
			return errInvalidRevision
		}
	}
	return nil
}

func replyOptionalPropertiesEqual(previous, incoming *ical.Component) bool {
	excluded := map[string]bool{
		ical.PropUID: true, ical.PropDateTimeStamp: true, ical.PropSequence: true,
		ical.PropOrganizer: true, ical.PropAttendee: true, ical.PropRecurrenceID: true,
		ical.PropRequestStatus: true,
	}
	signatures := func(component *ical.Component) map[string]string {
		out := map[string]string{}
		for name := range component.Props {
			if !excluded[name] {
				out[name] = propSignature(component, name)
			}
		}
		return out
	}
	before, after := signatures(previous), signatures(incoming)
	if len(before) != len(after) {
		return false
	}
	for name, signature := range before {
		if after[name] != signature {
			return false
		}
	}
	return true
}

// withoutMethod returns a deep copy of an iTIP message minus its METHOD,
// i.e. a plain calendar object.
func withoutMethod(itip *ical.Calendar) *ical.Calendar {
	cal := &ical.Calendar{Component: cloneComp(itip.Component)}
	cal.Props.Del(ical.PropMethod)
	return cal
}

func setPartstat(c *ical.Component, isMe func(string) bool, ps string) {
	for i := range c.Props[ical.PropAttendee] {
		if p := &c.Props[ical.PropAttendee][i]; isMe(p.Value) {
			p.Params.Set(ical.ParamParticipationStatus, ps)
			return
		}
	}
}

func revisionCompare(incoming, existing *ical.Component) int {
	inSequence, existingSequence := sequenceOf(incoming), sequenceOf(existing)
	if inSequence < existingSequence {
		return -1
	}
	if inSequence > existingSequence {
		return 1
	}
	inStamp, existingStamp := incoming.Props.Get(ical.PropDateTimeStamp), existing.Props.Get(ical.PropDateTimeStamp)
	if inStamp == nil {
		return 0
	}
	if existingStamp == nil {
		return 1
	}
	inTime, inErr := time.Parse("20060102T150405Z", strings.TrimSpace(inStamp.Value))
	existingTime, existingErr := time.Parse("20060102T150405Z", strings.TrimSpace(existingStamp.Value))
	if inErr != nil {
		return -1
	}
	if existingErr != nil {
		return 1
	}
	if inTime.Before(existingTime) {
		return -1
	}
	if inTime.After(existingTime) {
		return 1
	}
	return 0
}

// applyRequest puts an invitation into the recipient's calendar: it updates
// the existing copy (keeping the recipient's own answer unless the sequence
// advanced) or creates one in their default calendar.
func (s *Service) applyRequest(to store.User, itip *ical.Calendar) error {
	comps := schedulable(itip)
	first := comps[0]
	if first.Name != ical.CompEvent && first.Name != ical.CompToDo {
		return nil
	}
	uid := getValue(first, ical.PropUID)
	nc := withoutMethod(itip)
	isMe := func(a string) bool { return s.isUser(a, to) }

	coll, obj, err := s.Store.FindByUID(to.ID, uid)
	if err == nil {
		old, derr := decode(obj.Data)
		if derr != nil {
			return s.putScheduled(coll, obj.URI, uid, first.Name, encode(nc), false)
		}
		oldBy := byRID(schedulable(old))
		newBy := byRID(schedulable(nc))
		apply := len(oldBy) != len(newBy)
		children := make([]*ical.Component, 0, len(nc.Children))
		for _, c := range nc.Children {
			if c.Name != ical.CompEvent && c.Name != ical.CompToDo {
				children = append(children, c)
				continue
			}
			previous := oldBy[ridKey(c)]
			if previous == nil {
				apply = true
				children = append(children, c)
				continue
			}
			comparison := revisionCompare(c, previous)
			if comparison < 0 || comparison == 0 && componentSignature(c) == componentSignature(previous) {
				children = append(children, cloneComp(previous))
				continue
			}
			apply = true
			children = append(children, c)
		}
		if !apply {
			return nil
		}
		nc.Children = children
		carryOver(old, nc, isMe)
		data := encode(nc)
		return s.putScheduled(coll, obj.URI, uid, first.Name, data, onlyAttendeeStatusChanges(obj.Data, data))
	}
	if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	coll, err = s.Store.DefaultCalendar(to, first.Name)
	if err != nil {
		return err
	}
	uri := uidURI(uid)
	if existing, gerr := s.Store.GetObject(coll.ID, uri); gerr == nil && existing.UID != uid {
		uri = "itip-" + uri // another object already owns the plain name
	}
	return s.putScheduled(coll, uri, uid, first.Name, encode(nc), false)
}

// carryOver keeps the recipient's local state when an update arrives:
// their PARTSTAT (unless the organizer bumped SEQUENCE), alarms and TRANSP.
func carryOver(old, nc *ical.Calendar, isMe func(string) bool) {
	byRID := map[string]*ical.Component{}
	for _, c := range schedulable(old) {
		byRID[ridKey(c)] = c
	}
	for _, c := range schedulable(nc) {
		o := byRID[ridKey(c)]
		if o == nil {
			continue
		}
		if sequenceOf(c) <= sequenceOf(o) {
			if ps, ok := partstat(o, isMe); ok {
				setPartstat(c, isMe, ps)
			}
		}
		hasAlarm := false
		for _, ch := range c.Children {
			hasAlarm = hasAlarm || ch.Name == ical.CompAlarm
		}
		if !hasAlarm {
			for _, ch := range o.Children {
				if ch.Name == ical.CompAlarm {
					c.Children = append(c.Children, cloneComp(ch))
				}
			}
		}
		if p := o.Props.Get(ical.PropTransparency); p != nil && c.Props.Get(ical.PropTransparency) == nil {
			c.Props.Set(p)
		}
	}
}

func sameProperty(a, b *ical.Prop) bool {
	ca := ical.NewComponent("X")
	cb := ical.NewComponent("X")
	ca.Props.Add(a)
	cb.Props.Add(b)
	return propSignature(ca, a.Name) == propSignature(cb, b.Name)
}

func mergeAdd(existing, incoming *ical.Calendar) (*ical.Calendar, bool) {
	merged := withoutMethod(existing)
	master := (*ical.Component)(nil)
	for _, component := range schedulable(merged) {
		if ridKey(component) == "" {
			master = component
			break
		}
	}
	if master == nil {
		return merged, false
	}
	existingByRID := byRID(schedulable(merged))
	changed := false
	var latest *ical.Component
	for _, component := range schedulable(incoming) {
		if revisionCompare(component, master) < 0 {
			continue
		}
		start := component.Props.Get(ical.PropDateTimeStart)
		if start == nil {
			continue
		}
		if latest == nil || revisionCompare(component, latest) > 0 {
			latest = component
		}
		rdate := *start
		rdate.Name = ical.PropRecurrenceDates
		rdate.Params = cloneParams(start.Params)
		duplicate := false
		for _, property := range master.Props.Values(ical.PropRecurrenceDates) {
			duplicate = duplicate || sameProperty(&property, &rdate)
		}
		if !duplicate {
			master.Props.Add(&rdate)
			changed = true
		}
		override := cloneComp(component)
		rid := *start
		rid.Name = ical.PropRecurrenceID
		rid.Params = cloneParams(start.Params)
		setProp(override, rid)
		key := ridKey(override)
		if existingByRID[key] == nil {
			merged.Children = append(merged.Children, override)
			existingByRID[key] = override
			changed = true
		}
	}
	for _, component := range incoming.Children {
		if component.Name != ical.CompTimezone {
			continue
		}
		tzid := getValue(component, ical.PropTimezoneID)
		found := false
		for _, existingZone := range merged.Children {
			found = found || existingZone.Name == ical.CompTimezone && getValue(existingZone, ical.PropTimezoneID) == tzid
		}
		if !found {
			merged.Children = append(merged.Children, cloneComp(component))
			changed = true
		}
	}
	if latest != nil && revisionCompare(latest, master) > 0 {
		setProp(master, newProp(ical.PropSequence, getValue(latest, ical.PropSequence)))
		setProp(master, newProp(ical.PropDateTimeStamp, getValue(latest, ical.PropDateTimeStamp)))
		changed = true
	}
	return merged, changed
}

func (s *Service) applyAdd(to store.User, itip *ical.Calendar) error {
	comps := schedulable(itip)
	first := comps[0]
	uid := getValue(first, ical.PropUID)
	coll, obj, err := s.Store.FindByUID(to.ID, uid)
	if errors.Is(err, store.ErrNotFound) {
		return s.applyRequest(to, itip)
	}
	if err != nil {
		return err
	}
	existing, err := decode(obj.Data)
	if err != nil {
		return s.applyRequest(to, itip)
	}
	merged, changed := mergeAdd(existing, itip)
	if !changed {
		return nil
	}
	return s.putScheduled(coll, obj.URI, uid, first.Name, encode(merged), false)
}

// applyCancel marks the recipient's copy cancelled (or excludes cancelled
// instances of a series).
func (s *Service) applyCancel(to store.User, itip *ical.Calendar) error {
	comps := schedulable(itip)
	uid := getValue(comps[0], ical.PropUID)
	coll, obj, err := s.Store.FindByUID(to.ID, uid)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	cal, err := decode(obj.Data)
	if err != nil {
		return nil
	}
	mine := schedulable(cal)
	isMe := func(a string) bool { return s.isUser(a, to) }
	removeAttendee := func(c *ical.Component) {
		var keep []ical.Prop
		for _, p := range c.Props[ical.PropAttendee] {
			if !isMe(p.Value) {
				keep = append(keep, p)
			}
		}
		c.Props[ical.PropAttendee] = keep
	}
	for _, cc := range comps {
		seq := getValue(cc, ical.PropSequence)
		rid := ridKey(cc)
		status := cc.Props.Get(ical.PropStatus)
		update := func(c *ical.Component) {
			if status != nil {
				sp := *status
				setProp(c, sp)
			} else {
				removeAttendee(c)
			}
			if seq != "" {
				setProp(c, newProp(ical.PropSequence, seq))
			}
		}
		if rid == "" {
			for _, c := range mine {
				if status != nil {
					sp := *status
					setProp(c, sp)
				} else {
					removeAttendee(c)
				}
				if ridKey(c) == "" && seq != "" {
					setProp(c, newProp(ical.PropSequence, seq))
				}
			}
			continue
		}
		matched := false
		for _, c := range mine {
			if ridKey(c) == rid {
				update(c)
				matched = true
			}
		}
		if !matched {
			ridProp := cc.Props.Get(ical.PropRecurrenceID)
			for _, c := range mine {
				if ridKey(c) == "" {
					ex := *ridProp
					ex.Name = ical.PropExceptionDates
					ex.Params = cloneParams(ridProp.Params)
					ex.Params.Del("RANGE")
					c.Props.Add(&ex)
				}
			}
		}
	}
	return s.putScheduled(coll, obj.URI, uid, mine[0].Name, encode(cal), false)
}

// applyReply records an attendee's answer in the organizer's calendar copy.
func (s *Service) applyReply(organizer store.User, itip *ical.Calendar) error {
	comps := schedulable(itip)
	uid := getValue(comps[0], ical.PropUID)
	coll, obj, err := s.Store.FindByUID(organizer.ID, uid)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	cal, err := decode(obj.Data)
	if err != nil {
		return nil
	}
	evaluator, _ := icaltime.NewEvaluator(cal, nil)
	mine := schedulable(cal)
	changed := false
	for _, rc := range comps {
		if sequenceOf(rc) < maxSequence(mine) {
			continue // stale reply
		}
		if o := newOverrideWithEvaluator(mine, rc, evaluator); o != nil {
			cal.Children = append(cal.Children, o)
			mine = append(mine, o)
		}
		rid := ridKey(rc)
		for _, ra := range rc.Props.Values(ical.PropAttendee) {
			want := normAddr(ra.Value)
			ps := ra.Params.Get(ical.ParamParticipationStatus)
			if ps == "" {
				continue
			}
			for _, c := range mine {
				if rid != ridKey(c) && !(rid == "" && ridKey(c) != "") {
					continue
				}
				for i := range c.Props[ical.PropAttendee] {
					p := &c.Props[ical.PropAttendee][i]
					if normAddr(p.Value) != want {
						continue
					}
					p.Params.Set(ical.ParamParticipationStatus, strings.ToUpper(ps))
					p.Params.Del(ical.ParamRSVP)
					p.Params.Set("SCHEDULE-STATUS", StatusSuccess)
					changed = true
				}
			}
		}
	}
	if !changed {
		return nil
	}
	return s.putScheduled(coll, obj.URI, uid, mine[0].Name, encode(cal), true)
}

// newOverride returns a new recurrence override for the instance a REPLY
// answers, when the organizer's copy is a recurring series that has no
// override for that instance yet and the replier is one of its attendees.
// Without it an answer to a single instance would be lost.
func newOverride(mine []*ical.Component, rc *ical.Component) *ical.Component {
	cal := ical.NewCalendar()
	cal.Children = mine
	evaluator, _ := icaltime.NewEvaluator(cal, nil)
	return newOverrideWithEvaluator(mine, rc, evaluator)
}

func newOverrideWithEvaluator(mine []*ical.Component, rc *ical.Component, evaluator *icaltime.Evaluator) *ical.Component {
	rid := ridKey(rc)
	if rid == "" {
		return nil
	}
	var master *ical.Component
	for _, c := range mine {
		switch ridKey(c) {
		case rid:
			return nil
		case "":
			master = c
		}
	}
	if master == nil || master.Props.Get(ical.PropRecurrenceRule) == nil && master.Props.Get(ical.PropRecurrenceDates) == nil {
		return nil
	}
	known := false
	for _, ra := range rc.Props.Values(ical.PropAttendee) {
		for _, ma := range master.Props.Values(ical.PropAttendee) {
			known = known || normAddr(ra.Value) == normAddr(ma.Value)
		}
	}
	if !known {
		return nil
	}

	o := cloneComp(master)
	for _, name := range []string{ical.PropRecurrenceRule, ical.PropRecurrenceDates, "EXRULE", ical.PropExceptionDates,
		ical.PropDateTimeEnd, ical.PropDue, ical.PropDuration} {
		o.Props.Del(name)
	}
	ridProp := *rc.Props.Get(ical.PropRecurrenceID)
	ridProp.Params = cloneParams(ridProp.Params)
	ridProp.Params.Del("RANGE")
	setProp(o, ridProp)

	start := rc.Props.Get(ical.PropDateTimeStart)
	if start == nil {
		start = &ridProp
	}
	dtstart := newProp(ical.PropDateTimeStart, start.Value)
	dtstart.Params = cloneParams(start.Params)
	dtstart.Params.Del("RANGE")
	copyProperty := func(prop *ical.Prop, name string) {
		clone := newProp(name, prop.Value)
		clone.Params = cloneParams(prop.Params)
		clone.Params.Del("RANGE")
		setProp(o, clone)
	}
	inheritEnd := func() {
		if duration := master.Props.Get(ical.PropDuration); duration != nil {
			copyProperty(duration, ical.PropDuration)
			return
		}
		end := master.Props.Get(ical.PropDateTimeEnd)
		if end == nil {
			end = master.Props.Get(ical.PropDue)
		}
		if end == nil || evaluator == nil {
			return
		}
		startWall, err := icaltime.ParseWallTime(start)
		if err != nil {
			return
		}
		instance, err := evaluator.InstanceForStart(master, startWall)
		if err != nil {
			return
		}
		duration := instance.End.Sub(instance.Start)
		if instance.StartWall.Form == icaltime.FormDate {
			duration = instance.EndWall.Naive().Sub(instance.StartWall.Naive())
		}
		setProp(o, newProp(ical.PropDuration, formatDuration(duration)))
	}
	if rc.Props.Get(ical.PropDateTimeStart) != nil {
		switch {
		case rc.Props.Get(ical.PropDateTimeEnd) != nil:
			copyProperty(rc.Props.Get(ical.PropDateTimeEnd), ical.PropDateTimeEnd)
		case rc.Props.Get(ical.PropDue) != nil:
			copyProperty(rc.Props.Get(ical.PropDue), ical.PropDue)
		case rc.Props.Get(ical.PropDuration) != nil:
			copyProperty(rc.Props.Get(ical.PropDuration), ical.PropDuration)
		default:
			inheritEnd()
		}
	} else {
		inheritEnd()
	}
	setProp(o, dtstart)
	return o
}

func cloneParams(in ical.Params) ical.Params {
	out := ical.Params{}
	for k, v := range in {
		out[k] = append([]string(nil), v...)
	}
	return out
}

// formatDuration renders d as an RFC 5545 DURATION such as "PT1H30M".
func formatDuration(d time.Duration) string {
	secs := int64(d / time.Second)
	days, secs := secs/86400, secs%86400
	h, m, s := secs/3600, secs%3600/60, secs%60
	out := "P"
	if days > 0 {
		out += strconv.FormatInt(days, 10) + "D"
	}
	if h+m+s > 0 || days == 0 {
		out += "T"
		if h > 0 {
			out += strconv.FormatInt(h, 10) + "H"
		}
		if m > 0 {
			out += strconv.FormatInt(m, 10) + "M"
		}
		if s > 0 || h+m == 0 {
			out += strconv.FormatInt(s, 10) + "S"
		}
	}
	return out
}
