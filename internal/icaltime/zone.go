package icaltime

import (
	"strconv"

	"github.com/emersion/go-ical"
)

type zoneDefinition struct {
	tzid     string
	hint     string
	zone     Zone   // resolved zone; nil until resolution
	embedded *embeddedZone // non-nil when VTIMEZONE has evaluable observances
	fixed    *fixedZoneAdapter // non-nil for the exact fixed-offset special case
	hasEmbedded bool // true when the VTIMEZONE component had children
}

func parseZoneDefinition(zone *ical.Component) (*zoneDefinition, error) {
	if zone == nil || zone.Name != ical.CompTimezone {
		return nil, invalidValuef("expected one VTIMEZONE component")
	}
	if len(zone.Props.Values(ical.PropTimezoneID)) != 1 {
		return nil, invalidValuef("VTIMEZONE must have exactly one TZID")
	}
	tzidProp := zone.Props.Get(ical.PropTimezoneID)
	tzid, err := tzidProp.Text()
	if err != nil || tzid == "" {
		return nil, invalidValuef("invalid VTIMEZONE TZID %q", tzid)
	}
	definition := &zoneDefinition{tzid: tzid, hint: tzidProp.Params.Get("X-LIC-LOCATION")}
	if hintProp := zone.Props.Get("X-LIC-LOCATION"); hintProp != nil {
		hint, err := hintProp.Text()
		if err != nil || hint == "" {
			return nil, invalidValuef("invalid X-LIC-LOCATION for TZID %q", tzid)
		}
		if definition.hint != "" && definition.hint != hint {
			return nil, invalidValuef("conflicting X-LIC-LOCATION hints for TZID %q", tzid)
		}
		definition.hint = hint
	}

	// Compatibility special case: one observance with identical known
	// TZOFFSETFROM and TZOFFSETTO, no RRULE/RDATE, applies that offset at all
	// supported instants. This wins over IANA/Windows names.
	if offset, ok := fixedZoneOffset(zone); ok {
		definition.fixed = &fixedZoneAdapter{name: tzid, offset: offset}
		definition.zone = definition.fixed
		definition.hasEmbedded = true
		return definition, nil
	}

	// Determine whether this VTIMEZONE carries evaluable observances. A zone
	// whose observances all have unknown (-000000) offsets does not define an
	// evaluable embedded rule set; it falls through to bare-name resolution
	// and typically resolves as unknown-zone for custom TZIDs.
	if len(zone.Children) > 0 && zoneHasKnownOffsets(zone) {
		definition.hasEmbedded = true
		embedded, err := parseEmbeddedZone(zone, tzid)
		if err != nil {
			return nil, err
		}
		definition.embedded = embedded
		definition.zone = embedded
	}
	return definition, nil
}

// zoneHasKnownOffsets reports whether any observance in the zone has a
// parseable, non-unknown TZOFFSETFROM or TZOFFSETTO. Offsets of -000000 are
// explicitly unknown per RFC 5545 and do not make a zone evaluable.
func zoneHasKnownOffsets(zone *ical.Component) bool {
	for _, child := range zone.Children {
		if child.Name != ical.CompTimezoneStandard && child.Name != ical.CompTimezoneDaylight {
			continue
		}
		for _, propName := range []string{ical.PropTimezoneOffsetFrom, ical.PropTimezoneOffsetTo} {
			for _, prop := range child.Props.Values(propName) {
				if _, ok := parseUTCOffset(prop.Value); ok {
					return true
				}
			}
		}
	}
	return false
}

func fixedZoneOffset(zone *ical.Component) (int, bool) {
	if len(zone.Children) != 1 {
		return 0, false
	}
	observance := zone.Children[0]
	if observance.Name != ical.CompTimezoneStandard && observance.Name != ical.CompTimezoneDaylight {
		return 0, false
	}
	if len(observance.Props.Values(ical.PropRecurrenceRule)) != 0 ||
		len(observance.Props.Values(ical.PropRecurrenceDates)) != 0 ||
		len(observance.Props.Values(ical.PropDateTimeStart)) != 1 ||
		len(observance.Props.Values(ical.PropTimezoneOffsetFrom)) != 1 ||
		len(observance.Props.Values(ical.PropTimezoneOffsetTo)) != 1 {
		return 0, false
	}
	start, err := ParseWallTime(observance.Props.Get(ical.PropDateTimeStart))
	if err != nil || start.Form != FormFloating {
		return 0, false
	}
	from := observance.Props.Get(ical.PropTimezoneOffsetFrom)
	to := observance.Props.Get(ical.PropTimezoneOffsetTo)
	if from.Value != to.Value {
		return 0, false
	}
	fromOffset, fromOK := parseUTCOffset(from.Value)
	toOffset, toOK := parseUTCOffset(to.Value)
	if !fromOK || !toOK || fromOffset != toOffset {
		return 0, false
	}
	return toOffset, true
}

func parseUTCOffset(value string) (int, bool) {
	if value == "-000000" || len(value) != 5 && len(value) != 7 || value[0] != '+' && value[0] != '-' {
		return 0, false
	}
	digits := value[1:]
	for _, digit := range digits {
		if digit < '0' || digit > '9' {
			return 0, false
		}
	}
	hours, _ := strconv.Atoi(digits[0:2])
	minutes, _ := strconv.Atoi(digits[2:4])
	seconds := 0
	if len(digits) == 6 {
		seconds, _ = strconv.Atoi(digits[4:6])
	}
	if hours > 23 || minutes > 59 || seconds > 59 {
		return 0, false
	}
	offset := hours*3600 + minutes*60 + seconds
	if value[0] == '-' {
		offset = -offset
	}
	return offset, true
}

// resolveTZID resolves a TZID to a Zone. The resolution order is:
//
//  1. Embedded VTIMEZONE definition (wins even for IANA/Windows names).
//  2. Direct IANA name from the vendored ZIP.
//  3. Explicit IANA hint (X-LIC-LOCATION).
//  4. Generated Windows default alias.
//  5. Typed unknown zone.
//
// When an embedded definition exists but is unsupported, outside its covered
// interval, or over a work cap, resolution returns that incomplete result
// rather than falling back to a named-zone approximation.
func (e *Evaluator) resolveTZID(tzid string) (Zone, error) {
	if definition := e.zones[tzid]; definition != nil {
		return e.resolveDefinition(definition)
	}
	return e.resolveDefinition(&zoneDefinition{tzid: tzid})
}

func (e *Evaluator) resolveDefinition(definition *zoneDefinition) (Zone, error) {
	// Embedded definitions are authoritative. Never substitute a named zone
	// after failed embedded evaluation.
	if definition.zone != nil {
		return definition.zone, nil
	}
	if definition.hasEmbedded {
		return nil, invalidValuef("embedded zone %q could not be evaluated", definition.tzid)
	}

	// Bare-name resolution: IANA, hint, Windows alias, unknown.
	location, err := e.loadLocation(definition.tzid)
	if err == nil {
		adapter := &ianaZoneAdapter{location: location}
		definition.zone = adapter
		return adapter, nil
	}
	if StatusOf(err) != StatusUnknownZone {
		return nil, err
	}
	lastErr := err
	if definition.hint != "" && definition.hint != definition.tzid {
		location, err = e.loadLocation(definition.hint)
		if err == nil {
			adapter := &ianaZoneAdapter{location: location}
			definition.zone = adapter
			return adapter, nil
		}
		if StatusOf(err) != StatusUnknownZone {
			return nil, err
		}
		lastErr = err
	}
	if target, ok := windowsZoneDefault(definition.tzid); ok {
		location, err = e.loadLocation(target)
		if err == nil {
			adapter := &ianaZoneAdapter{location: location}
			definition.zone = adapter
			return adapter, nil
		}
		if StatusOf(err) != StatusUnknownZone {
			return nil, err
		}
		lastErr = err
	}
	return nil, &EvalError{Status: StatusUnknownZone, TZID: definition.tzid, Err: lastErr}
}

// zoneForWall returns the Zone to use for the given wall-time form.
func (e *Evaluator) zoneForWall(wall WallTime) (Zone, error) {
	switch wall.Form {
	case FormUTC:
		return utcZone{}, nil
	case FormDate, FormFloating:
		if e.fallback != nil {
			return e.resolveDefinition(e.fallback)
		}
		return utcZone{}, nil
	case FormZoned:
		return e.resolveTZID(wall.TZID)
	default:
		return nil, invalidValuef("unsupported value form %d", wall.Form)
	}
}
