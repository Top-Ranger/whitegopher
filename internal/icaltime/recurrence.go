package icaltime

import (
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/emersion/go-ical"
)

const MaxRecurrenceInstances = 10000

// MaxRecurrenceWorkPerObject caps the total number of wall-time resolution
// steps across all components of a single calendar object. It is enforced
// by the Evaluator on every resolve, independent of the per-component
// MaxRecurrenceInstances cap, so an object cannot multiply its work by
// spreading recurrence rules across many components. The value allows
// roughly 10 components to each reach the per-component cap while keeping
// total work bounded for maliciously crafted objects.
const MaxRecurrenceWorkPerObject = 100000

type RecurrenceID struct {
	Wall WallTime
}

func (id RecurrenceID) String() string {
	return id.Wall.String()
}

type Instance struct {
	Start        time.Time
	End          time.Time
	StartWall    WallTime
	EndWall      WallTime
	RecurrenceID RecurrenceID
	Source       *ical.Component
}

type Window struct {
	Start time.Time
	End   time.Time
}

type occurrenceBuilder struct {
	evaluator *Evaluator
	window    Window
	keep      func(start, end time.Time, id RecurrenceID, source *ical.Component) bool
	stop      func(instant time.Time) bool
	instances map[RecurrenceID]Instance
	work      int
	// master is the series master whose instances this builder generates;
	// range shifts apply only to instances sourced from it.
	master *ical.Component
	// rangeShift is the RANGE=THISANDFUTURE adjustment of this series, or
	// nil. disableRangeShift suppresses it for original-time evaluation.
	rangeShift       *rangeShift
	disableRangeShift bool
}

// rangeShift is a RANGE=THISANDFUTURE adjustment (RFC 5545 3.8.4.4): instances
// whose recurrence identity is after rid are rescheduled by shift and get
// timing as their duration. Identities themselves never change.
type rangeShift struct {
	rid    WallTime
	shift  time.Duration
	timing timing
}

func newOccurrenceBuilder(evaluator *Evaluator, window Window) *occurrenceBuilder {
	return &occurrenceBuilder{
		evaluator: evaluator,
		window:    window,
		keep: func(start, end time.Time, id RecurrenceID, source *ical.Component) bool {
			return window.overlaps(start, end)
		},
		stop: window.stop,
		instances: make(map[RecurrenceID]Instance),
	}
}

// newOccurrenceBuilderKeeping builds a builder that keeps the instances
// satisfying keep instead of the generic window overlap, and stops expansion
// only once an instance starts after the window end. Component predicates
// with inclusive boundaries (RFC 4791 9.9 VTODO) can match an instance that
// touches the window edge, which the generic overlap would prune.
func newOccurrenceBuilderKeeping(evaluator *Evaluator, window Window, keep func(start, end time.Time, id RecurrenceID, source *ical.Component) bool) *occurrenceBuilder {
	builder := newOccurrenceBuilder(evaluator, window)
	builder.keep = keep
	builder.stop = func(instant time.Time) bool {
		return !window.End.IsZero() && instant.After(window.End)
	}
	return builder
}

func (w Window) validate() error {
	if !w.Start.IsZero() && !w.End.IsZero() && !w.End.After(w.Start) {
		return invalidValuef("time-range window end must be after its start")
	}
	return nil
}

func (w Window) stop(instant time.Time) bool {
	return !w.End.IsZero() && !instant.Before(w.End)
}

func (w Window) overlaps(start, end time.Time) bool {
	if start.Equal(end) {
		return (w.Start.IsZero() || !start.Before(w.Start)) && !w.stop(start)
	}
	if w.stop(start) {
		return false
	}
	return w.Start.IsZero() || end.After(w.Start)
}

func (b *occurrenceBuilder) resolve(wall WallTime, gap GapPolicy) (ResolvedValue, error) {
	if b.work >= MaxRecurrenceInstances {
		return ResolvedValue{}, statusErrorf(StatusLimitExceeded, "recurrence work exceeded %d instances", MaxRecurrenceInstances)
	}
	b.work++
	if b.evaluator.workCount >= MaxRecurrenceWorkPerObject {
		return ResolvedValue{}, statusErrorf(StatusLimitExceeded, "recurrence work exceeded %d instances per object", MaxRecurrenceWorkPerObject)
	}
	b.evaluator.workCount++
	return b.evaluator.resolveWall(wall, gap)
}

// rangeAdjust returns the range shift applicable to an instance with the
// given identity and source, or nil. Only master-sourced instances with an
// identity after the range override's RECURRENCE-ID are affected; the range
// override's own instance and separate override components are not.
func (b *occurrenceBuilder) rangeAdjust(id RecurrenceID, source *ical.Component) *rangeShift {
	if b.rangeShift == nil || source != b.master {
		return nil
	}
	if !id.Wall.Naive().After(b.rangeShift.rid.Naive()) {
		return nil
	}
	return b.rangeShift
}

// applyShift reschedules a resolved start by shift, recomputing the wall time
// in the start's own form and zone so the identity form is preserved.
func (b *occurrenceBuilder) applyShift(start ResolvedValue, shift time.Duration) (ResolvedValue, error) {
	instant := start.Instant.Add(shift)
	wall, err := b.evaluator.wallForInstant(instant, start.Wall.Form, start.Wall.TZID)
	if err != nil {
		return ResolvedValue{}, err
	}
	return ResolvedValue{Wall: wall, Instant: instant}, nil
}

func (b *occurrenceBuilder) add(start ResolvedValue, id RecurrenceID, source *ical.Component, duration timing) error {
	if rs := b.rangeAdjust(id, source); rs != nil {
		shifted, err := b.applyShift(start, rs.shift)
		if err != nil {
			return err
		}
		start = shifted
		duration = rs.timing
	}
	if b.stop(start.Instant) {
		return nil
	}
	end, endWall, err := b.evaluator.endForInstanceWithWall(start, duration)
	if err != nil {
		return err
	}
	if !b.keep(start.Instant, end, id, source) {
		return nil
	}
	if _, exists := b.instances[id]; !exists {
		b.instances[id] = Instance{
			Start:        start.Instant,
			End:          end,
			StartWall:    start.Wall,
			EndWall:      endWall,
			RecurrenceID: id,
			Source:       source,
		}
	}
	return nil
}

func (b *occurrenceBuilder) result(err error) Result {
	status := StatusResolved
	if err != nil {
		status = StatusOf(err)
	}
	instances := make([]Instance, 0, len(b.instances))
	for _, instance := range b.instances {
		instances = append(instances, instance)
	}
	sort.Slice(instances, func(i, j int) bool {
		if !instances[i].Start.Equal(instances[j].Start) {
			return instances[i].Start.Before(instances[j].Start)
		}
		if !instances[i].End.Equal(instances[j].End) {
			return instances[i].End.Before(instances[j].End)
		}
		return instances[i].RecurrenceID.String() < instances[j].RecurrenceID.String()
	})
	return Result{Instances: instances, Status: status, Err: err}
}

func (e *Evaluator) Occurrences(component *ical.Component, window Window) Result {
	return e.occurrencesWith(component, newOccurrenceBuilder(e, window))
}

// occurrencesKeeping is like Occurrences but keeps the instances satisfying
// keep instead of the generic window overlap, so component predicates with
// inclusive boundaries see instances that touch the window edge.
func (e *Evaluator) occurrencesKeeping(component *ical.Component, window Window, keep func(start, end time.Time, id RecurrenceID, source *ical.Component) bool) Result {
	return e.occurrencesWith(component, newOccurrenceBuilderKeeping(e, window, keep))
}

func (e *Evaluator) occurrencesWith(component *ical.Component, builder *occurrenceBuilder) Result {
	if err := builder.window.validate(); err != nil {
		return builder.result(err)
	}
	if component == nil {
		return builder.result(invalidValuef("nil calendar component"))
	}
	switch component.Name {
	case ical.CompEvent, ical.CompToDo, ical.CompJournal:
	default:
		return builder.result(statusErrorf(StatusUnsupported, "component %s does not support occurrence expansion", component.Name))
	}
	if err := validateRecurrenceRange(component); err != nil {
		return builder.result(err)
	}
	if component.Props.Get(ical.PropRecurrenceID) != nil {
		return e.occurrencesSingle(component, builder)
	}
	startProp, err := singleProperty(component, ical.PropDateTimeStart)
	if err != nil {
		return builder.result(err)
	}
	if startProp == nil {
		due, err := singleProperty(component, ical.PropDue)
		if err != nil {
			return builder.result(err)
		}
		if component.Name == ical.CompToDo && due != nil && component.Props.Get(ical.PropRecurrenceRule) == nil && component.Props.Get(ical.PropRecurrenceDates) == nil {
			wall, err := ParseWallTime(due)
			if err != nil {
				return builder.result(err)
			}
			value, err := builder.resolve(wall, GapUsePreTransitionOffset)
			if err != nil {
				return builder.result(err)
			}
			if !componentCancelled(component) {
				if err := builder.add(value, RecurrenceID{Wall: wall}, component, timing{kind: timingZero}); err != nil {
					return builder.result(err)
				}
			}
			return builder.result(nil)
		}
		return builder.result(invalidValuef("component %s has no DTSTART", component.Name))
	}
	startWall, err := ParseWallTime(startProp)
	if err != nil {
		return builder.result(err)
	}
	masterTiming, _, err := e.timingForComponent(component, startWall)
	if err != nil {
		return builder.result(err)
	}
	rdates, err := parseDateList(component.Props.Values(ical.PropRecurrenceDates), true)
	if err != nil {
		return builder.result(err)
	}
	exdates, err := parseDateList(component.Props.Values(ical.PropExceptionDates), false)
	if err != nil {
		return builder.result(err)
	}
	excluded := make(map[RecurrenceID]struct{}, len(exdates))
	for _, wall := range exdates {
		excluded[RecurrenceID{Wall: wall}] = struct{}{}
	}
	overrides, rangeOv, err := e.overridesFor(component, startWall)
	if err != nil {
		return builder.result(err)
	}
	builder.master = component
	if rangeOv != nil && !builder.disableRangeShift {
		rs, err := e.computeRangeShift(builder, startWall, masterTiming, rangeOv)
		if err != nil {
			return builder.result(err)
		}
		builder.rangeShift = rs
	}
	ruleProp, err := singleProperty(component, ical.PropRecurrenceRule)
	if err != nil {
		return builder.result(err)
	}
	rule, err := parseRecurrenceRule(ruleProp, startWall)
	if err != nil {
		return builder.result(err)
	}
	if err := e.validateUntil(startWall, rule); err != nil {
		return builder.result(err)
	}
	cancelled := componentCancelled(component)
	addExplicit := func(wall WallTime) error {
		value, err := builder.resolve(wall, GapUsePreTransitionOffset)
		if err != nil {
			return err
		}
		id := RecurrenceID{Wall: wall}
		_, excludedDate := excluded[id]
		_, overridden := overrides[id]
		if cancelled || excludedDate || overridden {
			return nil
		}
		return builder.add(value, id, component, masterTiming)
	}
	if rule == nil {
		if err := addExplicit(startWall); err != nil {
			return builder.result(err)
		}
	} else if err := e.expandRule(builder, component, startWall, masterTiming, rule, excluded, overrides, cancelled); err != nil {
		return builder.result(err)
	}
	sort.Slice(rdates, func(i, j int) bool { return rdates[i].String() < rdates[j].String() })
	for _, wall := range rdates {
		if err := addExplicit(wall); err != nil {
			return builder.result(err)
		}
	}
	if err := e.addOverrides(builder, startWall, masterTiming, overrides); err != nil {
		return builder.result(err)
	}
	return builder.result(nil)
}

func (e *Evaluator) InstanceForStart(master *ical.Component, start WallTime) (Instance, error) {
	if master == nil {
		return Instance{}, invalidValuef("nil calendar component")
	}
	startProp, err := singleProperty(master, ical.PropDateTimeStart)
	if err != nil {
		return Instance{}, err
	}
	if startProp == nil {
		return Instance{}, invalidValuef("component %s has no DTSTART", master.Name)
	}
	masterStart, err := ParseWallTime(startProp)
	if err != nil {
		return Instance{}, err
	}
	if start.Form != masterStart.Form || start.TZID != masterStart.TZID {
		return Instance{}, invalidValuef("instance start form does not match DTSTART")
	}
	masterTiming, _, err := e.timingForComponent(master, masterStart)
	if err != nil {
		return Instance{}, err
	}
	resolved, err := e.resolveWall(start, GapUsePreTransitionOffset)
	if err != nil {
		return Instance{}, err
	}
	end, endWall, err := e.endForInstanceWithWall(resolved, masterTiming)
	if err != nil {
		return Instance{}, err
	}
	return Instance{
		Start:        resolved.Instant,
		End:          end,
		StartWall:    start,
		EndWall:      endWall,
		RecurrenceID: RecurrenceID{Wall: start},
		Source:       master,
	}, nil
}

func (e *Evaluator) OriginalOccurrence(master *ical.Component, recurrenceID WallTime, window Window) Result {
	builder := newOccurrenceBuilder(e, window)
	if err := window.validate(); err != nil {
		return builder.result(err)
	}
	if master == nil || master.Props.Get(ical.PropRecurrenceID) != nil {
		return builder.result(invalidValuef("original occurrence requires a recurrence master"))
	}
	startProp, err := singleProperty(master, ical.PropDateTimeStart)
	if err != nil {
		return builder.result(err)
	}
	if startProp == nil {
		return builder.result(invalidValuef("recurrence master has no DTSTART"))
	}
	startWall, err := ParseWallTime(startProp)
	if err != nil {
		return builder.result(err)
	}
	if recurrenceID.Form != startWall.Form || recurrenceID.TZID != startWall.TZID {
		return builder.result(invalidValuef("RECURRENCE-ID form does not match DTSTART"))
	}
	masterTiming, _, err := e.timingForComponent(master, startWall)
	if err != nil {
		return builder.result(err)
	}
	value, err := builder.resolve(recurrenceID, GapUsePreTransitionOffset)
	if err != nil {
		return builder.result(err)
	}
	if err := builder.add(value, RecurrenceID{Wall: recurrenceID}, master, masterTiming); err != nil {
		return builder.result(err)
	}
	return builder.result(nil)
}

func (e *Evaluator) expandRule(builder *occurrenceBuilder, component *ical.Component, start WallTime, masterTiming timing, parsed *parsedRule, excluded map[RecurrenceID]struct{}, overrides map[RecurrenceID]*ical.Component, cancelled bool) error {
	next := parsed.rule.Iterator()
	validCount := 0
	for {
		naive, ok := next()
		if !ok {
			return nil
		}
		wall := wallFromTime(naive, start.Form, start.TZID)
		if start.Form != FormZoned && parsed.hasUntil && wall.Naive().After(parsed.until.Naive()) {
			return nil
		}
		value, err := builder.resolve(wall, GapReject)
		if errors.Is(err, ErrNonexistentWallTime) {
			continue
		}
		if err != nil {
			return err
		}
		if start.Form == FormZoned && parsed.hasUntil && value.Instant.After(parsed.until.Naive()) {
			return nil
		}
		stopInstant := value.Instant
		if rs := builder.rangeAdjust(RecurrenceID{Wall: wall}, component); rs != nil {
			stopInstant = value.Instant.Add(rs.shift)
		}
		if builder.stop(stopInstant) {
			return nil
		}
		validCount++
		id := RecurrenceID{Wall: wall}
		_, excludedDate := excluded[id]
		_, overridden := overrides[id]
		if !cancelled && !excludedDate && !overridden {
			if err := builder.add(value, id, component, masterTiming); err != nil {
				return err
			}
		}
		if parsed.count > 0 && validCount >= parsed.count {
			return nil
		}
	}
}

func (e *Evaluator) occurrencesSingle(component *ical.Component, builder *occurrenceBuilder) Result {
	if component.Props.Get(ical.PropRecurrenceRule) != nil || component.Props.Get(ical.PropRecurrenceDates) != nil {
		return builder.result(statusErrorf(StatusUnsupported, "recurrence rules on an override are not implemented"))
	}
	ridProp, err := singleProperty(component, ical.PropRecurrenceID)
	if err != nil {
		return builder.result(err)
	}
	rid, err := ParseWallTime(ridProp)
	if err != nil {
		return builder.result(err)
	}
	startProp, err := singleProperty(component, ical.PropDateTimeStart)
	if err != nil {
		return builder.result(err)
	}
	dueOnly := false
	if startProp == nil && component.Name == ical.CompToDo {
		startProp, err = singleProperty(component, ical.PropDue)
		if err != nil {
			return builder.result(err)
		}
		dueOnly = startProp != nil
	}
	if startProp == nil {
		return builder.result(invalidValuef("override has no DTSTART"))
	}
	startWall, err := ParseWallTime(startProp)
	if err != nil {
		return builder.result(err)
	}
	duration := timing{kind: timingZero}
	if !dueOnly {
		duration, _, err = e.timingForComponent(component, startWall)
		if err != nil {
			return builder.result(err)
		}
	}
	value, err := builder.resolve(startWall, GapUsePreTransitionOffset)
	if err != nil {
		return builder.result(err)
	}
	if !componentCancelled(component) {
		if err := builder.add(value, RecurrenceID{Wall: rid}, component, duration); err != nil {
			return builder.result(err)
		}
	}
	return builder.result(nil)
}

// computeRangeShift derives the RANGE=THISANDFUTURE adjustment of a series:
// the instant difference between the override's DTSTART and the original
// start of its recurrence identity, plus the duration affected instances
// inherit (the override's own timing, or the master's when it defines none).
func (e *Evaluator) computeRangeShift(b *occurrenceBuilder, masterStart WallTime, masterTiming timing, ro *rangeOverride) (*rangeShift, error) {
	if ro.rid.TZID != masterStart.TZID {
		return nil, invalidValuef("range override RECURRENCE-ID zone does not match DTSTART")
	}
	overrideStartProp, err := singleProperty(ro.component, ical.PropDateTimeStart)
	if err != nil {
		return nil, err
	}
	overrideStartWall, err := ParseWallTime(overrideStartProp)
	if err != nil {
		return nil, err
	}
	if overrideStartWall.Form != masterStart.Form || overrideStartWall.TZID != masterStart.TZID {
		return nil, invalidValuef("range override DTSTART form does not match the master")
	}
	originalStart, err := b.resolve(ro.rid, GapUsePreTransitionOffset)
	if err != nil {
		return nil, err
	}
	overrideStart, err := b.resolve(overrideStartWall, GapUsePreTransitionOffset)
	if err != nil {
		return nil, err
	}
	timing, custom, err := e.timingForComponent(ro.component, overrideStartWall)
	if err != nil {
		return nil, err
	}
	if !custom {
		timing = masterTiming
	}
	return &rangeShift{rid: ro.rid, shift: overrideStart.Instant.Sub(originalStart.Instant), timing: timing}, nil
}

// rangeOverride is a RANGE=THISANDFUTURE override component with its
// recurrence identity.
type rangeOverride struct {
	component *ical.Component
	rid       WallTime
}

func (e *Evaluator) overridesFor(master *ical.Component, start WallTime) (map[RecurrenceID]*ical.Component, *rangeOverride, error) {
	overrides := make(map[RecurrenceID]*ical.Component)
	var rangeOv *rangeOverride
	if e.object == nil {
		return overrides, nil, nil
	}
	uid, err := master.Props.Text(ical.PropUID)
	if err != nil {
		return nil, nil, invalidValuef("invalid UID: %v", err)
	}
	if uid == "" {
		return overrides, nil, nil
	}
	for _, candidate := range e.object.Children {
		if candidate == nil || candidate == master || candidate.Name != master.Name {
			continue
		}
		otherUID, err := candidate.Props.Text(ical.PropUID)
		if err != nil {
			return nil, nil, invalidValuef("invalid UID: %v", err)
		}
		if otherUID != uid || candidate.Props.Get(ical.PropRecurrenceID) == nil {
			continue
		}
		if err := validateRecurrenceRange(candidate); err != nil {
			return nil, nil, err
		}
		if candidate.Props.Get(ical.PropRecurrenceRule) != nil || candidate.Props.Get(ical.PropRecurrenceDates) != nil {
			return nil, nil, statusErrorf(StatusUnsupported, "recurrence rules on an override are not implemented")
		}
		ridProp, err := singleProperty(candidate, ical.PropRecurrenceID)
		if err != nil {
			return nil, nil, err
		}
		rid, err := ParseWallTime(ridProp)
		if err != nil {
			return nil, nil, err
		}
		if rid.Form != start.Form {
			return nil, nil, invalidValuef("override RECURRENCE-ID form does not match DTSTART")
		}
		id := RecurrenceID{Wall: rid}
		if _, exists := overrides[id]; exists {
			return nil, nil, invalidValuef("duplicate override for recurrence %s", id.String())
		}
		if len(overrides) >= MaxRecurrenceInstances {
			return nil, nil, statusErrorf(StatusLimitExceeded, "override count exceeds %d instances", MaxRecurrenceInstances)
		}
		if strings.EqualFold(ridProp.Params.Get(ical.ParamRange), "THISANDFUTURE") {
			if rangeOv != nil {
				return nil, nil, statusErrorf(StatusUnsupported, "multiple RANGE=THISANDFUTURE overrides are not supported")
			}
			if componentCancelled(candidate) {
				return nil, nil, statusErrorf(StatusUnsupported, "cancelled RANGE=THISANDFUTURE overrides are not supported")
			}
			if candidate.Props.Get(ical.PropDateTimeStart) == nil {
				return nil, nil, statusErrorf(StatusUnsupported, "RANGE=THISANDFUTURE override has no DTSTART")
			}
			rangeOv = &rangeOverride{component: candidate, rid: rid}
		}
		overrides[id] = candidate
	}
	return overrides, rangeOv, nil
}

// SeriesMaster returns the master component of override's recurrence series
// among comps: the component with the same name and UID that carries no
// RECURRENCE-ID. It returns nil for a standalone override.
func SeriesMaster(comps []*ical.Component, override *ical.Component) *ical.Component {
	uid, err := override.Props.Text(ical.PropUID)
	if err != nil || uid == "" {
		return nil
	}
	for _, candidate := range comps {
		if candidate == override || candidate.Name != override.Name || candidate.Props.Get(ical.PropRecurrenceID) != nil {
			continue
		}
		otherUID, err := candidate.Props.Text(ical.PropUID)
		if err == nil && otherUID == uid {
			return candidate
		}
	}
	return nil
}

func (e *Evaluator) addOverrides(builder *occurrenceBuilder, masterStart WallTime, masterTiming timing, overrides map[RecurrenceID]*ical.Component) error {
	ids := make([]RecurrenceID, 0, len(overrides))
	for id := range overrides {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
	for _, id := range ids {
		component := overrides[id]
		startProp, err := singleProperty(component, ical.PropDateTimeStart)
		if err != nil {
			return err
		}
		dueOnly := false
		if startProp == nil && component.Name == ical.CompToDo {
			startProp, err = singleProperty(component, ical.PropDue)
			if err != nil {
				return err
			}
			dueOnly = startProp != nil
		}
		if startProp == nil {
			return invalidValuef("override has no DTSTART")
		}
		startWall, err := ParseWallTime(startProp)
		if err != nil {
			return err
		}
		if startWall.Form != masterStart.Form {
			return invalidValuef("override DTSTART form does not match the master")
		}
		duration := timing{kind: timingZero}
		custom := dueOnly
		if !dueOnly {
			duration, custom, err = e.timingForComponent(component, startWall)
			if err != nil {
				return err
			}
		}
		if !custom {
			duration = masterTiming
		}
		value, err := builder.resolve(startWall, GapUsePreTransitionOffset)
		if err != nil {
			return err
		}
		if !componentCancelled(component) {
			if err := builder.add(value, id, component, duration); err != nil {
				return err
			}
		}
	}
	return nil
}

func componentCancelled(component *ical.Component) bool {
	status, err := component.Props.Text(ical.PropStatus)
	return err == nil && strings.EqualFold(strings.TrimSpace(status), "CANCELLED")
}
