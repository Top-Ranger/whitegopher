package dav

import (
	"strings"
	"time"
	"unicode"

	"github.com/emersion/go-ical"
	"golang.org/x/text/unicode/norm"

	"github.com/Top-Ranger/whitegopher/internal/icaltime"
)

// validate checks the filter tree: time-ranges must be UTC date-times
// (RFC 4791 9.9), text-match collations must be supported (RFC 4791 7.5;
// unsupported ones yield errUnsupportedCollation) and negate-condition,
// if present, must be "yes" or "no" (RFC 4791 9.7 DTD).
func (tm textMatch) validate() error {
	if !validCollation(tm.Collation) {
		return errUnsupportedCollation
	}
	if tm.Negate != "" && tm.Negate != "yes" && tm.Negate != "no" {
		return errInvalidFilter
	}
	return nil
}

// validate enforces RFC 4791 9.9: UTC date-times, at least one attribute,
// and end after start when both are present.
func (tr timeRange) validate() error {
	start, end, err := tr.bounds()
	if err != nil {
		return err
	}
	if tr.Start == "" && tr.End == "" {
		return errInvalidFilter
	}
	if tr.Start != "" && tr.End != "" && !end.After(start) {
		return errInvalidFilter
	}
	return nil
}

func (pf propFilter) validate() error {
	if pf.Name == "" {
		return errInvalidFilter
	}
	// RFC 4791 9.7.2: is-not-defined is exclusive with time-range,
	// text-match and param-filter.
	if pf.IsNotDefined != nil && (pf.TimeRange != nil || pf.TextMatch != nil || len(pf.ParamFilters) > 0) {
		return errInvalidFilter
	}
	if pf.TimeRange != nil {
		if err := pf.TimeRange.validate(); err != nil {
			return err
		}
	}
	if pf.TextMatch != nil {
		if err := pf.TextMatch.validate(); err != nil {
			return err
		}
	}
	for _, pr := range pf.ParamFilters {
		if pr.Name == "" {
			return errInvalidFilter
		}
		// RFC 4791 9.7.3: a param-filter is is-not-defined, a text-match,
		// or neither (an existence test on the parameter); never both.
		if pr.IsNotDefined != nil && pr.TextMatch != nil {
			return errInvalidFilter
		}
		if pr.TextMatch != nil {
			if err := pr.TextMatch.validate(); err != nil {
				return err
			}
		}
	}
	return nil
}

func (f compFilter) validate() error {
	if f.Name == "" {
		return errInvalidFilter
	}
	if f.TimeRange != nil {
		if err := f.TimeRange.validate(); err != nil {
			return err
		}
	}
	for _, pf := range f.PropFilters {
		if err := pf.validate(); err != nil {
			return err
		}
	}
	for _, cf := range f.CompFilters {
		if err := cf.validate(); err != nil {
			return err
		}
	}
	return nil
}

const icalUTC = "20060102T150405Z"

type timeRange struct {
	Start string `xml:"start,attr"`
	End   string `xml:"end,attr"`
}

// bounds returns the range; a zero time means open-ended.
func (tr *timeRange) bounds() (start, end time.Time, err error) {
	if tr.Start != "" {
		if start, err = time.Parse(icalUTC, tr.Start); err != nil {
			return
		}
	}
	if tr.End != "" {
		end, err = time.Parse(icalUTC, tr.End)
	}
	return
}

type textMatch struct {
	Text      string `xml:",chardata"`
	Collation string `xml:"collation,attr"`
	Negate    string `xml:"negate-condition,attr"`
}

type paramFilter struct {
	Name         string     `xml:"name,attr"`
	IsNotDefined *struct{}  `xml:"urn:ietf:params:xml:ns:caldav is-not-defined"`
	TextMatch    *textMatch `xml:"urn:ietf:params:xml:ns:caldav text-match"`
}

type propFilter struct {
	Name         string        `xml:"name,attr"`
	IsNotDefined *struct{}     `xml:"urn:ietf:params:xml:ns:caldav is-not-defined"`
	TimeRange    *timeRange    `xml:"urn:ietf:params:xml:ns:caldav time-range"`
	TextMatch    *textMatch    `xml:"urn:ietf:params:xml:ns:caldav text-match"`
	ParamFilters []paramFilter `xml:"urn:ietf:params:xml:ns:caldav param-filter"`
}

type compFilter struct {
	Name         string       `xml:"name,attr"`
	IsNotDefined *struct{}    `xml:"urn:ietf:params:xml:ns:caldav is-not-defined"`
	TimeRange    *timeRange   `xml:"urn:ietf:params:xml:ns:caldav time-range"`
	PropFilters  []propFilter `xml:"urn:ietf:params:xml:ns:caldav prop-filter"`
	CompFilters  []compFilter `xml:"urn:ietf:params:xml:ns:caldav comp-filter"`
}

// foldFor returns s folded for a collation: i;octet compares octets,
// i;ascii-casemap folds only US-ASCII letters (RFC 4790 9.2), and
// i;unicode-casemap prepares s per RFC 5051.
func foldFor(collation, s string) string {
	switch collation {
	case "i;octet":
		return s
	case "i;ascii-casemap":
		return strings.Map(func(r rune) rune {
			if r >= 'A' && r <= 'Z' {
				return r + ('a' - 'A')
			}
			return r
		}, s)
	default:
		return prepareUnicode(s)
	}
}

// prepareUnicode folds s for the i;unicode-casemap collation (RFC 5051
// section 2): each codepoint is converted to its titlecase mapping and
// then recursively decomposed (canonical and compatibility
// decompositions). Processing rune by rune keeps the original codepoint
// order, as the RFC prescribes; the prepared strings compare as octets.
func prepareUnicode(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		b.WriteString(norm.NFKD.String(string(unicode.ToTitle(r))))
	}
	return b.String()
}

// foldCollation resolves the collation of a CalDAV text-match: an absent
// attribute or the "default" identifier means i;ascii-casemap
// (RFC 4791 7.5 and 9.7.4).
func (tm *textMatch) foldCollation() string {
	if tm.Collation == "" || tm.Collation == "default" {
		return "i;ascii-casemap"
	}
	return tm.Collation
}

func (tm *textMatch) contains(value string) bool {
	c := tm.foldCollation()
	a, b := foldFor(c, value), foldFor(c, tm.Text)
	return strings.Contains(a, b)
}

func (tm *textMatch) matches(value string) bool {
	return tm.contains(value) != (tm.Negate == "yes")
}

func (tm *textMatch) matchProperty(property *ical.Prop) bool {
	valueType := property.ValueType()
	if valueType != ical.ValueText && valueType != ical.ValueDefault {
		return tm.matches(property.Value)
	}
	values, err := property.TextList()
	if err != nil {
		return tm.matches(property.Value)
	}
	matched := false
	for _, value := range values {
		matched = matched || tm.contains(value)
	}
	return matched != (tm.Negate == "yes")
}

type filterStats struct {
	unknownZones int
	incomplete   map[string]int
}

func (s *filterStats) observe(err error) {
	if s == nil || err == nil {
		return
	}
	status := icaltime.StatusOf(err)
	if status == icaltime.StatusUnknownZone {
		s.unknownZones++
		return
	}
	switch status {
	case icaltime.StatusResolved:
		return
	case icaltime.StatusUnsupported, icaltime.StatusLimitExceeded, icaltime.StatusInvalidValue, icaltime.StatusZoneCoverage:
	default:
		status = icaltime.StatusError
	}
	if s.incomplete == nil {
		s.incomplete = make(map[string]int)
	}
	s.incomplete[string(status)]++
}

// matchComp reports whether component c satisfies filter f (whose name is
// assumed to have been matched against c by the caller).
func matchComp(c *ical.Component, f compFilter, evaluator *icaltime.Evaluator) bool {
	return matchCompObserved(c, f, evaluator, nil)
}

func matchCompObserved(c *ical.Component, f compFilter, evaluator *icaltime.Evaluator, stats *filterStats) bool {
	for _, pf := range f.PropFilters {
		if !matchPropObserved(c, pf, evaluator, stats) {
			return false
		}
	}
	for _, cf := range f.CompFilters {
		var same []*ical.Component
		for _, ch := range c.Children {
			if strings.EqualFold(ch.Name, cf.Name) {
				same = append(same, ch)
			}
		}
		if cf.IsNotDefined != nil {
			if len(same) > 0 {
				return false
			}
			continue
		}
		var rs, re time.Time
		if cf.TimeRange != nil {
			var err error
			if rs, re, err = cf.TimeRange.bounds(); err != nil {
				return false
			}
		}
		found := false
		for _, ch := range same {
			if !matchCompObserved(ch, compFilter{PropFilters: cf.PropFilters, CompFilters: cf.CompFilters}, evaluator, stats) {
				continue
			}
			if cf.TimeRange == nil {
				found = true
				break
			}
			var matched bool
			if ch.Name == ical.CompAlarm {
				matched = matchAlarmObserved(ch, c, rs, re, evaluator, stats)
			} else {
				matched = overlapsObserved(ch, rs, re, evaluator, stats)
			}
			if matched {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func matchProp(c *ical.Component, pf propFilter, evaluator *icaltime.Evaluator) bool {
	return matchPropObserved(c, pf, evaluator, nil)
}

func matchPropObserved(c *ical.Component, pf propFilter, evaluator *icaltime.Evaluator, stats *filterStats) bool {
	props := c.Props.Values(strings.ToUpper(pf.Name))
	if pf.IsNotDefined != nil {
		return len(props) == 0
	}
	if pf.TimeRange != nil && pf.TextMatch == nil && len(pf.ParamFilters) == 0 && evaluator != nil {
		// A pure time-range prop-filter follows the RFC 4791 9.9 property
		// predicate, including the effective DTEND/DUE derived from
		// DTSTART+DURATION when the literal property is absent.
		rs, re, err := pf.TimeRange.bounds()
		if err != nil {
			return false
		}
		matched, err := evaluator.MatchProperty(c, pf.Name, icaltime.Window{Start: rs, End: re})
		if err != nil {
			stats.observe(err)
			return timeEvaluationFailsOpen(err)
		}
		return matched
	}
	for i := range props {
		p := &props[i]
		if pf.TextMatch != nil && !pf.TextMatch.matchProperty(p) {
			continue
		}
		if pf.TimeRange != nil {
			rs, re, err := pf.TimeRange.bounds()
			if err != nil {
				continue
			}
			if evaluator != nil {
				t, resolveErr := evaluator.DateTime(p)
				if resolveErr != nil {
					stats.observe(resolveErr)
					if !timeEvaluationFailsOpen(resolveErr) {
						continue
					}
				} else if (!rs.IsZero() && t.Before(rs)) || (!re.IsZero() && !t.Before(re)) {
					continue
				}
			}
		}
		okParams := true
		for _, pr := range pf.ParamFilters {
			vals := p.Params.Values(pr.Name)
			switch {
			case pr.IsNotDefined != nil:
				okParams = len(vals) == 0
			case len(vals) == 0:
				okParams = false
			case pr.TextMatch != nil:
				any := false
				for _, v := range vals {
					any = any || pr.TextMatch.matches(v)
				}
				okParams = any
			}
			if !okParams {
				break
			}
		}
		if okParams {
			return true
		}
	}
	return false
}

func timeEvaluationFailsOpen(err error) bool {
	switch icaltime.StatusOf(err) {
	case icaltime.StatusUnknownZone, icaltime.StatusUnsupported, icaltime.StatusLimitExceeded, icaltime.StatusZoneCoverage, icaltime.StatusError:
		return true
	default:
		return false
	}
}

// overlapsSpan implements the RFC 4791 9.9 overlap test for one instance.
func overlapsSpan(s, e, rs, re time.Time) bool {
	if s.Equal(e) { // zero-length: start must lie in [rs, re)
		return (rs.IsZero() || !s.Before(rs)) && (re.IsZero() || s.Before(re))
	}
	return (re.IsZero() || s.Before(re)) && (rs.IsZero() || e.After(rs))
}

// overlapsObserved reports whether component c satisfies an RFC 4791 9.9
// component time-range. Evaluation errors are observed and fail open
// according to the established policy; authoritative non-matches (including
// invalid-value results) do not.
func overlapsObserved(c *ical.Component, rs, re time.Time, evaluator *icaltime.Evaluator, stats *filterStats) bool {
	if evaluator == nil {
		return true
	}
	matched, err := evaluator.MatchComponent(c, icaltime.Window{Start: rs, End: re})
	if err != nil {
		stats.observe(err)
		return timeEvaluationFailsOpen(err)
	}
	return matched
}

// matchAlarmObserved reports whether a VALARM child satisfies its comp-filter
// time-range, evaluated against its parent component per RFC 4791 9.9.
func matchAlarmObserved(alarm, parent *ical.Component, rs, re time.Time, evaluator *icaltime.Evaluator, stats *filterStats) bool {
	if evaluator == nil {
		return true
	}
	matched, err := evaluator.MatchAlarm(alarm, parent, icaltime.Window{Start: rs, End: re})
	if err != nil {
		stats.observe(err)
		return timeEvaluationFailsOpen(err)
	}
	return matched
}
