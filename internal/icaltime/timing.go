package icaltime

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-ical"
)

type timingKind uint8

const (
	timingZero timingKind = iota
	timingExact
	timingNominal
	timingDate
)

type timing struct {
	kind  timingKind
	exact time.Duration
	days  int
	clock time.Duration
}

var durationValueRE = regexp.MustCompile(`^[+-]?P(?:\d+W|\d+D(?:T(?:\d+H(?:\d+M(?:\d+S)?)?|\d+M(?:\d+S)?|\d+S))?|T(?:\d+H(?:\d+M(?:\d+S)?)?|\d+M(?:\d+S)?|\d+S))$`)

func singleProperty(component *ical.Component, name string) (*ical.Prop, error) {
	properties := component.Props.Values(name)
	if len(properties) > 1 {
		return nil, invalidValuef("component %s has multiple %s properties", component.Name, name)
	}
	if len(properties) == 0 {
		return nil, nil
	}
	return &properties[0], nil
}

func (e *Evaluator) timingForComponent(component *ical.Component, start WallTime) (timing, bool, error) {
	dtend, err := singleProperty(component, ical.PropDateTimeEnd)
	if err != nil {
		return timing{}, false, err
	}
	due, err := singleProperty(component, ical.PropDue)
	if err != nil {
		return timing{}, false, err
	}
	durationProp, err := singleProperty(component, ical.PropDuration)
	if err != nil {
		return timing{}, false, err
	}
	if dtend != nil && due != nil {
		return timing{}, false, invalidValuef("component cannot have both DTEND and DUE")
	}
	endProp := dtend
	if endProp == nil {
		endProp = due
	}
	if endProp != nil && durationProp != nil {
		return timing{}, false, invalidValuef("DTEND/DUE and DURATION are mutually exclusive")
	}
	if start.Form == FormDate {
		if endProp != nil {
			end, err := ParseWallTime(endProp)
			if err != nil {
				return timing{}, false, err
			}
			if end.Form != FormDate {
				return timing{}, false, invalidValuef("DATE DTSTART requires a DATE end")
			}
			days, err := calendarDays(start, end)
			if err != nil {
				return timing{}, false, err
			}
			return timing{kind: timingDate, days: days}, true, nil
		}
		if durationProp != nil {
			days, clock, err := parsePositiveDuration(durationProp.Value)
			if err != nil {
				return timing{}, false, err
			}
			if clock != 0 {
				return timing{}, false, invalidValuef("DATE DURATION cannot contain clock time")
			}
			return timing{kind: timingDate, days: days}, true, nil
		}
		return timing{kind: timingDate, days: 1}, false, nil
	}
	if endProp != nil {
		endWall, err := ParseWallTime(endProp)
		if err != nil {
			return timing{}, false, err
		}
		if endWall.Form == FormDate {
			return timing{}, false, invalidValuef("DATE-TIME DTSTART requires a DATE-TIME end")
		}
		startValue, err := e.resolveWall(start, GapUsePreTransitionOffset)
		if err != nil {
			return timing{}, false, err
		}
		endValue, err := e.resolveWall(endWall, GapUsePreTransitionOffset)
		if err != nil {
			return timing{}, false, err
		}
		seconds := endValue.Instant.Unix() - startValue.Instant.Unix()
		if seconds <= 0 {
			return timing{}, false, invalidValuef("component end must be after its start")
		}
		if seconds > int64(time.Duration(1<<63-1)/time.Second) {
			return timing{}, false, statusErrorf(StatusUnsupported, "exact component duration exceeds the supported range")
		}
		return timing{kind: timingExact, exact: time.Duration(seconds) * time.Second}, true, nil
	}
	if durationProp != nil {
		days, clock, err := parsePositiveDuration(durationProp.Value)
		if err != nil {
			return timing{}, false, err
		}
		return timing{kind: timingNominal, days: days, clock: clock}, true, nil
	}
	return timing{kind: timingZero}, false, nil
}

func calendarDays(start, end WallTime) (int, error) {
	seconds := end.Naive().Unix() - start.Naive().Unix()
	if seconds <= 0 || seconds%86400 != 0 {
		return 0, invalidValuef("DATE end must be after its start")
	}
	days := seconds / 86400
	if int64(int(days)) != days {
		return 0, invalidValuef("DATE span is too large")
	}
	return int(days), nil
}

// parseDurationBody parses an RFC 5545 DURATION value without a sign into
// days and clock time. Zero is allowed; callers decide whether to reject it.
func parseDurationBody(value string) (int, time.Duration, error) {
	if !durationValueRE.MatchString(value) {
		return 0, 0, invalidValuef("invalid DURATION %q", value)
	}
	body := strings.TrimPrefix(value, "+")
	body = strings.TrimPrefix(body, "P")
	if strings.HasSuffix(body, "W") {
		weeks, err := positiveDecimal(strings.TrimSuffix(body, "W"))
		if err != nil || weeks > int(^uint(0)>>1)/7 {
			return 0, 0, invalidValuef("invalid DURATION weeks %q", value)
		}
		return weeks * 7, 0, nil
	}
	dayPart := body
	clockPart := ""
	if before, after, found := strings.Cut(body, "T"); found {
		dayPart = before
		clockPart = after
	}
	days := 0
	if dayPart != "" {
		if !strings.HasSuffix(dayPart, "D") {
			return 0, 0, invalidValuef("invalid DURATION days %q", value)
		}
		var err error
		days, err = positiveDecimal(strings.TrimSuffix(dayPart, "D"))
		if err != nil {
			return 0, 0, invalidValuef("invalid DURATION days %q", value)
		}
	}
	clock, err := parseDurationClock(clockPart)
	if err != nil {
		return 0, 0, invalidValuef("invalid DURATION clock %q", value)
	}
	return days, clock, nil
}

func parsePositiveDuration(value string) (int, time.Duration, error) {
	if strings.HasPrefix(value, "-") {
		return 0, 0, invalidValuef("invalid or negative DURATION %q", value)
	}
	days, clock, err := parseDurationBody(value)
	if err != nil {
		return 0, 0, err
	}
	if days == 0 && clock == 0 {
		return 0, 0, invalidValuef("invalid or zero DURATION %q", value)
	}
	return days, clock, nil
}

// parseSignedDuration parses an RFC 5545 DURATION with an optional sign, as
// used by VALARM TRIGGER offsets and REPEAT delays. Zero is allowed.
func parseSignedDuration(value string) (time.Duration, error) {
	sign := time.Duration(1)
	body := value
	if strings.HasPrefix(body, "-") {
		sign = -1
		body = body[1:]
	}
	days, clock, err := parseDurationBody(body)
	if err != nil {
		return 0, err
	}
	if int64(days) > int64(1<<63-1)/int64(24*time.Hour) {
		return 0, invalidValuef("DURATION %q exceeds the supported range", value)
	}
	return sign * (time.Duration(days)*24*time.Hour + clock), nil
}

func parseDurationClock(value string) (time.Duration, error) {
	var result time.Duration
	lastRank := 0
	for len(value) > 0 {
		index := 0
		for index < len(value) && value[index] >= '0' && value[index] <= '9' {
			index++
		}
		if index == 0 || index >= len(value) {
			return 0, invalidValuef("invalid DURATION clock %q", value)
		}
		number, err := strconv.ParseInt(value[:index], 10, 64)
		if err != nil {
			return 0, invalidValuef("invalid DURATION clock %q", value)
		}
		unit := value[index]
		rank := 0
		multiplier := time.Duration(0)
		switch unit {
		case 'H':
			rank, multiplier = 1, time.Hour
		case 'M':
			rank, multiplier = 2, time.Minute
		case 'S':
			rank, multiplier = 3, time.Second
		default:
			return 0, invalidValuef("invalid DURATION unit %q", unit)
		}
		if rank <= lastRank || number < 0 || time.Duration(number) > (time.Duration(1<<63-1)-result)/multiplier {
			return 0, invalidValuef("invalid or overflowing DURATION clock %q", value)
		}
		result += time.Duration(number) * multiplier
		lastRank = rank
		value = value[index+1:]
	}
	return result, nil
}

func (e *Evaluator) endForInstance(start ResolvedValue, duration timing) (time.Time, error) {
	end, _, err := e.endForInstanceWithWall(start, duration)
	return end, err
}

// endForInstanceWithWall computes the end instant and the corresponding local
// wall time for an occurrence. The wall time preserves the start's value form
// and TZID so output formatting does not depend on the instant's location.
func (e *Evaluator) endForInstanceWithWall(start ResolvedValue, duration timing) (time.Time, WallTime, error) {
	end := start.Instant
	endWall := start.Wall
	switch duration.kind {
	case timingZero:
		return end, endWall, nil
	case timingExact:
		end = end.Add(duration.exact)
		w, err := e.wallForInstant(end, start.Wall.Form, start.Wall.TZID)
		if err != nil {
			return time.Time{}, WallTime{}, err
		}
		endWall = w
	case timingNominal:
		if duration.days != 0 {
			endWall = start.Wall.AddDate(0, 0, duration.days)
			value, err := e.resolveWall(endWall, GapUsePreTransitionOffset)
			if err != nil {
				return time.Time{}, WallTime{}, err
			}
			end = value.Instant
		}
		if duration.clock != 0 {
			end = end.Add(duration.clock)
			w, err := e.wallForInstant(end, start.Wall.Form, start.Wall.TZID)
			if err != nil {
				return time.Time{}, WallTime{}, err
			}
			endWall = w
		}
	case timingDate:
		endWall = start.Wall.AddDate(0, 0, duration.days)
		value, err := e.resolveWall(endWall, GapUsePreTransitionOffset)
		if err != nil {
			return time.Time{}, WallTime{}, err
		}
		end = value.Instant
	default:
		return time.Time{}, WallTime{}, invalidValuef("unknown duration kind %d", duration.kind)
	}
	if end.Year() < 0 || end.Year() > 9999 {
		return time.Time{}, WallTime{}, invalidValuef("component end is outside the supported year range")
	}
	if !end.After(start.Instant) {
		return time.Time{}, WallTime{}, invalidValuef("component end must be after its start")
	}
	return end, endWall, nil
}

// wallForInstant converts a UTC instant back to a local wall time in the zone
// selected by the given form and TZID, preserving that form and TZID in the
// result.
func (e *Evaluator) wallForInstant(instant time.Time, form ValueForm, tzid string) (WallTime, error) {
	zone, err := e.zoneForWall(WallTime{Form: form, TZID: tzid})
	if err != nil {
		return WallTime{}, err
	}
	w, err := zone.WallAt(instant)
	if err != nil {
		return WallTime{}, err
	}
	return wallFromTime(w.Naive(), form, tzid), nil
}
