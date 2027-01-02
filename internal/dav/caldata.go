package dav

import (
	"errors"
	"strings"
	"time"

	"github.com/emersion/go-ical"

	"github.com/Top-Ranger/whitegopher/internal/icaltime"
	"github.com/Top-Ranger/whitegopher/internal/index"
	"github.com/Top-Ranger/whitegopher/internal/sched"
)

// calDataSpec is the content of a <C:calendar-data> element in a REPORT's
// DAV:prop (RFC 4791 9.6): which components and properties to return, and
// whether to expand or limit recurrences.
type calDataSpec struct {
	comp          *compSpec
	expand        *timeSpan
	limit         *timeSpan
	limitFreeBusy *timeSpan
}

// Typed calendar-data spec errors: errBadCalDataSpan maps to the
// valid-filter precondition in calendar-query (RFC 4791 7.8, 9.6.5-9.6.7),
// while an element outside the calendar-data content model is a plain
// bad request.
var (
	errBadCalDataSpan         = errors.New("calendar-data: bad expand/limit span")
	errUnexpectedCalDataChild = errors.New("calendar-data: unexpected child element")
)

type compSpec struct {
	name     string
	allProp  bool
	allComp  bool
	props    map[string]bool
	novalue  map[string]bool
	children []*compSpec
}

type timeSpan struct{ start, end time.Time }

type compXML struct {
	Name    string    `xml:"name,attr"`
	AllProp *struct{} `xml:"urn:ietf:params:xml:ns:caldav allprop"`
	AllComp *struct{} `xml:"urn:ietf:params:xml:ns:caldav allcomp"`
	Props   []struct {
		Name    string `xml:"name,attr"`
		Novalue string `xml:"novalue,attr"`
	} `xml:"urn:ietf:params:xml:ns:caldav prop"`
	Comps []compXML `xml:"urn:ietf:params:xml:ns:caldav comp"`
}

type spanXML struct {
	Start string `xml:"start,attr"`
	End   string `xml:"end,attr"`
}

// newCalData builds the spec from the children of a calendar-data element.
// It returns nil when there is nothing to apply (the whole object is wanted).
// Invalid expand/limit-recurrence-set/limit-freebusy-set attributes (RFC
// 4791 9.6.5-9.6.7: both UTC date-times required, end after start) yield
// errBadCalDataSpan; a top-level comp other than VCALENDAR is rejected.
func newCalData(comp *compXML, expand, limit, limitFreeBusy *spanXML) (*calDataSpec, error) {
	spec := &calDataSpec{}
	var err error
	if expand != nil {
		if spec.expand, err = expand.span(); err != nil {
			return nil, err
		}
	}
	if limit != nil {
		if spec.limit, err = limit.span(); err != nil {
			return nil, err
		}
	}
	if limitFreeBusy != nil {
		if spec.limitFreeBusy, err = limitFreeBusy.span(); err != nil {
			return nil, err
		}
	}
	if comp != nil {
		if !strings.EqualFold(comp.Name, ical.CompCalendar) {
			return nil, errors.New("calendar-data: top-level comp must be VCALENDAR")
		}
		spec.comp = comp.spec()
	}
	if spec.comp == nil && spec.expand == nil && spec.limit == nil && spec.limitFreeBusy == nil {
		return nil, nil
	}
	return spec, nil
}

func (c compXML) spec() *compSpec {
	s := &compSpec{name: strings.ToUpper(c.Name), allProp: c.AllProp != nil, allComp: c.AllComp != nil, props: map[string]bool{}, novalue: map[string]bool{}}
	for _, p := range c.Props {
		n := strings.ToUpper(p.Name)
		s.props[n] = true
		// RFC 4791 9.6.4: novalue="yes" returns the property name and
		// parameters with a trailing ":" but without the value.
		if strings.EqualFold(p.Novalue, "yes") {
			s.novalue[n] = true
		}
	}
	for _, ch := range c.Comps {
		s.children = append(s.children, ch.spec())
	}
	// A comp with no allprop, prop, allcomp or comp children returns the
	// component with all of its properties (RFC 4791 9.6.1 leaves the
	// empty form undefined; returning the properties is the useful
	// reading and matches common implementations).
	if !s.allProp && !s.allComp && len(s.props) == 0 && len(s.children) == 0 {
		s.allProp = true
	}
	return s
}

func (x *spanXML) span() (*timeSpan, error) {
	start, err1 := time.Parse("20060102T150405Z", x.Start)
	end, err2 := time.Parse("20060102T150405Z", x.End)
	if err1 != nil || err2 != nil {
		return nil, errBadCalDataSpan
	}
	if !end.After(start) {
		return nil, errBadCalDataSpan
	}
	return &timeSpan{start, end}, nil
}

// render applies the spec to stored calendar data. A series it cannot expand
// reliably is returned unexpanded (a documented deviation from the MUST in
// RFC 4791 9.6.5).
func (spec *calDataSpec) render(data []byte, fallback *icaltime.Fallback) []byte {
	if spec == nil {
		return data
	}
	cal, err := index.Parse(data)
	if err != nil {
		return data
	}
	var evaluator *icaltime.Evaluator
	if spec.expand != nil || spec.limit != nil || spec.limitFreeBusy != nil {
		evaluator, err = icaltime.NewEvaluator(cal, fallback)
		if err != nil {
			if spec.expand != nil {
				return data
			}
			evaluator = nil
		}
	}
	switch {
	case spec.expand != nil:
		if evaluator == nil || !expandCalendar(cal, *spec.expand, evaluator) {
			return data
		}
	case spec.limit != nil:
		if evaluator != nil {
			limitRecurrences(cal, *spec.limit, evaluator)
		}
	}
	if spec.limitFreeBusy != nil && evaluator != nil {
		limitFreeBusySet(cal, *spec.limitFreeBusy, evaluator)
	}
	if spec.comp != nil {
		if spec.comp.name != ical.CompCalendar {
			return data
		}
		cal = &ical.Calendar{Component: spec.comp.filter(cal.Component)}
	}
	return sched.Encode(cal)
}

// filter returns a copy of c restricted to what the spec asks for.
func (s *compSpec) filter(c *ical.Component) *ical.Component {
	out := ical.NewComponent(c.Name)
	for name, props := range c.Props {
		if s.allProp || s.props[strings.ToUpper(name)] {
			for _, p := range props {
				if s.novalue[strings.ToUpper(name)] {
					p.Value = ""
				}
				out.Props[name] = append(out.Props[name], p)
			}
		}
	}
	for _, ch := range c.Children {
		if s.allComp {
			out.Children = append(out.Children, sched.CloneComponent(ch))
			continue
		}
		for _, sub := range s.children {
			if sub.name == strings.ToUpper(ch.Name) {
				out.Children = append(out.Children, sub.filter(ch))
				break
			}
		}
	}
	return out
}

func limitFreeBusySet(cal *ical.Calendar, sp timeSpan, evaluator *icaltime.Evaluator) {
	for _, c := range cal.Children {
		if c.Name != ical.CompFreeBusy {
			continue
		}
		props := c.Props.Values(ical.PropFreeBusy)
		c.Props.Del(ical.PropFreeBusy)
		for _, p := range props {
			var kept []string
			for _, period := range strings.Split(p.Value, ",") {
				period = strings.TrimSpace(period)
				span, err := evaluator.Period(&p, period)
				if err != nil || overlapsSpan(span.Start, span.End, sp.start, sp.end) {
					kept = append(kept, period)
				}
			}
			if len(kept) > 0 {
				np := p
				np.Value = strings.Join(kept, ",")
				c.Props[ical.PropFreeBusy] = append(c.Props[ical.PropFreeBusy], np)
			}
		}
	}
}

// limitRecurrences implements RFC 4791 9.6.6: the master component is always
// retained, and an overridden component is retained when its current or
// original scheduled time impacts the window under the same RFC 4791 9.9
// logic used for time-range filters. RANGE=THISANDFUTURE overrides are
// retained when any affected instance impacts the window by its original or
// shifted time. Incomplete evaluations retain data.
func limitRecurrences(cal *ical.Calendar, sp timeSpan, evaluator *icaltime.Evaluator) {
	window := icaltime.Window{Start: sp.start, End: sp.end}
	kept := make([]*ical.Component, 0, len(cal.Children))
	for _, c := range cal.Children {
		ridProp := c.Props.Get(ical.PropRecurrenceID)
		if ridProp == nil {
			kept = append(kept, c)
			continue
		}
		keep := false
		if matched, err := evaluator.MatchComponent(c, window); err != nil || matched {
			keep = true
		}
		if !keep {
			if master := icaltime.SeriesMaster(cal.Children, c); master != nil {
				rid, err := icaltime.ParseWallTime(ridProp)
				switch {
				case err != nil:
					keep = true
				case strings.EqualFold(ridProp.Params.Get(ical.ParamRange), "THISANDFUTURE"):
					matched, err := evaluator.MatchRangeImpact(master, c, window)
					keep = err != nil || matched
				default:
					matched, err := evaluator.MatchOriginalOccurrence(master, rid, window)
					keep = err != nil || matched
				}
			}
		}
		if keep {
			kept = append(kept, c)
		}
	}
	cal.Children = kept
}

func expandableComponent(c *ical.Component) bool {
	switch c.Name {
	case ical.CompEvent, ical.CompToDo, ical.CompJournal:
		return true
	default:
		return false
	}
}

func hasRecurrenceProperties(c *ical.Component) bool {
	return c.Props.Get(ical.PropRecurrenceRule) != nil || c.Props.Get(ical.PropRecurrenceDates) != nil || c.Props.Get("EXRULE") != nil
}

func hasSeriesOverrides(comps []*ical.Component, master *ical.Component) bool {
	for _, candidate := range comps {
		if candidate.Props.Get(ical.PropRecurrenceID) != nil && icaltime.SeriesMaster(comps, candidate) == master {
			return true
		}
	}
	return false
}

// strictDateTimeProperty formats a temporal value for strict expansion
// (RFC 4791 9.6.5): DATE values stay DATE values, and every other form
// becomes a UTC DATE-TIME without zone references.
func strictDateTimeProperty(name string, wall icaltime.WallTime, instant time.Time) *ical.Prop {
	prop := &ical.Prop{Name: name, Params: ical.Params{}}
	if wall.Form == icaltime.FormDate {
		prop.Value = wall.Naive().Format("20060102")
		prop.Params.Set(ical.ParamValue, "DATE")
	} else {
		prop.Value = instant.UTC().Format(icalUTC)
	}
	return prop
}

// stripZoneReferences converts any remaining zone-referenced temporal value
// in c (including nested components such as VALARM triggers) to UTC and
// removes the TZID parameter, as RFC 4791 9.6.5 forbids zone references in
// expanded output. A value that cannot be resolved makes the expansion
// incomplete so the caller returns the original bytes.
func stripZoneReferences(evaluator *icaltime.Evaluator, c *ical.Component) error {
	for name, props := range c.Props {
		for i := range props {
			prop := &props[i]
			if prop.Params.Get(ical.ParamTimezoneID) == "" {
				continue
			}
			wall, err := icaltime.ParseWallTime(prop)
			if err != nil {
				return err
			}
			resolved, err := evaluator.ResolveWallTime(wall)
			if err != nil {
				return err
			}
			converted := strictDateTimeProperty(prop.Name, wall, resolved.Instant)
			prop.Value = converted.Value
			prop.Params.Del(ical.ParamTimezoneID)
		}
		c.Props[name] = props
	}
	for _, child := range c.Children {
		if err := stripZoneReferences(evaluator, child); err != nil {
			return err
		}
	}
	return nil
}

// strictInstanceOf builds the expanded component for one recurrence instance:
// a clone of the instance's source component without recurrence properties,
// with DTSTART and the effective end rewritten as UTC DATE-TIME (or DATE)
// values, without zone references, and with RECURRENCE-ID present exactly
// when the instance is not the series' initial instance.
func strictInstanceOf(evaluator *icaltime.Evaluator, c *ical.Component, instance icaltime.Instance, seriesStart icaltime.WallTime, seriesMaster *ical.Component, recurring bool) (*ical.Component, error) {
	out := sched.CloneComponent(instance.Source)
	for _, name := range []string{ical.PropRecurrenceRule, ical.PropRecurrenceDates, "EXRULE", ical.PropExceptionDates,
		ical.PropRecurrenceID, ical.PropDateTimeStart, ical.PropDateTimeEnd, ical.PropDuration, ical.PropDue} {
		out.Props.Del(name)
	}
	if recurring && instance.RecurrenceID.Wall != seriesStart {
		rid, err := evaluator.ResolveWallTime(instance.RecurrenceID.Wall)
		if err != nil {
			return nil, err
		}
		out.Props.Set(strictDateTimeProperty(ical.PropRecurrenceID, instance.RecurrenceID.Wall, rid.Instant))
	}
	out.Props.Set(strictDateTimeProperty(ical.PropDateTimeStart, instance.StartWall, instance.Start))
	if instance.End.After(instance.Start) {
		name := ical.PropDateTimeEnd
		if c.Name == ical.CompToDo {
			endSource := instance.Source
			if endSource.Props.Get(ical.PropDateTimeEnd) == nil && endSource.Props.Get(ical.PropDue) == nil &&
				endSource.Props.Get(ical.PropDuration) == nil && seriesMaster != nil {
				endSource = seriesMaster
			}
			if endSource.Props.Get(ical.PropDue) != nil || endSource.Props.Get(ical.PropDuration) != nil {
				name = ical.PropDue
			}
		}
		out.Props.Set(strictDateTimeProperty(name, instance.EndWall, instance.End))
	}
	if err := stripZoneReferences(evaluator, out); err != nil {
		return nil, err
	}
	return out, nil
}

// expandCalendar implements strict RFC 4791 9.6.5 expansion. Every recurrence
// instance that satisfies the same RFC 4791 9.9 component predicate used by
// time-range filters is emitted as its own component in strict form: UTC
// DATE-TIME values (DATE values preserved), no recurrence properties, no
// VTIMEZONE components or TZID references, and RECURRENCE-ID exactly on
// non-initial instances. Components whose evaluation is incomplete make the
// whole expansion fail so the caller returns the original bytes.
func expandCalendar(cal *ical.Calendar, sp timeSpan, evaluator *icaltime.Evaluator) bool {
	window := icaltime.Window{Start: sp.start, End: sp.end}
	var out []*ical.Component
	for _, c := range cal.Children {
		if c.Name == ical.CompTimezone {
			continue
		}
		if !expandableComponent(c) {
			out = append(out, c)
			continue
		}
		recurring := hasRecurrenceProperties(c) || c.Props.Get(ical.PropRecurrenceID) != nil || hasSeriesOverrides(cal.Children, c)
		seriesMaster := icaltime.SeriesMaster(cal.Children, c)
		startTarget := c
		if seriesMaster != nil {
			startTarget = seriesMaster
		}
		var seriesStart icaltime.WallTime
		if startProp := startTarget.Props.Get(ical.PropDateTimeStart); startProp != nil {
			wall, err := icaltime.ParseWallTime(startProp)
			if err != nil {
				return false
			}
			seriesStart = wall
		}
		result := evaluator.MatchInstances(c, window)
		if !result.Complete() {
			return false
		}
		emitted := 0
		for _, instance := range result.Instances {
			if instance.Source != c {
				continue
			}
			component, err := strictInstanceOf(evaluator, c, instance, seriesStart, seriesMaster, recurring)
			if err != nil {
				return false
			}
			out = append(out, component)
			emitted++
		}
		if emitted == 0 {
			// No instance impacts the window. Components whose row matches
			// without defining instances (a VTODO with no temporal
			// properties) are retained unchanged; anything else is outside
			// the window and dropped from the expanded output.
			matched, err := evaluator.MatchComponent(c, window)
			if err != nil {
				return false
			}
			if matched {
				out = append(out, sched.CloneComponent(c))
			}
		}
	}
	cal.Children = out
	return true
}
