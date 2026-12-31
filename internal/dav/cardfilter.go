package dav

import (
	"errors"
	"strings"

	"github.com/emersion/go-vcard"
)

var (
	errInvalidFilter        = errors.New("invalid filter")
	errUnsupportedCollation = errors.New("unsupported collation")
)

// isASCIIDigits reports whether s is a non-empty run of ASCII digits, the
// only form RFC 6352 8.6.1 allows for nresults (no sign, no whitespace, no
// other Unicode digits).
func isASCIIDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// validTest and validCollation check the attribute values the RFC 6352 DTD
// restricts. "default" (RFC 4790 3.1) means the server default collation;
// anything unsupported is rejected with a supported-collation precondition.
// A nil attribute is absent and takes its DTD default; a present attribute
// must hold one of the enumerated tokens (an explicit empty value is not
// one of them).
func validTest(t *string) bool {
	return t == nil || *t == "anyof" || *t == "allof"
}
func validCollation(c string) bool {
	switch c {
	case "", "default", "i;ascii-casemap", "i;unicode-casemap", "i;octet":
		return true
	}
	return false
}

func (tm cardTextMatch) validate() error {
	if tm.MatchType != nil {
		switch *tm.MatchType {
		case "equals", "contains", "starts-with", "ends-with":
		default:
			return errInvalidFilter
		}
	}
	if !validCollation(tm.Collation) {
		return errUnsupportedCollation
	}
	// negate-condition: (yes | no) "no" per the RFC 6352 10.5.3 DTD.
	if tm.Negate != nil && *tm.Negate != "yes" && *tm.Negate != "no" {
		return errInvalidFilter
	}
	return nil
}

// validate checks the whole filter tree against the RFC 6352 10.4/10.5 DTD.
func (f cardFilterSpec) validate() error {
	if !validTest(f.Test) {
		return errInvalidFilter
	}
	for _, pf := range f.PropFilters {
		if pf.Name == "" || !validTest(pf.Test) {
			return errInvalidFilter
		}
		for _, tm := range pf.TextMatches {
			if err := tm.validate(); err != nil {
				return err
			}
		}
		// RFC 6352 10.5.1: a prop-filter is is-not-defined, any
		// combination of text-match and param-filter, or empty — an
		// empty prop-filter matches when the named property exists.
		if pf.IsNotDefined != nil && (len(pf.TextMatches) > 0 || len(pf.ParamFilters) > 0) {
			return errInvalidFilter
		}
		for _, pr := range pf.ParamFilters {
			if pr.Name == "" {
				return errInvalidFilter
			}
			// RFC 6352 10.5.2: a param-filter is is-not-defined, a
			// text-match, or empty (an empty param-filter matches when
			// the named parameter exists); is-not-defined and text-match
			// together are invalid.
			if pr.IsNotDefined != nil && pr.TextMatch != nil {
				return errInvalidFilter
			}
			if pr.TextMatch != nil {
				if err := pr.TextMatch.validate(); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

type cardTextMatch struct {
	Text      string  `xml:",chardata"`
	Collation string  `xml:"collation,attr"`
	MatchType *string `xml:"match-type,attr"`
	Negate    *string `xml:"negate-condition,attr"`
}

func (tm cardTextMatch) matches(value string) bool {
	// RFC 6352 10.5.4: an absent collation attribute or the "default"
	// identifier means i;unicode-casemap.
	c := tm.Collation
	if c == "" || c == "default" {
		c = "i;unicode-casemap"
	}
	a, b := foldFor(c, value), foldFor(c, tm.Text)
	var ok bool
	switch {
	case tm.MatchType == nil:
		ok = strings.Contains(a, b)
	case *tm.MatchType == "equals":
		ok = a == b
	case *tm.MatchType == "starts-with":
		ok = strings.HasPrefix(a, b)
	case *tm.MatchType == "ends-with":
		ok = strings.HasSuffix(a, b)
	default:
		ok = strings.Contains(a, b)
	}
	negate := tm.Negate != nil && *tm.Negate == "yes"
	return ok != negate
}

type cardParamFilter struct {
	Name         string         `xml:"name,attr"`
	IsNotDefined *struct{}      `xml:"urn:ietf:params:xml:ns:carddav is-not-defined"`
	TextMatch    *cardTextMatch `xml:"urn:ietf:params:xml:ns:carddav text-match"`
}

type cardPropFilter struct {
	Name         string            `xml:"name,attr"`
	Test         *string           `xml:"test,attr"`
	IsNotDefined *struct{}         `xml:"urn:ietf:params:xml:ns:carddav is-not-defined"`
	TextMatches  []cardTextMatch   `xml:"urn:ietf:params:xml:ns:carddav text-match"`
	ParamFilters []cardParamFilter `xml:"urn:ietf:params:xml:ns:carddav param-filter"`
}

type cardFilterSpec struct {
	Test        *string          `xml:"test,attr"`
	PropFilters []cardPropFilter `xml:"urn:ietf:params:xml:ns:carddav prop-filter"`
}

func (f cardFilterSpec) match(card vcard.Card) bool {
	if len(f.PropFilters) == 0 {
		return true
	}
	all := f.Test != nil && *f.Test == "allof"
	for _, pf := range f.PropFilters {
		if pf.match(card) == !all {
			return !all
		}
	}
	return all
}

// splitCardGroup splits a filter or selection name into its group prefix
// and property name. RFC 6352 10.5.1/10.4.2: a name without a group prefix
// matches properties with any (or no) group prefix; a name with a prefix
// matches exactly that group and name.
func splitCardGroup(name string) (group, prop string) {
	if i := strings.Index(name, "."); i > 0 {
		return name[:i], name[i+1:]
	}
	return "", name
}

func (pf cardPropFilter) match(card vcard.Card) bool {
	group, name := splitCardGroup(pf.Name)
	var fields []*vcard.Field
	for k, v := range card {
		if !strings.EqualFold(k, name) {
			continue
		}
		if group == "" {
			fields = append(fields, v...)
			continue
		}
		for _, f := range v {
			if strings.EqualFold(f.Group, group) {
				fields = append(fields, f)
			}
		}
	}
	if pf.IsNotDefined != nil {
		return len(fields) == 0
	}
	if len(pf.TextMatches) == 0 && len(pf.ParamFilters) == 0 {
		return len(fields) > 0
	}
	all := pf.Test != nil && *pf.Test == "allof"
	for _, fld := range fields {
		conds := make([]bool, 0, len(pf.TextMatches)+len(pf.ParamFilters))
		for _, tm := range pf.TextMatches {
			conds = append(conds, tm.matches(fld.Value))
		}
		for _, pr := range pf.ParamFilters {
			vals := fld.Params[pr.Name]
			switch {
			case pr.IsNotDefined != nil:
				conds = append(conds, len(vals) == 0)
			case pr.TextMatch != nil:
				any := false
				for _, v := range vals {
					any = any || pr.TextMatch.matches(v)
				}
				conds = append(conds, any)
			default:
				conds = append(conds, len(vals) > 0)
			}
		}
		res := all
		for _, c := range conds {
			if all {
				res = res && c
			} else {
				res = res || c
			}
		}
		if res {
			return true
		}
	}
	return false
}
