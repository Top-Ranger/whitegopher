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
	return matchAnyInstance(c, e.Occurrences(c, window))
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
	return matchAnyInstance(c, e.Occurrences(c, window))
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
	completed, err := singleProperty(c, ical.PropCompleted)
	if err != nil {
		return false, err
	}
	created, err := singleProperty(c, ical.PropCreated)
	if err != nil {
		return false, err
	}
	switch {
	case dtstart != nil && duration != nil && due == nil:
		// (start <= DTSTART+DURATION) AND ((end > DTSTART) OR (end >= DTSTART+DURATION))
		return e.matchToDoInstances(c, window, func(start, end time.Time) bool {
			return windowStartAtOrBefore(window, end) && (windowEndAfter(window, start) || windowEndAtOrAfter(window, end))
		})
	case dtstart != nil && duration == nil && due != nil:
		// ((start < DUE) OR (start <= DTSTART)) AND ((end > DTSTART) OR (end >= DUE))
		return e.matchToDoInstances(c, window, func(start, end time.Time) bool {
			return (windowStartBefore(window, end) || windowStartAtOrBefore(window, start)) &&
				(windowEndAfter(window, start) || windowEndAtOrAfter(window, end))
		})
	case dtstart != nil && duration == nil && due == nil:
		// (start <= DTSTART) AND (end > DTSTART)
		return e.matchToDoInstances(c, window, func(start, end time.Time) bool {
			return windowStartAtOrBefore(window, start) && windowEndAfter(window, start)
		})
	case dtstart == nil && duration == nil && due != nil:
		// (start < DUE) AND (end >= DUE); the instance is zero-length at DUE.
		return e.matchToDoInstances(c, window, func(start, end time.Time) bool {
			return windowStartBefore(window, start) && windowEndAtOrAfter(window, start)
		})
	case dtstart == nil && duration == nil && due == nil:
		return e.matchToDoCompletedCreated(window, completed, created)
	default:
		return false, invalidValuef("VTODO property combination has no RFC 4791 9.9 time-range row")
	}
}

// matchToDoInstances evaluates a VTODO row over every recurrence instance.
// The builder keeps instances by the row predicate with a relaxed stop so
// inclusive window-edge instances are not pruned before the predicate sees
// them.
func (e *Evaluator) matchToDoInstances(c *ical.Component, window Window, keep func(start, end time.Time) bool) (bool, error) {
	return matchAnyInstance(c, e.occurrencesKeeping(c, window, keep))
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
// When the literal property is absent, the effective DTEND of a VEVENT or DUE
// of a VTODO derived from DTSTART+DURATION is tested instead, as RFC 4791 9.9
// requires; an absent property with no effective value is authoritatively
// false. When no literal value matches, the first resolution error is
// returned so the caller can apply its fail-open policy. Recurrence instances
// are not expanded here.
func (e *Evaluator) MatchProperty(c *ical.Component, name string, window Window) (bool, error) {
	if err := window.validate(); err != nil {
		return false, err
	}
	if c == nil {
		return false, invalidValuef("nil calendar component")
	}
	props := c.Props.Values(strings.ToUpper(name))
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
	if !effectiveEndName(c, strings.ToUpper(name)) {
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
