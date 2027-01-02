package icaltime

import (
	"strings"
	"time"

	"github.com/emersion/go-ical"
	"github.com/teambition/rrule-go"
)

// observanceKind identifies whether an observance is STANDARD or DAYLIGHT.
type observanceKind uint8

const (
	observanceStandard observanceKind = iota
	observanceDaylight
)

// observanceDefinition is an immutable parsed STANDARD or DAYLIGHT component.
type observanceDefinition struct {
	kind       observanceKind
	dtstart    WallTime // floating local onset
	offsetFrom int      // seconds; TZOFFSETFROM
	offsetTo   int      // seconds; TZOFFSETTO
	tzname     string   // optional TZNAME
	rrule      *parsedRule
	rdates     []WallTime // local DATE-TIME onsets
}

// onset represents a single transition instant derived from an observance.
type onset struct {
	utc        time.Time // transition instant in UTC
	offsetFrom int       // offset before the transition
	offsetTo   int       // offset after the transition
	tzname     string
	kind       observanceKind
}

// parseObservance parses one STANDARD or DAYLIGHT component into an immutable
// definition. Structural violations are invalid calendar data; valid but
// unsupported rule forms return StatusUnsupported.
func parseObservance(component *ical.Component) (*observanceDefinition, error) {
	if component == nil {
		return nil, invalidValuef("nil observance component")
	}
	def := &observanceDefinition{}
	switch component.Name {
	case ical.CompTimezoneStandard:
		def.kind = observanceStandard
	case ical.CompTimezoneDaylight:
		def.kind = observanceDaylight
	default:
		return nil, invalidValuef("expected STANDARD or DAYLIGHT, got %s", component.Name)
	}

	// DTSTART is required and must be a floating local DATE-TIME.
	dtstartProps := component.Props.Values(ical.PropDateTimeStart)
	if len(dtstartProps) != 1 {
		return nil, invalidValuef("observance must have exactly one DTSTART")
	}
	dtstart, err := ParseWallTime(&dtstartProps[0])
	if err != nil {
		return nil, err
	}
	if dtstart.Form != FormFloating {
		return nil, invalidValuef("observance DTSTART must be a floating local time")
	}
	def.dtstart = dtstart

	// TZOFFSETFROM and TZOFFSETTO are required, known, second-resolution.
	fromProps := component.Props.Values(ical.PropTimezoneOffsetFrom)
	toProps := component.Props.Values(ical.PropTimezoneOffsetTo)
	if len(fromProps) != 1 || len(toProps) != 1 {
		return nil, invalidValuef("observance must have exactly one TZOFFSETFROM and TZOFFSETTO")
	}
	from, ok := parseUTCOffset(fromProps[0].Value)
	if !ok {
		return nil, invalidValuef("invalid TZOFFSETFROM %q", fromProps[0].Value)
	}
	to, ok := parseUTCOffset(toProps[0].Value)
	if !ok {
		return nil, invalidValuef("invalid TZOFFSETTO %q", toProps[0].Value)
	}
	def.offsetFrom = from
	def.offsetTo = to

	// TZNAME is optional.
	if nameProps := component.Props.Values(ical.PropTimezoneName); len(nameProps) > 1 {
		return nil, invalidValuef("observance must have at most one TZNAME")
	} else if len(nameProps) == 1 {
		name, err := nameProps[0].Text()
		if err != nil {
			return nil, invalidValuef("invalid TZNAME: %v", err)
		}
		def.tzname = name
	}

	// At most one RRULE.
	rruleProps := component.Props.Values(ical.PropRecurrenceRule)
	if len(rruleProps) > 1 {
		return nil, invalidValuef("observance must have at most one RRULE")
	}
	if len(rruleProps) == 1 {
		if err := validateObservanceRule(&rruleProps[0]); err != nil {
			return nil, err
		}
		rule, err := parseObservanceRule(&rruleProps[0], dtstart)
		if err != nil {
			return nil, err
		}
		def.rrule = rule
	}

	// Any number of RDATE values, each a local DATE-TIME. PERIOD is invalid.
	rdateProps := component.Props.Values(ical.PropRecurrenceDates)
	for i := range rdateProps {
		prop := &rdateProps[i]
		if prop.ValueType() == ical.ValuePeriod || strings.Contains(prop.Value, "/") {
			return nil, invalidValuef("observance RDATE cannot contain PERIOD values")
		}
		for _, part := range strings.Split(prop.Value, ",") {
			value := strings.TrimSpace(part)
			if value == "" {
				return nil, invalidValuef("empty date in observance RDATE")
			}
			clone := *prop
			clone.Value = value
			wall, err := ParseWallTime(&clone)
			if err != nil {
				return nil, err
			}
			if wall.Form != FormFloating {
				return nil, invalidValuef("observance RDATE must be a floating local time")
			}
			if len(def.rdates) >= MaxRecurrenceInstances {
				return nil, statusErrorf(StatusLimitExceeded, "observance RDATE count exceeds %d", MaxRecurrenceInstances)
			}
			def.rdates = append(def.rdates, wall)
		}
	}

	return def, nil
}

// onsetUTC calculates the UTC transition instant for a local onset:
//
//	onset UTC = local onset fields - TZOFFSETFROM
//
// TZOFFSETTO is deliberately not used for this calculation.
func (d *observanceDefinition) onsetUTC(local WallTime) time.Time {
	naive := local.Naive()
	return naive.Add(-time.Duration(d.offsetFrom) * time.Second).UTC()
}

// makeOnset builds the transition onset for a local onset time of this
// observance.
func (d *observanceDefinition) makeOnset(local WallTime) onset {
	return onset{
		utc:        d.onsetUTC(local),
		offsetFrom: d.offsetFrom,
		offsetTo:   d.offsetTo,
		tzname:     d.tzname,
		kind:       d.kind,
	}
}

// onsets generates all transition onsets for this observance: DTSTART plus
// the union of RRULE and RDATE onsets, sorted and deduplicated. It returns an
// error when the work cap is exceeded or a rule is unsupported.
func (d *observanceDefinition) onsets(limit int) ([]onset, error) {
	seen := make(map[time.Time]onset)
	add := func(local WallTime) error {
		o := d.makeOnset(local)
		if existing, ok := seen[o.utc]; ok {
			if existing.offsetFrom != o.offsetFrom || existing.offsetTo != o.offsetTo {
				return invalidValuef("conflicting observance onsets at %s", o.utc.Format(time.RFC3339))
			}
			return nil
		}
		seen[o.utc] = o
		if len(seen) > limit {
			return statusErrorf(StatusLimitExceeded, "observance onset count exceeds %d", limit)
		}
		return nil
	}

	if err := add(d.dtstart); err != nil {
		return nil, err
	}

	if d.rrule != nil && d.rrule.rule != nil {
		next := d.rrule.rule.Iterator()
		generated := 0
		for {
			naive, ok := next()
			if !ok {
				break
			}
			generated++
			if generated > limit {
				return nil, statusErrorf(StatusLimitExceeded, "observance RRULE generation exceeds %d onsets", limit)
			}
			wall := wallFromTime(naive, FormFloating, "")
			// RRULE UNTIL for observances is UTC and inclusive; compare with
			// the calculated onset instant.
			if d.rrule.hasUntil {
				utc := d.onsetUTC(wall)
				if utc.After(d.rrule.until.Naive()) {
					break
				}
			}
			if d.rrule.count > 0 && generated > d.rrule.count {
				break
			}
			if err := add(wall); err != nil {
				return nil, err
			}
		}
	}

	for _, wall := range d.rdates {
		if err := add(wall); err != nil {
			return nil, err
		}
	}

	result := make([]onset, 0, len(seen))
	for _, o := range seen {
		result = append(result, o)
	}
	sortOnsets(result)
	return result, nil
}

func sortOnsets(onsets []onset) {
	for i := 1; i < len(onsets); i++ {
		for j := i; j > 0 && onsets[j].utc.Before(onsets[j-1].utc); j-- {
			onsets[j], onsets[j-1] = onsets[j-1], onsets[j]
		}
	}
}

// parseObservanceRule parses an observance RRULE. Unlike component recurrence
// rules, observance UNTIL is always a UTC DATE-TIME and is compared against
// the calculated onset UTC instant (local onset fields - TZOFFSETFROM), not
// against naive wall fields.
func parseObservanceRule(prop *ical.Prop, start WallTime) (*parsedRule, error) {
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
			// Observance UNTIL must be a UTC DATE-TIME per RFC 5545.
			if until.Form != FormUTC {
				return nil, invalidValuef("observance RRULE UNTIL must be a UTC DATE-TIME")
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

// observanceSupportedRuleKeys lists the RRULE parts supported for observance
// onsets. This subset covers typical STANDARD/DAYLIGHT rules (BYMONTH, BYDAY,
// BYMONTHDAY, INTERVAL, COUNT, UNTIL, WKST). All FREQ values are accepted;
// high-frequency rules are bounded by the onset work cap rather than rejected
// as unsupported. Valid RRULE parts outside this subset (BYSECOND, BYMINUTE,
// BYHOUR, BYYEARDAY, BYWEEKNO, BYSETPOS) return StatusUnsupported rather than
// being silently approximated.
var observanceSupportedRuleKeys = map[string]struct{}{
	"FREQ": {}, "UNTIL": {}, "COUNT": {}, "INTERVAL": {},
	"BYMONTH": {}, "BYDAY": {}, "BYMONTHDAY": {}, "WKST": {},
}

// validateObservanceRule checks that an observance RRULE uses only supported
// parts. Structurally invalid rules return invalid-value; valid but
// unsupported forms return StatusUnsupported.
func validateObservanceRule(prop *ical.Prop) error {
	parts := strings.Split(prop.Value, ";")
	for i, part := range parts {
		key, _, ok := strings.Cut(part, "=")
		if !ok {
			return invalidValuef("malformed observance RRULE part %q", part)
		}
		upperKey := strings.ToUpper(key)
		if i == 0 && upperKey != "FREQ" {
			return invalidValuef("observance RRULE must begin with FREQ")
		}
		if _, supported := observanceSupportedRuleKeys[upperKey]; !supported {
			// The key is a known RRULE part (parseRecurrenceRule will validate
			// that), but it is outside the supported observance subset.
			if _, known := recurrenceRuleKeys[upperKey]; known {
				return statusErrorf(StatusUnsupported, "observance RRULE part %q is not supported", key)
			}
			return invalidValuef("unsupported RRULE property %q", key)
		}
	}
	return nil
}
