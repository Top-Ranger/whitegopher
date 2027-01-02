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

func recurrenceSeriesMaster(comps []*ical.Component, override *ical.Component) *ical.Component {
	uid, err := override.Props.Text(ical.PropUID)
	if err != nil || uid == "" {
		return nil
	}
	for _, candidate := range comps {
		if candidate == override || candidate.Name != override.Name || candidate.Props.Get(ical.PropRecurrenceID) != nil {
			continue
		}
		otherUID, err := candidate.Props.Text(ical.PropUID)
		if err == nil && otherUID == uid {
			return candidate
		}
	}
	return nil
}

func limitRecurrences(cal *ical.Calendar, sp timeSpan, evaluator *icaltime.Evaluator) {
	window := icaltime.Window{Start: sp.start, End: sp.end}
	kept := make([]*ical.Component, 0, len(cal.Children))
	for _, c := range cal.Children {
		ridProp := c.Props.Get(ical.PropRecurrenceID)
		if ridProp == nil {
			kept = append(kept, c)
			continue
		}
		current := evaluator.Occurrences(c, window)
		keep := !current.Complete() || len(current.Instances) != 0
		if !keep {
			if master := recurrenceSeriesMaster(cal.Children, c); master != nil {
				rid, err := icaltime.ParseWallTime(ridProp)
				if err != nil {
					keep = true
				} else {
					original := evaluator.OriginalOccurrence(master, rid, window)
					keep = !original.Complete() || len(original.Instances) != 0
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
		if candidate.Props.Get(ical.PropRecurrenceID) != nil && recurrenceSeriesMaster(comps, candidate) == master {
			return true
		}
	}
	return false
}

func timezoneReference(c *ical.Component) bool {
	for _, props := range c.Props {
		for _, prop := range props {
			if prop.Params.Get(ical.ParamTimezoneID) != "" {
				return true
			}
		}
	}
	for _, child := range c.Children {
		if timezoneReference(child) {
			return true
		}
	}
	return false
}

func expandedChildren(cal *ical.Calendar, out []*ical.Component) []*ical.Component {
	needed := false
	for _, props := range cal.Component.Props {
		for _, prop := range props {
			if prop.Params.Get(ical.ParamTimezoneID) != "" {
				needed = true
			}
		}
	}
	for _, c := range out {
		needed = needed || timezoneReference(c)
	}
	if !needed {
		return out
	}
	children := make([]*ical.Component, 0, len(out)+len(cal.Children))
	for _, c := range cal.Children {
		if c.Name == ical.CompTimezone {
			children = append(children, c)
		}
	}
	return append(children, out...)
}

func expandCalendar(cal *ical.Calendar, sp timeSpan, evaluator *icaltime.Evaluator) bool {
	window := icaltime.Window{Start: sp.start, End: sp.end}
	overrideMasters := make(map[*ical.Component]*ical.Component)
	for _, c := range cal.Children {
		if c.Props.Get(ical.PropRecurrenceID) != nil {
			overrideMasters[c] = recurrenceSeriesMaster(cal.Children, c)
		}
	}
	var out []*ical.Component
	appendResult := func(master *ical.Component, result icaltime.Result) bool {
		if !result.Complete() {
			return false
		}
		for _, instance := range result.Instances {
			component, err := instanceOf(evaluator, master, instance)
			if err != nil {
				return false
			}
			out = append(out, component)
		}
		return true
	}
	for _, c := range cal.Children {
		if c.Name == ical.CompTimezone {
			continue
		}
		if c.Props.Get(ical.PropRecurrenceID) != nil {
			if overrideMasters[c] != nil {
				continue
			}
			if !expandableComponent(c) {
				out = append(out, c)
				continue
			}
			if !appendResult(c, evaluator.Occurrences(c, window)) {
				return false
			}
			continue
		}
		if !expandableComponent(c) || !hasRecurrenceProperties(c) && !hasSeriesOverrides(cal.Children, c) {
			out = append(out, c)
			continue
		}
		if !appendResult(c, evaluator.Occurrences(c, window)) {
			return false
		}
	}
	cal.Children = expandedChildren(cal, out)
	return true
}

func cloneCalendarProperty(prop *ical.Prop) *ical.Prop {
	clone := *prop
	clone.Params = ical.Params{}
	for key, values := range prop.Params {
		clone.Params[key] = append([]string(nil), values...)
	}
	return &clone
}

func instanceOf(evaluator *icaltime.Evaluator, master *ical.Component, instance icaltime.Instance) (*ical.Component, error) {
	src := instance.Source
	dueOnly := src.Props.Get(ical.PropDateTimeStart) == nil && src.Props.Get(ical.PropDue) != nil
	c := sched.CloneComponent(src)
	for _, name := range []string{ical.PropRecurrenceRule, ical.PropRecurrenceDates, "EXRULE", ical.PropExceptionDates,
		ical.PropRecurrenceID, ical.PropDateTimeStart, ical.PropDateTimeEnd, ical.PropDuration, ical.PropDue} {
		c.Props.Del(name)
	}
	rid, err := evaluator.ResolveWallTime(instance.RecurrenceID.Wall)
	if err != nil {
		return nil, err
	}
	c.Props.Set(icaltime.FormatProperty(ical.PropRecurrenceID, instance.RecurrenceID.Wall, rid.Instant))
	if dueOnly {
		c.Props.Set(icaltime.FormatProperty(ical.PropDue, instance.StartWall, instance.Start))
		return c, nil
	}
	c.Props.Set(icaltime.FormatProperty(ical.PropDateTimeStart, instance.StartWall, instance.Start))
	if master.Name == ical.CompJournal {
		return c, nil
	}
	durationSource := src
	if durationSource.Props.Get(ical.PropDateTimeEnd) == nil && durationSource.Props.Get(ical.PropDue) == nil && durationSource.Props.Get(ical.PropDuration) == nil {
		durationSource = master
	}
	duration := durationSource.Props.Get(ical.PropDuration)
	if duration != nil && durationSource.Props.Get(ical.PropDateTimeEnd) == nil && durationSource.Props.Get(ical.PropDue) == nil &&
		(instance.StartWall.Form == icaltime.FormFloating || instance.StartWall.Form == icaltime.FormDate) {
		c.Props.Set(cloneCalendarProperty(duration))
		return c, nil
	}
	if !instance.End.After(instance.Start) {
		return c, nil
	}
	name := ical.PropDateTimeEnd
	if master.Name == ical.CompToDo && (durationSource.Props.Get(ical.PropDue) != nil || duration != nil) {
		name = ical.PropDue
	}
	c.Props.Set(icaltime.FormatProperty(name, instance.EndWall, instance.End))
	return c, nil
}
