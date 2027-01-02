package icaltime

import (
	"time"

	"github.com/emersion/go-ical"
)

const CurrentIndexVersion = 3

type ZoneSource uint8

const (
	ZoneSourceNone ZoneSource = iota
	ZoneSourceQuery
	ZoneSourceCollection
)

type Fallback struct {
	Zone   *ical.Component
	Source ZoneSource
}

type Evaluator struct {
	object    *ical.Calendar
	zones     map[string]*zoneDefinition
	fallback  *zoneDefinition
	locations map[string]locationResult
	// workCount tracks total wall-time resolutions across all occurrence
	// builders created from this evaluator. It enforces
	// MaxRecurrenceWorkPerObject so one object cannot exceed the per-object
	// work cap by spreading recurrence rules across many components.
	workCount int
	// zoneWork tracks total observance-iterator steps across all embedded
	// zones of this evaluator. It enforces MaxZoneWorkPerEvaluator so one
	// object cannot exceed the per-object work cap by spreading
	// high-frequency observance rules across many zones.
	zoneWork int
}

func SelectFallback(query, collection *Fallback) *Fallback {
	if query != nil && query.Zone != nil {
		return query
	}
	if collection != nil && collection.Zone != nil {
		return collection
	}
	return nil
}

func NewEvaluator(object *ical.Calendar, fallback *Fallback) (*Evaluator, error) {
	evaluator := &Evaluator{
		object:    object,
		zones:     make(map[string]*zoneDefinition),
		locations: make(map[string]locationResult),
	}
	if object != nil {
		if object.Component == nil {
			return nil, invalidValuef("calendar has no root component")
		}
		for _, child := range object.Children {
			if child.Name != ical.CompTimezone {
				continue
			}
			definition, err := parseZoneDefinition(child)
			if err != nil {
				return nil, err
			}
			if _, exists := evaluator.zones[definition.tzid]; exists {
				return nil, invalidValuef("duplicate VTIMEZONE TZID %q", definition.tzid)
			}
			evaluator.wireZoneWork(definition)
			evaluator.zones[definition.tzid] = definition
		}
	}
	if fallback != nil && fallback.Zone != nil {
		definition, err := parseZoneDefinition(fallback.Zone)
		if err != nil {
			return nil, err
		}
		evaluator.wireZoneWork(definition)
		evaluator.fallback = definition
	}
	return evaluator, nil
}

// wireZoneWork connects an embedded zone's iterator-work charging to the
// evaluator's shared per-object budget.
func (e *Evaluator) wireZoneWork(definition *zoneDefinition) {
	if definition.embedded != nil {
		definition.embedded.evalWork = &e.zoneWork
	}
}

func (e *Evaluator) Resolve(prop *ical.Prop) (ResolvedValue, error) {
	wall, err := ParseWallTime(prop)
	if err != nil {
		return ResolvedValue{}, err
	}
	return e.resolveWall(wall, GapUsePreTransitionOffset)
}

func (e *Evaluator) ResolveWallTime(wall WallTime) (ResolvedValue, error) {
	return e.resolveWall(wall, GapUsePreTransitionOffset)
}

func (e *Evaluator) DateTime(prop *ical.Prop) (time.Time, error) {
	value, err := e.Resolve(prop)
	if err != nil {
		return time.Time{}, err
	}
	return value.Instant, nil
}

func (e *Evaluator) DateSpan(startProp, endProp *ical.Prop) (Span, error) {
	startWall, err := ParseWallTime(startProp)
	if err != nil {
		return Span{}, err
	}
	if startWall.Form != FormDate {
		return Span{}, invalidValuef("DATE span start must be a DATE value")
	}
	endWall := startWall.AddDate(0, 0, 1)
	if endProp != nil {
		endWall, err = ParseWallTime(endProp)
		if err != nil {
			return Span{}, err
		}
		if endWall.Form != FormDate {
			return Span{}, invalidValuef("DATE span end must be a DATE value")
		}
	}
	if !endWall.Naive().After(startWall.Naive()) {
		return Span{}, invalidValuef("DATE span end must be after its start")
	}
	start, err := e.resolveWall(startWall, GapUsePreTransitionOffset)
	if err != nil {
		return Span{}, err
	}
	end, err := e.resolveWall(endWall, GapUsePreTransitionOffset)
	if err != nil {
		return Span{}, err
	}
	if !end.Instant.After(start.Instant) {
		return Span{}, invalidValuef("DATE span end instant must be after its start")
	}
	return Span{Start: start.Instant, End: end.Instant}, nil
}

func (e *Evaluator) resolveWall(wall WallTime, gap GapPolicy) (ResolvedValue, error) {
	zone, err := e.zoneForWall(wall)
	if err != nil {
		return ResolvedValue{}, err
	}
	instant, err := resolveWallWithZone(wall, zone, gap)
	if err != nil {
		return ResolvedValue{}, err
	}
	return ResolvedValue{Wall: wall, Instant: instant}, nil
}

// ZoneAbbreviation returns the zone abbreviation in effect at the given
// instant for the zone selected by the wall time's form and TZID.
func (e *Evaluator) ZoneAbbreviation(instant time.Time, wall WallTime) (string, error) {
	zone, err := e.zoneForWall(wall)
	if err != nil {
		return "", err
	}
	return zone.AbbreviationAt(instant)
}
