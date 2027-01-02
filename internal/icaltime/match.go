package icaltime

import (
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-ical"
)

// Window boundary comparisons for the RFC 4791 9.9 predicates. A zero window
// bound is open: -infinity for Start, +infinity for End.

// windowStartBefore reports start < t.
func windowStartBefore(w Window, t time.Time) bool {
	return w.Start.IsZero() || w.Start.Before(t)
}

// windowStartAtOrBefore reports start <= t.
func windowStartAtOrBefore(w Window, t time.Time) bool {
	return w.Start.IsZero() || !t.Before(w.Start)
}

// windowEndAfter reports end > t.
func windowEndAfter(w Window, t time.Time) bool {
	return w.End.IsZero() || t.Before(w.End)
}

// windowEndAtOrAfter reports end >= t.
func windowEndAtOrAfter(w Window, t time.Time) bool {
	return w.End.IsZero() || !w.End.Before(t)
}

// MatchComponent implements the RFC 4791 9.9 component time-range table for
// VEVENT, VTODO, VJOURNAL, and VFREEBUSY. It reports whether any recurrence
// instance sourced from c satisfies the row for c's property state. The
// returned error is typed (EvalError) so the caller can apply its fail-open
// policy; an authoritative non-match returns a nil error.
func (e *Evaluator) MatchComponent(c *ical.Component, window Window) (bool, error) {
	if err := window.validate(); err != nil {
		return false, err
	}
	if c == nil {
		return false, invalidValuef("nil calendar component")
	}
	switch c.Name {
	case ical.CompEvent:
		return e.matchEvent(c, window)
	case ical.CompToDo:
		return e.matchToDo(c, window)
	case ical.CompJournal:
		return e.matchJournal(c, window)
	case ical.CompFreeBusy:
		return e.matchFreeBusy(c, window)
	default:
		return false, statusErrorf(StatusUnsupported, "component %s does not support time-range matching", c.Name)
	}
}

// matchAnyInstance reports whether any occurrence sourced from c itself is
// kept by the builder result. Override instances carry their own source
// component and are matched when that component is evaluated.
func matchAnyInstance(c *ical.Component, result Result) (bool, error) {
	if !result.Complete() {
		return false, result.Err
	}
	for _, instance := range result.Instances {
		if instance.Source == c {
			return true, nil
		}
	}
	return false, nil
}

// matchEvent implements the RFC 4791 9.9 VEVENT rows. Every row reduces to
// the generic occurrence overlap: an explicit DTEND or positive DURATION
// gives a span with strict boundaries, a DATE-TIME DTSTART without an end is
// a zero-length instance, and a DATE DTSTART without an end spans one day.
func (e *Evaluator) matchEvent(c *ical.Component, window Window) (bool, error) {
	return matchAnyInstance(c, e.MatchInstances(c, window))
}

// matchJournal implements the RFC 4791 9.9 VJOURNAL rows: a DATE-TIME DTSTART
// is a zero-length instance, a DATE DTSTART spans one day, and a VJOURNAL
// without DTSTART is authoritatively false rather than an incomplete
// evaluation.
func (e *Evaluator) matchJournal(c *ical.Component, window Window) (bool, error) {
	startProp, err := singleProperty(c, ical.PropDateTimeStart)
	if err != nil {
		return false, err
	}
	if startProp == nil {
		return false, nil
	}
	return matchAnyInstance(c, e.MatchInstances(c, window))
}

// MatchInstances returns the recurrence instances of c's series that satisfy
// the RFC 4791 9.9 component time-range predicate for window, selected by the
// row of c's property state. Instances sourced from override components are
// included; callers evaluating a single component filter by Instance.Source.
// VTODO rows without DTSTART or DUE (COMPLETED, CREATED, or no temporal
// properties) define no recurrence instances and return an empty complete
// result. The result status carries any evaluation error so callers can apply
// their fail-open policy.
func (e *Evaluator) MatchInstances(c *ical.Component, window Window) Result {
	if err := window.validate(); err != nil {
		return Result{Status: StatusOf(err), Err: err}
	}
	if c == nil {
		err := invalidValuef("nil calendar component")
		return Result{Status: StatusOf(err), Err: err}
	}
	switch c.Name {
	case ical.CompEvent:
		return e.Occurrences(c, window)
	case ical.CompJournal:
		startProp, err := singleProperty(c, ical.PropDateTimeStart)
		if err != nil {
			return Result{Status: StatusOf(err), Err: err}
		}
		if startProp == nil {
			return Result{Status: StatusResolved}
		}
		return e.Occurrences(c, window)
	case ical.CompToDo:
		return e.matchToDoInstancesResult(c, window)
	default:
		err := statusErrorf(StatusUnsupported, "component %s does not support time-range matching", c.Name)
		return Result{Status: StatusOf(err), Err: err}
	}
}

// matchToDo implements the RFC 4791 9.9 VTODO table exactly, including its
// inclusive boundaries. Rows are selected by the presence of DTSTART,
// DURATION, DUE, COMPLETED, and CREATED; property combinations the table does
// not define are invalid calendar data.
func (e *Evaluator) matchToDo(c *ical.Component, window Window) (bool, error) {
	dtstart, err := singleProperty(c, ical.PropDateTimeStart)
	if err != nil {
		return false, err
	}
	due, err := singleProperty(c, ical.PropDue)
	if err != nil {
		return false, err
	}
	duration, err := singleProperty(c, ical.PropDuration)
	if err != nil {
		return false, err
	}
	if dtstart != nil || due != nil || duration != nil {
		return matchAnyInstance(c, e.MatchInstances(c, window))
	}
	completed, err := singleProperty(c, ical.PropCompleted)
	if err != nil {
		return false, err
	}
	created, err := singleProperty(c, ical.PropCreated)
	if err != nil {
		return false, err
	}
	return e.matchToDoCompletedCreated(window, completed, created)
}

// matchToDoInstancesResult evaluates the RFC 4791 9.9 VTODO rows that define
// recurrence instances (DTSTART and/or DUE present) and returns the matching
// instances. Rows without DTSTART or DUE define no instances.
func (e *Evaluator) matchToDoInstancesResult(c *ical.Component, window Window) Result {
	keep, defined, err := componentRowKeep(c, window)
	if err != nil {
		return Result{Status: StatusOf(err), Err: err}
	}
	if !defined {
		return Result{Status: StatusResolved}
	}
	return e.occurrencesKeeping(c, window, keep)
}

// componentRowKeep returns the RFC 4791 9.9 row predicate for c's property
// state. defined is false for VTODO rows that define no recurrence instances
// (COMPLETED, CREATED, or no temporal properties) and for a VJOURNAL without
// DTSTART, whose row is authoritatively false.
func componentRowKeep(c *ical.Component, window Window) (keep func(start, end time.Time, id RecurrenceID, source *ical.Component) bool, defined bool, err error) {
	generic := func(start, end time.Time, id RecurrenceID, source *ical.Component) bool {
		return window.overlaps(start, end)
	}
	switch c.Name {
	case ical.CompEvent:
		return generic, true, nil
	case ical.CompJournal:
		startProp, err := singleProperty(c, ical.PropDateTimeStart)
		if err != nil {
			return nil, false, err
		}
		if startProp == nil {
			return nil, false, nil
		}
		return generic, true, nil
	case ical.CompToDo:
		dtstart, err := singleProperty(c, ical.PropDateTimeStart)
		if err != nil {
			return nil, false, err
		}
		due, err := singleProperty(c, ical.PropDue)
		if err != nil {
			return nil, false, err
		}
		duration, err := singleProperty(c, ical.PropDuration)
		if err != nil {
			return nil, false, err
		}
		switch {
		case dtstart != nil && duration != nil && due == nil:
			// (start <= DTSTART+DURATION) AND ((end > DTSTART) OR (end >= DTSTART+DURATION))
			return func(start, end time.Time, id RecurrenceID, source *ical.Component) bool {
				return windowStartAtOrBefore(window, end) && (windowEndAfter(window, start) || windowEndAtOrAfter(window, end))
			}, true, nil
		case dtstart != nil && duration == nil && due != nil:
			// ((start < DUE) OR (start <= DTSTART)) AND ((end > DTSTART) OR (end >= DUE))
			return func(start, end time.Time, id RecurrenceID, source *ical.Component) bool {
				return (windowStartBefore(window, end) || windowStartAtOrBefore(window, start)) &&
					(windowEndAfter(window, start) || windowEndAtOrAfter(window, end))
			}, true, nil
		case dtstart != nil && duration == nil && due == nil:
			// (start <= DTSTART) AND (end > DTSTART)
			return func(start, end time.Time, id RecurrenceID, source *ical.Component) bool {
				return windowStartAtOrBefore(window, start) && windowEndAfter(window, start)
			}, true, nil
		case dtstart == nil && duration == nil && due != nil:
			// (start < DUE) AND (end >= DUE); the instance is zero-length at DUE.
			return func(start, end time.Time, id RecurrenceID, source *ical.Component) bool {
				return windowStartBefore(window, start) && windowEndAtOrAfter(window, start)
			}, true, nil
		case dtstart == nil && duration == nil && due == nil:
			return nil, false, nil
		default:
			return nil, false, invalidValuef("VTODO property combination has no RFC 4791 9.9 time-range row")
		}
	default:
		return nil, false, statusErrorf(StatusUnsupported, "component %s does not support time-range matching", c.Name)
	}
}

// MatchOriginalOccurrence reports whether the original (pre-override)
// scheduled time of the instance identified by recurrenceID impacts window,
// tested with the master's RFC 4791 9.9 row. It implements the original-time
// half of the RFC 4791 9.6.6 limiting rule.
func (e *Evaluator) MatchOriginalOccurrence(master *ical.Component, recurrenceID WallTime, window Window) (bool, error) {
	if err := window.validate(); err != nil {
		return false, err
	}
	if master == nil || master.Props.Get(ical.PropRecurrenceID) != nil {
		return false, invalidValuef("original occurrence requires a recurrence master")
	}
	startProp, err := singleProperty(master, ical.PropDateTimeStart)
	if err != nil {
		return false, err
	}
	if startProp == nil {
		return false, invalidValuef("recurrence master has no DTSTART")
	}
	startWall, err := ParseWallTime(startProp)
	if err != nil {
		return false, err
	}
	if recurrenceID.Form != startWall.Form || recurrenceID.TZID != startWall.TZID {
		return false, invalidValuef("RECURRENCE-ID form does not match DTSTART")
	}
	keep, defined, err := componentRowKeep(master, window)
	if err != nil {
		return false, err
	}
	if !defined {
		return false, nil
	}
	masterTiming, _, err := e.timingForComponent(master, startWall)
	if err != nil {
		return false, err
	}
	value, err := e.resolveWall(recurrenceID, GapUsePreTransitionOffset)
	if err != nil {
		return false, err
	}
	end, _, err := e.endForInstanceWithWall(value, masterTiming)
	if err != nil {
		return false, err
	}
	return keep(value.Instant, end, RecurrenceID{Wall: recurrenceID}, master), nil
}

// matchToDoCompletedCreated implements the RFC 4791 9.9 VTODO rows for a
// to-do without DTSTART, DURATION, or DUE.
func (e *Evaluator) matchToDoCompletedCreated(window Window, completed, created *ical.Prop) (bool, error) {
	var completedAt, createdAt time.Time
	if completed != nil {
		value, err := e.DateTime(completed)
		if err != nil {
			return false, err
		}
		completedAt = value
	}
	if created != nil {
		value, err := e.DateTime(created)
		if err != nil {
			return false, err
		}
		createdAt = value
	}
	switch {
	case completed != nil && created != nil:
		// ((start <= CREATED) OR (start <= COMPLETED)) AND ((end >= CREATED) OR (end >= COMPLETED))
		return (windowStartAtOrBefore(window, createdAt) || windowStartAtOrBefore(window, completedAt)) &&
			(windowEndAtOrAfter(window, createdAt) || windowEndAtOrAfter(window, completedAt)), nil
	case completed != nil:
		// (start <= COMPLETED) AND (end >= COMPLETED)
		return windowStartAtOrBefore(window, completedAt) && windowEndAtOrAfter(window, completedAt), nil
	case created != nil:
		// (end > CREATED)
		return windowEndAfter(window, createdAt), nil
	default:
		// No temporal properties: the VTODO matches every time range.
		return true, nil
	}
}

// matchFreeBusy implements the RFC 4791 9.9 VFREEBUSY rows: DTSTART and DTEND
// together take priority with an inclusive DTEND boundary and DURATION
// ignored; otherwise each FREEBUSY period is tested with strict boundaries
// irrespective of its FBTYPE; with neither the result is false.
func (e *Evaluator) matchFreeBusy(c *ical.Component, window Window) (bool, error) {
	dtstart, err := singleProperty(c, ical.PropDateTimeStart)
	if err != nil {
		return false, err
	}
	dtend, err := singleProperty(c, ical.PropDateTimeEnd)
	if err != nil {
		return false, err
	}
	if dtstart != nil && dtend != nil {
		start, err := e.DateTime(dtstart)
		if err != nil {
			return false, err
		}
		end, err := e.DateTime(dtend)
		if err != nil {
			return false, err
		}
		// (start <= DTEND) AND (end > DTSTART)
		return windowStartAtOrBefore(window, end) && windowEndAfter(window, start), nil
	}
	var firstErr error
	for _, p := range c.Props.Values(ical.PropFreeBusy) {
		for _, period := range strings.Split(p.Value, ",") {
			span, err := e.Period(&p, strings.TrimSpace(period))
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			// (start < freebusy-period-end) AND (end > freebusy-period-start)
			if windowStartBefore(window, span.End) && windowEndAfter(window, span.Start) {
				return true, nil
			}
		}
	}
	if firstErr != nil {
		return false, firstErr
	}
	return false, nil
}

// MatchAlarm implements the RFC 4791 9.9 VALARM condition for an alarm
// component inside its parent: (start <= trigger-time) AND (end > trigger-time).
// A repeating alarm matches when at least one of its triggers matches; the
// trigger count is bounded by MaxRecurrenceInstances.
func (e *Evaluator) MatchAlarm(alarm, parent *ical.Component, window Window) (bool, error) {
	if err := window.validate(); err != nil {
		return false, err
	}
	if alarm == nil || parent == nil {
		return false, invalidValuef("nil alarm or parent component")
	}
	trigger, err := singleProperty(alarm, ical.PropTrigger)
	if err != nil {
		return false, err
	}
	if trigger == nil {
		return false, invalidValuef("VALARM has no TRIGGER property")
	}
	initial, err := e.alarmTriggerInstant(trigger, parent)
	if err != nil {
		return false, err
	}
	repeat, err := singleProperty(alarm, ical.PropRepeat)
	if err != nil {
		return false, err
	}
	delayProp, err := singleProperty(alarm, ical.PropDuration)
	if err != nil {
		return false, err
	}
	if repeat == nil || delayProp == nil {
		// RFC 5545 3.6.6: when either REPEAT or DURATION is absent the
		// alarm does not repeat beyond the initial trigger.
		return windowStartAtOrBefore(window, initial) && windowEndAfter(window, initial), nil
	}
	count, err := strconv.Atoi(strings.TrimSpace(repeat.Value))
	if err != nil || count < 0 {
		return false, invalidValuef("invalid VALARM REPEAT %q", repeat.Value)
	}
	if count > MaxRecurrenceInstances {
		return false, statusErrorf(StatusLimitExceeded, "VALARM REPEAT %d exceeds %d triggers", count, MaxRecurrenceInstances)
	}
	delay, err := parseSignedDuration(delayProp.Value)
	if err != nil {
		return false, err
	}
	absDelay := delay
	if absDelay < 0 {
		absDelay = -absDelay
	}
	if absDelay != 0 && time.Duration(count) > time.Duration(1<<63-1)/absDelay {
		return false, statusErrorf(StatusLimitExceeded, "VALARM repeat span exceeds the supported range")
	}
	instant := initial
	for i := 0; i <= count; i++ {
		if windowStartAtOrBefore(window, instant) && windowEndAfter(window, instant) {
			return true, nil
		}
		if delay > 0 && !window.End.IsZero() && !instant.Before(window.End) {
			break
		}
		if delay < 0 && !window.Start.IsZero() && instant.Before(window.Start) {
			break
		}
		instant = instant.Add(delay)
	}
	return false, nil
}

// alarmTriggerInstant resolves a VALARM TRIGGER to its initial UTC instant.
// An absolute TRIGGER (VALUE=DATE-TIME) is resolved directly; a relative
// DURATION trigger is applied to the parent's start (RELATED=START, the
// default) or end (RELATED=END) as RFC 5545 3.6.6 requires.
func (e *Evaluator) alarmTriggerInstant(trigger *ical.Prop, parent *ical.Component) (time.Time, error) {
	if strings.EqualFold(trigger.Params.Get(ical.ParamValue), "DATE-TIME") {
		return e.DateTime(trigger)
	}
	offset, err := parseSignedDuration(trigger.Value)
	if err != nil {
		return time.Time{}, invalidValuef("invalid VALARM TRIGGER %q", trigger.Value)
	}
	switch related := strings.ToUpper(trigger.Params.Get(ical.ParamRelated)); related {
	case "", "START":
		start, err := e.alarmParentStart(parent)
		if err != nil {
			return time.Time{}, err
		}
		return start.Add(offset), nil
	case "END":
		end, err := e.alarmParentEnd(parent)
		if err != nil {
			return time.Time{}, err
		}
		return end.Add(offset), nil
	default:
		return time.Time{}, invalidValuef("invalid VALARM TRIGGER RELATED %q", related)
	}
}

// alarmParentStart returns the parent's DTSTART instant. RFC 5545 3.6.6
// requires DTSTART for a START-related trigger.
func (e *Evaluator) alarmParentStart(parent *ical.Component) (time.Time, error) {
	prop, err := singleProperty(parent, ical.PropDateTimeStart)
	if err != nil {
		return time.Time{}, err
	}
	if prop == nil {
		return time.Time{}, invalidValuef("START-related VALARM trigger requires parent DTSTART")
	}
	return e.DateTime(prop)
}

// alarmParentEnd returns the parent's effective end instant: DTEND (VEVENT)
// or DUE (VTODO), or DTSTART+DURATION. RFC 5545 3.6.6 requires one of these
// for an END-related trigger.
func (e *Evaluator) alarmParentEnd(parent *ical.Component) (time.Time, error) {
	endProp, err := singleProperty(parent, ical.PropDateTimeEnd)
	if err != nil {
		return time.Time{}, err
	}
	if endProp == nil {
		endProp, err = singleProperty(parent, ical.PropDue)
		if err != nil {
			return time.Time{}, err
		}
	}
	if endProp != nil {
		return e.DateTime(endProp)
	}
	start, ok, err := e.effectiveEndInstant(parent)
	if err != nil {
		return time.Time{}, err
	}
	if !ok {
		return time.Time{}, invalidValuef("END-related VALARM trigger requires parent DTEND, DUE, or DTSTART with DURATION")
	}
	return start, nil
}

// MatchProperty implements the RFC 4791 9.9 property time-range condition
// (start <= date-time) AND (end > date-time) for the named property of c.
// For the recurrence-timing properties DTSTART, DTEND, and DUE on a component
// that belongs to a recurrence series, the effective value of every instance
// is tested, as the RFC 4791 9.9 preamble requires; instance ends come from
// each instance's own source component, including duration inheritance.
// When the literal property is absent, the effective DTEND of a VEVENT or DUE
// of a VTODO derived from DTSTART+DURATION is tested instead, as RFC 4791 9.9
// requires; an absent property with no effective value is authoritatively
// false. When no literal value matches, the first resolution error is
// returned so the caller can apply its fail-open policy.
func (e *Evaluator) MatchProperty(c *ical.Component, name string, window Window) (bool, error) {
	if err := window.validate(); err != nil {
		return false, err
	}
	if c == nil {
		return false, invalidValuef("nil calendar component")
	}
	name = strings.ToUpper(name)
	if recurrencePropertyName(c, name) && e.inRecurrenceSeries(c) {
		return e.matchSeriesProperty(c, name, window)
	}
	props := c.Props.Values(name)
	var firstErr error
	for i := range props {
		value, err := e.DateTime(&props[i])
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if windowStartAtOrBefore(window, value) && windowEndAfter(window, value) {
			return true, nil
		}
	}
	if len(props) > 0 {
		if firstErr != nil {
			return false, firstErr
		}
		return false, nil
	}
	if !effectiveEndName(c, name) {
		return false, nil
	}
	end, ok, err := e.effectiveEndInstant(c)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, nil
	}
	return windowStartAtOrBefore(window, end) && windowEndAfter(window, end), nil
}

// effectiveEndName reports whether RFC 4791 9.9 defines an effective value
// for the named property on this component: DTEND on a VEVENT and DUE on a
// VTODO, both derived from DTSTART+DURATION when the explicit property is
// absent.
func effectiveEndName(c *ical.Component, name string) bool {
	switch c.Name {
	case ical.CompEvent:
		return name == ical.PropDateTimeEnd
	case ical.CompToDo:
		return name == ical.PropDue
	default:
		return false
	}
}

// effectiveEndInstant derives the effective end instant from DTSTART+DURATION
// when the explicit DTEND/DUE property is absent. It reports false when the
// component has no DTSTART or no DURATION.
func (e *Evaluator) effectiveEndInstant(c *ical.Component) (time.Time, bool, error) {
	startProp, err := singleProperty(c, ical.PropDateTimeStart)
	if err != nil {
		return time.Time{}, false, err
	}
	durationProp, err := singleProperty(c, ical.PropDuration)
	if err != nil {
		return time.Time{}, false, err
	}
	if startProp == nil || durationProp == nil {
		return time.Time{}, false, nil
	}
	startWall, err := ParseWallTime(startProp)
	if err != nil {
		return time.Time{}, false, err
	}
	days, clock, err := parsePositiveDuration(durationProp.Value)
	if err != nil {
		return time.Time{}, false, err
	}
	var span timing
	if startWall.Form == FormDate {
		if clock != 0 {
			return time.Time{}, false, invalidValuef("DATE DURATION cannot contain clock time")
		}
		span = timing{kind: timingDate, days: days}
	} else {
		span = timing{kind: timingNominal, days: days, clock: clock}
	}
	start, err := e.resolveWall(startWall, GapUsePreTransitionOffset)
	if err != nil {
		return time.Time{}, false, err
	}
	end, err := e.endForInstance(start, span)
	if err != nil {
		return time.Time{}, false, err
	}
	return end, true, nil
}

// recurrencePropertyName reports whether name is a recurrence-timing property
// whose effective value RFC 4791 9.9 infers per recurrence instance for c's
// component type: DTSTART for VEVENT/VTODO/VJOURNAL, DTEND for VEVENT, and DUE
// for VTODO.
func recurrencePropertyName(c *ical.Component, name string) bool {
	switch name {
	case ical.PropDateTimeStart:
		return c.Name == ical.CompEvent || c.Name == ical.CompToDo || c.Name == ical.CompJournal
	case ical.PropDateTimeEnd:
		return c.Name == ical.CompEvent
	case ical.PropDue:
		return c.Name == ical.CompToDo
	default:
		return false
	}
}

// inRecurrenceSeries reports whether c belongs to a recurrence series: it
// carries recurrence properties or a RECURRENCE-ID, or a sibling component
// with the same UID and name carries a RECURRENCE-ID.
func (e *Evaluator) inRecurrenceSeries(c *ical.Component) bool {
	if c.Props.Get(ical.PropRecurrenceRule) != nil || c.Props.Get(ical.PropRecurrenceDates) != nil || c.Props.Get(ical.PropRecurrenceID) != nil {
		return true
	}
	if e.object == nil {
		return false
	}
	uid, err := c.Props.Text(ical.PropUID)
	if err != nil || uid == "" {
		return false
	}
	for _, sibling := range e.object.Children {
		if sibling == c || sibling.Name != c.Name || sibling.Props.Get(ical.PropRecurrenceID) == nil {
			continue
		}
		otherUID, err := sibling.Props.Text(ical.PropUID)
		if err == nil && otherUID == uid {
			return true
		}
	}
	return false
}

// seriesEndDefined reports whether the series c belongs to defines an
// effective end (DTEND, DUE, or DURATION) for its instances. An override
// without its own end properties inherits the master's timing.
func (e *Evaluator) seriesEndDefined(c *ical.Component) bool {
	hasEnd := func(x *ical.Component) bool {
		return x.Props.Get(ical.PropDateTimeEnd) != nil || x.Props.Get(ical.PropDue) != nil || x.Props.Get(ical.PropDuration) != nil
	}
	if hasEnd(c) {
		return true
	}
	if c.Props.Get(ical.PropRecurrenceID) != nil && e.object != nil {
		if master := SeriesMaster(e.object.Children, c); master != nil && hasEnd(master) {
			return true
		}
	}
	return false
}

// matchSeriesProperty evaluates a recurrence-timing property filter over
// every instance of c's series. DTSTART tests each instance start whose
// source component carries DTSTART; DTEND and DUE test each instance's
// effective end, which the occurrence engine derives from the instance
// source's explicit end or duration, including master timing inheritance.
func (e *Evaluator) matchSeriesProperty(c *ical.Component, name string, window Window) (bool, error) {
	var keep func(start, end time.Time, id RecurrenceID, source *ical.Component) bool
	if name == ical.PropDateTimeStart {
		keep = func(start, end time.Time, id RecurrenceID, source *ical.Component) bool {
			if source.Props.Get(ical.PropDateTimeStart) == nil {
				return false
			}
			return windowStartAtOrBefore(window, start) && windowEndAfter(window, start)
		}
	} else {
		if !e.seriesEndDefined(c) {
			return false, nil
		}
		keep = func(start, end time.Time, id RecurrenceID, source *ical.Component) bool {
			return windowStartAtOrBefore(window, end) && windowEndAfter(window, end)
		}
	}
	result := e.occurrencesKeeping(c, window, keep)
	if !result.Complete() {
		return false, result.Err
	}
	return len(result.Instances) > 0, nil
}

// MatchRangeImpact reports whether a RANGE=THISANDFUTURE override impacts
// window through any affected instance, per RFC 4791 9.6.6 and RFC 5545
// 3.8.4.4: an affected instance is one whose recurrence identity is the
// override's RECURRENCE-ID or later, and it impacts the window when either
// its original (pre-override) scheduled time or its shifted scheduled time
// satisfies the master's RFC 4791 9.9 row. Separate override components are
// not affected and are excluded. The override's own current instance is
// tested separately through MatchComponent.
func (e *Evaluator) MatchRangeImpact(master, override *ical.Component, window Window) (bool, error) {
	if err := window.validate(); err != nil {
		return false, err
	}
	if master == nil || override == nil {
		return false, invalidValuef("nil master or override component")
	}
	ridProp, err := singleProperty(override, ical.PropRecurrenceID)
	if err != nil {
		return false, err
	}
	if ridProp == nil || !strings.EqualFold(ridProp.Params.Get(ical.ParamRange), "THISANDFUTURE") {
		return false, invalidValuef("override is not a RANGE=THISANDFUTURE override")
	}
	rid, err := ParseWallTime(ridProp)
	if err != nil {
		return false, err
	}
	startProp, err := singleProperty(master, ical.PropDateTimeStart)
	if err != nil {
		return false, err
	}
	if startProp == nil {
		return false, invalidValuef("recurrence master has no DTSTART")
	}
	masterStart, err := ParseWallTime(startProp)
	if err != nil {
		return false, err
	}
	masterTiming, _, err := e.timingForComponent(master, masterStart)
	if err != nil {
		return false, err
	}
	keep, defined, err := componentRowKeep(master, window)
	if err != nil {
		return false, err
	}
	if !defined {
		return false, nil
	}
	// Validate the range override form (DTSTART presence, form and zone
	// match); the shifted pass below lets the engine derive the shift itself.
	probe := newOccurrenceBuilder(e, window)
	if _, err := e.computeRangeShift(probe, masterStart, masterTiming, &rangeOverride{component: override, rid: rid}); err != nil {
		return false, err
	}
	// The range identity's own original scheduled time.
	originalStart, err := e.resolveWall(rid, GapUsePreTransitionOffset)
	if err != nil {
		return false, err
	}
	originalEnd, _, err := e.endForInstanceWithWall(originalStart, masterTiming)
	if err != nil {
		return false, err
	}
	if keep(originalStart.Instant, originalEnd, RecurrenceID{Wall: rid}, master) {
		return true, nil
	}
	affected := func(id RecurrenceID, source *ical.Component) bool {
		return source == master && id.Wall.Naive().After(rid.Naive())
	}
	// Original scheduled times of later affected instances: generate the
	// master series with the range shift disabled.
	original := newOccurrenceBuilderKeeping(e, window, func(start, end time.Time, id RecurrenceID, source *ical.Component) bool {
		return affected(id, source) && keep(start, end, id, source)
	})
	original.disableRangeShift = true
	originalResult := e.occurrencesWith(master, original)
	if !originalResult.Complete() {
		return false, originalResult.Err
	}
	if len(originalResult.Instances) > 0 {
		return true, nil
	}
	// Shifted scheduled times of later affected instances: the engine applies
	// the range shift before the keep predicate sees each instance.
	shifted := newOccurrenceBuilderKeeping(e, window, func(start, end time.Time, id RecurrenceID, source *ical.Component) bool {
		return affected(id, source) && keep(start, end, id, source)
	})
	shiftedResult := e.occurrencesWith(master, shifted)
	if !shiftedResult.Complete() {
		return false, shiftedResult.Err
	}
	return len(shiftedResult.Instances) > 0, nil
}
