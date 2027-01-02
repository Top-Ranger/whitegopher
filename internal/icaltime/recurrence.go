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
	keep      func(start, end time.Time) bool
	stop      func(instant time.Time) bool
	instances map[RecurrenceID]Instance
	work      int
}

func newOccurrenceBuilder(evaluator *Evaluator, window Window) *occurrenceBuilder {
	return &occurrenceBuilder{
		evaluator: evaluator,
		window:    window,
		keep:      window.overlaps,
		stop:      window.stop,
		instances: make(map[RecurrenceID]Instance),
	}
}

// newOccurrenceBuilderKeeping builds a builder that keeps the instances
// satisfying keep instead of the generic window overlap, and stops expansion
// only once an instance starts after the window end. Component predicates
// with inclusive boundaries (RFC 4791 9.9 VTODO) can match an instance that
// touches the window edge, which the generic overlap would prune.
func newOccurrenceBuilderKeeping(evaluator *Evaluator, window Window, keep func(start, end time.Time) bool) *occurrenceBuilder {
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

func (b *occurrenceBuilder) add(start ResolvedValue, id RecurrenceID, source *ical.Component, duration timing) error {
	if b.stop(start.Instant) {
		return nil
	}
	end, endWall, err := b.evaluator.endForInstanceWithWall(start, duration)
	if err != nil {
		return err
	}
	if !b.keep(start.Instant, end) {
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
func (e *Evaluator) occurrencesKeeping(component *ical.Component, window Window, keep func(start, end time.Time) bool) Result {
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
	overrides, err := e.overridesFor(component, startWall)
	if err != nil {
		return builder.result(err)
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
		if builder.stop(value.Instant) {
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

func (e *Evaluator) overridesFor(master *ical.Component, start WallTime) (map[RecurrenceID]*ical.Component, error) {
	overrides := make(map[RecurrenceID]*ical.Component)
	if e.object == nil {
		return overrides, nil
	}
	uid, err := master.Props.Text(ical.PropUID)
	if err != nil {
		return nil, invalidValuef("invalid UID: %v", err)
	}
	if uid == "" {
		return overrides, nil
	}
	for _, candidate := range e.object.Children {
		if candidate == nil || candidate == master || candidate.Name != master.Name {
			continue
		}
		otherUID, err := candidate.Props.Text(ical.PropUID)
		if err != nil {
			return nil, invalidValuef("invalid UID: %v", err)
		}
		if otherUID != uid || candidate.Props.Get(ical.PropRecurrenceID) == nil {
			continue
		}
		if err := validateRecurrenceRange(candidate); err != nil {
			return nil, err
		}
		if candidate.Props.Get(ical.PropRecurrenceRule) != nil || candidate.Props.Get(ical.PropRecurrenceDates) != nil {
			return nil, statusErrorf(StatusUnsupported, "recurrence rules on an override are not implemented")
		}
		ridProp, err := singleProperty(candidate, ical.PropRecurrenceID)
		if err != nil {
			return nil, err
		}
		rid, err := ParseWallTime(ridProp)
		if err != nil {
			return nil, err
		}
		if rid.Form != start.Form {
			return nil, invalidValuef("override RECURRENCE-ID form does not match DTSTART")
		}
		id := RecurrenceID{Wall: rid}
		if _, exists := overrides[id]; exists {
			return nil, invalidValuef("duplicate override for recurrence %s", id.String())
		}
		if len(overrides) >= MaxRecurrenceInstances {
			return nil, statusErrorf(StatusLimitExceeded, "override count exceeds %d instances", MaxRecurrenceInstances)
		}
		overrides[id] = candidate
	}
	return overrides, nil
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
