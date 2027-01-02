package icaltime

import (
	"strings"

	"github.com/emersion/go-ical"
)

func periodProperty(prop *ical.Prop, name, value string) *ical.Prop {
	property := &ical.Prop{Name: name, Value: value, Params: ical.Params{}}
	for key, values := range prop.Params {
		property.Params[key] = append([]string(nil), values...)
	}
	if len(value) == len(dateLayout) {
		property.Params.Set(ical.ParamValue, string(ical.ValueDate))
	} else {
		property.Params.Set(ical.ParamValue, string(ical.ValueDateTime))
	}
	return property
}

func (e *Evaluator) Period(prop *ical.Prop, value string) (Span, error) {
	parts := strings.SplitN(strings.TrimSpace(value), "/", 2)
	if prop == nil || len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return Span{}, invalidValuef("invalid FREEBUSY period %q", value)
	}
	startWall, err := ParseWallTime(periodProperty(prop, "X-PERIOD-START", parts[0]))
	if err != nil {
		return Span{}, err
	}
	start, err := e.resolveWall(startWall, GapUsePreTransitionOffset)
	if err != nil {
		return Span{}, err
	}
	if days, clock, durationErr := parsePositiveDuration(parts[1]); durationErr == nil {
		kind := timingNominal
		if startWall.Form == FormDate {
			if clock != 0 {
				return Span{}, invalidValuef("DATE period duration cannot contain clock time")
			}
			kind = timingDate
		}
		end, endErr := e.endForInstance(start, timing{kind: kind, days: days, clock: clock})
		if endErr != nil {
			return Span{}, endErr
		}
		return Span{Start: start.Instant, End: end}, nil
	}
	endWall, err := ParseWallTime(periodProperty(prop, "X-PERIOD-END", parts[1]))
	if err != nil {
		return Span{}, err
	}
	if endWall.Form != startWall.Form || endWall.TZID != startWall.TZID {
		return Span{}, invalidValuef("period start and end must use the same time form and TZID")
	}
	end, err := e.resolveWall(endWall, GapUsePreTransitionOffset)
	if err != nil {
		return Span{}, err
	}
	if end.Instant.Before(start.Instant) {
		return Span{}, invalidValuef("period end must not be before its start")
	}
	return Span{Start: start.Instant, End: end.Instant}, nil
}
