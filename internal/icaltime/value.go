package icaltime

import (
	"regexp"
	"strings"
	"time"

	"github.com/emersion/go-ical"
)

const (
	dateLayout     = "20060102"
	dateTimeLayout = "20060102T150405"
	utcLayout      = "20060102T150405Z"
)

var (
	dateValueRE     = regexp.MustCompile(`^[0-9]{8}$`)
	dateTimeValueRE = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}Z?$`)
)

type ValueForm uint8

const (
	FormInvalid ValueForm = iota
	FormDate
	FormFloating
	FormUTC
	FormZoned
)

type WallTime struct {
	Year   int
	Month  time.Month
	Day    int
	Hour   int
	Minute int
	Second int
	Form   ValueForm
	TZID   string
}

type ResolvedValue struct {
	Wall    WallTime
	Instant time.Time
}

type Span struct {
	Start time.Time
	End   time.Time
}

func ParseWallTime(prop *ical.Prop) (WallTime, error) {
	if prop == nil {
		return WallTime{}, invalidValuef("nil date property")
	}
	valueType := prop.ValueType()
	value := prop.Value
	if valueType == ical.ValueDefault {
		switch len(value) {
		case len(dateLayout):
			valueType = ical.ValueDate
		case len(dateTimeLayout), len(utcLayout):
			valueType = ical.ValueDateTime
		}
	}
	tzid := prop.Params.Get(ical.ParamTimezoneID)
	form := FormInvalid
	layout := ""
	switch valueType {
	case ical.ValueDate:
		if !dateValueRE.MatchString(value) || tzid != "" {
			return WallTime{}, invalidValuef("invalid DATE value %q", value)
		}
		form = FormDate
		layout = dateLayout
	case ical.ValueDateTime:
		if !dateTimeValueRE.MatchString(value) {
			return WallTime{}, invalidValuef("invalid DATE-TIME value %q", value)
		}
		layout = dateTimeLayout
		switch {
		case strings.HasSuffix(value, "Z") && tzid != "":
			return WallTime{}, invalidValuef("UTC value %q must not have TZID %q", value, tzid)
		case strings.HasSuffix(value, "Z"):
			form = FormUTC
			layout = utcLayout
		case tzid != "":
			form = FormZoned
		default:
			form = FormFloating
		}
	default:
		return WallTime{}, invalidValuef("property %q has non-temporal value type %q", prop.Name, valueType)
	}
	parsed, err := time.Parse(layout, value)
	if err != nil {
		return WallTime{}, invalidValuef("invalid temporal value %q: %v", value, err)
	}
	wall := wallFromTime(parsed, form, tzid)
	if !wall.valid() {
		return WallTime{}, invalidValuef("invalid temporal value %q", value)
	}
	return wall, nil
}

func wallFromTime(value time.Time, form ValueForm, tzid string) WallTime {
	year, month, day := value.Date()
	hour, minute, second := value.Clock()
	return WallTime{
		Year:   year,
		Month:  month,
		Day:    day,
		Hour:   hour,
		Minute: minute,
		Second: second,
		Form:   form,
		TZID:   tzid,
	}
}

func (w WallTime) Naive() time.Time {
	return time.Date(w.Year, w.Month, w.Day, w.Hour, w.Minute, w.Second, 0, time.UTC)
}

func (w WallTime) AddDate(years, months, days int) WallTime {
	return wallFromTime(w.Naive().AddDate(years, months, days), w.Form, w.TZID)
}

func (w WallTime) String() string {
	switch w.Form {
	case FormDate:
		return w.Naive().Format(dateLayout)
	case FormUTC:
		return w.Naive().Format(utcLayout)
	case FormZoned:
		return w.Naive().Format(dateTimeLayout) + "[" + w.TZID + "]"
	default:
		return w.Naive().Format(dateTimeLayout)
	}
}

func (w WallTime) valid() bool {
	if w.Year < 0 || w.Year > 9999 {
		return false
	}
	switch w.Form {
	case FormDate:
		if w.TZID != "" || w.Hour != 0 || w.Minute != 0 || w.Second != 0 {
			return false
		}
	case FormFloating:
		if w.TZID != "" {
			return false
		}
	case FormUTC:
		if w.TZID != "" {
			return false
		}
	case FormZoned:
		if w.TZID == "" {
			return false
		}
	default:
		return false
	}
	naive := w.Naive()
	year, month, day := naive.Date()
	hour, minute, second := naive.Clock()
	return year == w.Year && month == w.Month && day == w.Day &&
		hour == w.Hour && minute == w.Minute && second == w.Second
}

func FormatProperty(name string, wall WallTime, instant time.Time) *ical.Prop {
	property := &ical.Prop{Name: name, Params: ical.Params{}}
	switch wall.Form {
	case FormDate:
		property.Value = wall.Naive().Format(dateLayout)
		property.Params.Set(ical.ParamValue, "DATE")
	case FormFloating:
		property.Value = wall.Naive().Format(dateTimeLayout)
	default:
		property.Value = instant.UTC().Format(utcLayout)
	}
	return property
}

func FormatWallProperty(name string, wall WallTime) *ical.Prop {
	property := &ical.Prop{Name: name, Params: ical.Params{}}
	switch wall.Form {
	case FormDate:
		property.Value = wall.Naive().Format(dateLayout)
		property.Params.Set(ical.ParamValue, "DATE")
	case FormFloating:
		property.Value = wall.Naive().Format(dateTimeLayout)
	case FormZoned:
		property.Value = wall.Naive().Format(dateTimeLayout)
		property.Params.Set(ical.ParamTimezoneID, wall.TZID)
	default:
		property.Value = wall.Naive().Format(utcLayout)
	}
	return property
}
