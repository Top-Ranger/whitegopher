package icaltime

import (
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-ical"
	"github.com/teambition/rrule-go"
)

type parsedRule struct {
	rule     *rrule.RRule
	count    int
	until    WallTime
	hasUntil bool
}

var recurrenceRuleKeys = map[string]struct{}{
	"FREQ": {}, "UNTIL": {}, "COUNT": {}, "INTERVAL": {}, "BYSECOND": {},
	"BYMINUTE": {}, "BYHOUR": {}, "BYDAY": {}, "BYMONTHDAY": {},
	"BYYEARDAY": {}, "BYWEEKNO": {}, "BYMONTH": {}, "BYSETPOS": {}, "WKST": {},
}

func parseRecurrenceRule(prop *ical.Prop, start WallTime) (*parsedRule, error) {
	if prop == nil {
		return nil, nil
	}
	parts := strings.Split(prop.Value, ";")
	seen := make(map[string]struct{}, len(parts))
	kept := make([]string, 0, len(parts))
	parsed := &parsedRule{}
	for i, part := range parts {
		key, value, ok := strings.Cut(part, "=")
		upperKey := strings.ToUpper(key)
		if !ok || key == "" || value == "" {
			return nil, invalidValuef("malformed RRULE part %q", part)
		}
		if i == 0 && upperKey != "FREQ" {
			return nil, invalidValuef("RRULE must begin with FREQ")
		}
		if _, ok := recurrenceRuleKeys[upperKey]; !ok {
			return nil, invalidValuef("unsupported RRULE property %q", key)
		}
		if _, exists := seen[upperKey]; exists {
			return nil, invalidValuef("duplicate RRULE property %q", key)
		}
		seen[upperKey] = struct{}{}
		switch upperKey {
		case "COUNT":
			count, err := positiveDecimal(value)
			if err != nil {
				return nil, invalidValuef("invalid RRULE COUNT %q", value)
			}
			parsed.count = count
			continue
		case "UNTIL":
			until, err := parseUntil(value)
			if err != nil {
				return nil, err
			}
			parsed.until = until
			parsed.hasUntil = true
			continue
		case "INTERVAL":
			if _, err := positiveDecimal(value); err != nil {
				return nil, invalidValuef("invalid RRULE INTERVAL %q", value)
			}
		}
		kept = append(kept, upperKey+"="+strings.ToUpper(value))
	}
	if parsed.count > 0 && parsed.hasUntil {
		return nil, invalidValuef("RRULE COUNT and UNTIL are mutually exclusive")
	}
	if parsed.hasUntil {
		valid := parsed.until.Form == start.Form
		if start.Form == FormZoned {
			valid = parsed.until.Form == FormUTC
		}
		if !valid {
			return nil, invalidValuef("RRULE UNTIL form does not match DTSTART form %v", start.Form)
		}
	}
	option, err := rrule.StrToROption(strings.Join(kept, ";"))
	if err != nil {
		return nil, invalidValuef("invalid RRULE: %v", err)
	}
	option.Dtstart = start.Naive()
	option.Count = 0
	option.Until = time.Time{}
	rule, err := rrule.NewRRule(*option)
	if err != nil {
		return nil, invalidValuef("invalid RRULE: %v", err)
	}
	parsed.rule = rule
	return parsed, nil
}

func positiveDecimal(value string) (int, error) {
	for _, digit := range value {
		if digit < '0' || digit > '9' {
			return 0, strconv.ErrSyntax
		}
	}
	number, err := strconv.Atoi(value)
	if err != nil || number <= 0 {
		return 0, strconv.ErrSyntax
	}
	return number, nil
}

func parseUntil(value string) (WallTime, error) {
	prop := ical.NewProp("UNTIL")
	prop.Value = value
	if len(value) == len(dateLayout) {
		prop.SetValueType(ical.ValueDate)
	} else {
		prop.SetValueType(ical.ValueDateTime)
	}
	return ParseWallTime(prop)
}

func (e *Evaluator) validateUntil(start WallTime, parsed *parsedRule) error {
	if parsed == nil || !parsed.hasUntil {
		return nil
	}
	if start.Form != FormZoned {
		if parsed.until.Naive().Before(start.Naive()) {
			return invalidValuef("RRULE UNTIL precedes DTSTART")
		}
		return nil
	}
	startValue, err := e.resolveWall(start, GapUsePreTransitionOffset)
	if err != nil {
		return err
	}
	if parsed.until.Naive().Before(startValue.Instant) {
		return invalidValuef("RRULE UNTIL precedes DTSTART")
	}
	return nil
}

func parseDateList(properties []ical.Prop, rdate bool) ([]WallTime, error) {
	var walls []WallTime
	for i := range properties {
		prop := &properties[i]
		if prop.ValueType() == ical.ValuePeriod || strings.Contains(prop.Value, "/") {
			if rdate {
				return nil, statusErrorf(StatusUnsupported, "RDATE PERIOD values are not implemented")
			}
			return nil, invalidValuef("EXDATE cannot contain PERIOD values")
		}
		for _, part := range strings.Split(prop.Value, ",") {
			value := strings.TrimSpace(part)
			if value == "" {
				return nil, invalidValuef("empty date in %s", prop.Name)
			}
			clone := *prop
			clone.Value = value
			wall, err := ParseWallTime(&clone)
			if err != nil {
				return nil, err
			}
			if len(walls) >= MaxRecurrenceInstances {
				return nil, statusErrorf(StatusLimitExceeded, "date list exceeds %d instances", MaxRecurrenceInstances)
			}
			walls = append(walls, wall)
		}
	}
	return walls, nil
}

func ParseExceptionDates(properties []ical.Prop) ([]WallTime, error) {
	return parseDateList(properties, false)
}

func validateRecurrenceRange(component *ical.Component) error {
	for _, property := range component.Props.Values(ical.PropRecurrenceID) {
		value := property.Params.Get(ical.ParamRange)
		if value == "" {
			continue
		}
		if strings.EqualFold(value, "THISANDFUTURE") {
			return statusErrorf(StatusUnsupported, "RANGE=THISANDFUTURE is not implemented")
		}
		return invalidValuef("unsupported RECURRENCE-ID RANGE %q", value)
	}
	return nil
}
