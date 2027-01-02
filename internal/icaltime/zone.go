package icaltime

import (
	"strconv"
	"time"

	"github.com/emersion/go-ical"
)

type zoneDefinition struct {
	tzid     string
	hint     string
	location *time.Location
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
	if offset, ok := fixedZoneOffset(zone); ok {
		definition.location = time.FixedZone(tzid, offset)
	}
	return definition, nil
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

func (e *Evaluator) resolveTZID(tzid string) (*time.Location, error) {
	if definition := e.zones[tzid]; definition != nil {
		return e.resolveDefinition(definition)
	}
	return e.resolveDefinition(&zoneDefinition{tzid: tzid})
}

func (e *Evaluator) resolveDefinition(definition *zoneDefinition) (*time.Location, error) {
	if definition.location != nil {
		return definition.location, nil
	}
	location, err := e.loadLocation(definition.tzid)
	if err == nil {
		return location, nil
	}
	if StatusOf(err) != StatusUnknownZone {
		return nil, err
	}
	lastErr := err
	if definition.hint != "" && definition.hint != definition.tzid {
		location, err = e.loadLocation(definition.hint)
		if err == nil {
			return location, nil
		}
		if StatusOf(err) != StatusUnknownZone {
			return nil, err
		}
		lastErr = err
	}
	if target, ok := windowsZoneDefault(definition.tzid); ok {
		location, err = e.loadLocation(target)
		if err == nil {
			return location, nil
		}
		if StatusOf(err) != StatusUnknownZone {
			return nil, err
		}
		lastErr = err
	}
	return nil, &EvalError{Status: StatusUnknownZone, TZID: definition.tzid, Err: lastErr}
}
