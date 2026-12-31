package dav

import (
	"strings"
	"testing"
)

func TestFoldFor(t *testing.T) {
	cases := []struct {
		collation, in, want string
	}{
		{"i;octet", "AbC", "AbC"},
		{"i;octet", "\u212A", "\u212A"},
		{"i;ascii-casemap", "AbC", "abc"},
		// i;ascii-casemap folds US-ASCII letters only: the Kelvin sign
		// (U+212A) must not become ASCII "k" (RFC 4790 3.2).
		{"i;ascii-casemap", "\u212A", "\u212A"},
		// i;unicode-casemap prepares per RFC 5051: titlecase mapping
		// then recursive decomposition. The Kelvin sign (U+212A)
		// compatibility-decomposes to uppercase "K".
		{"i;unicode-casemap", "\u212A", "K"},
		{"i;unicode-casemap", "AbC", "ABC"},
		{"i;unicode-casemap", "\u00C4", "A\u0308"},
		{"default", "AbC", "ABC"},
		{"", "AbC", "ABC"},
	}
	for _, c := range cases {
		if got := foldFor(c.collation, c.in); got != c.want {
			t.Errorf("foldFor(%q, %q) = %q, want %q", c.collation, c.in, got, c.want)
		}
	}
}

func TestTextMatchCollations(t *testing.T) {
	tm := &textMatch{Text: "k"}
	for _, c := range []string{"i;ascii-casemap", "i;octet"} {
		tm.Collation = c
		if tm.matches("\u212A") {
			t.Errorf("%s must not match the Kelvin sign against ASCII k", c)
		}
	}
	tm.Collation = "i;unicode-casemap"
	if !tm.matches("\u212A") {
		t.Error("i;unicode-casemap must fold the Kelvin sign to k")
	}
}

const tzICS = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\n" +
	"BEGIN:VTIMEZONE\r\nTZID:Europe/Berlin\r\nBEGIN:STANDARD\r\nDTSTART:19701025T030000\r\n" +
	"TZOFFSETFROM:+0200\r\nTZOFFSETTO:+0100\r\nEND:STANDARD\r\nEND:VTIMEZONE\r\nEND:VCALENDAR\r\n"

func TestValidTimezone(t *testing.T) {
	dup := strings.Replace(tzICS, "END:VCALENDAR", "BEGIN:VTIMEZONE\r\nTZID:X\r\nEND:VTIMEZONE\r\nEND:VCALENDAR", 1)
	extra := strings.Replace(tzICS, "END:VCALENDAR", "BEGIN:VEVENT\r\nUID:x\r\nEND:VEVENT\r\nEND:VCALENDAR", 1)
	accepted := []string{
		tzICS,
		// A leading BOM is tolerated, as everywhere (deliberate divergence).
		"\xEF\xBB\xBF" + tzICS,
		// Property and component names are case-insensitive (RFC 5545 3.1).
		"begin:vcalendar\r\nversion:2.0\r\nbegin:vtimezone\r\ntzid:Europe/Berlin\r\nend:vtimezone\r\nend:vcalendar\r\n",
		// LF-only line endings are tolerated.
		"BEGIN:VCALENDAR\nVERSION:2.0\nBEGIN:VTIMEZONE\nTZID:Europe/Berlin\nEND:VTIMEZONE\nEND:VCALENDAR\n",
		// PRODID is not required in a calendar-timezone value, even though
		// RFC 5545 3.4 requires it in iCalendar objects generally: real
		// clients omit it here.
		"BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VTIMEZONE\r\nTZID:Europe/Berlin\r\nEND:VTIMEZONE\r\nEND:VCALENDAR\r\n",
		// TZID may carry parameters (e.g. X-LIC-LOCATION).
		"BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VTIMEZONE\r\nTZID;X-LIC-LOCATION=America/New_York:America/New_York\r\nEND:VTIMEZONE\r\nEND:VCALENDAR\r\n",
		// Folded content lines are unfolded before parsing (RFC 5545 3.1).
		"BEGIN:VCALENDAR\r\nVERSION:2.\r\n 0\r\nBEGIN:VTIMEZONE\r\nTZID:Europe/Berlin\r\nEND:VTIMEZONE\r\nEND:VCALENDAR\r\n",
		// A DAYLIGHT-only VTIMEZONE is fine.
		"BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VTIMEZONE\r\nTZID:X\r\nBEGIN:DAYLIGHT\r\nDTSTART:19870405T020000\r\nTZOFFSETFROM:-0500\r\nTZOFFSETTO:-0400\r\nEND:DAYLIGHT\r\nEND:VTIMEZONE\r\nEND:VCALENDAR\r\n",
	}
	for _, g := range accepted {
		if !validTimezone(g) {
			t.Errorf("valid calendar-timezone rejected: %q", g)
		}
	}
	rejected := []string{
		"",
		"not an iCalendar object",
		"BEGIN:VTIMEZONE\r\nTZID:X\r\nEND:VTIMEZONE\r\n",         // not an iCalendar object
		strings.Replace(tzICS, "TZID:Europe/Berlin\r\n", "", 1),  // VTIMEZONE without TZID
		strings.Replace(tzICS, "TZID:Europe/Berlin", "TZID:", 1), // empty TZID
		strings.Replace(tzICS, "VERSION:2.0\r\n", "", 1),         // no VERSION
		strings.Replace(tzICS, "VERSION:2.0", "VERSION:1.0", 1),  // wrong VERSION
		dup,   // two VTIMEZONE components
		extra, // a component beside the VTIMEZONE
	}
	for _, b := range rejected {
		if validTimezone(b) {
			t.Errorf("calendar-timezone accepted: %q", b)
		}
	}
}

func TestCalFilterValidation(t *testing.T) {
	// RFC 4791 9.7.3: a param-filter with neither is-not-defined nor
	// text-match is an existence test on the parameter.
	bare := propFilter{Name: "ATTENDEE", ParamFilters: []paramFilter{{Name: "CN"}}}
	if err := bare.validate(); err != nil {
		t.Errorf("param-filter existence test rejected: %v", err)
	}
	both := paramFilter{Name: "CN", TextMatch: &textMatch{}}
	both.IsNotDefined = &struct{}{}
	if err := (propFilter{Name: "ATTENDEE", ParamFilters: []paramFilter{both}}).validate(); err == nil {
		t.Error("param-filter with both is-not-defined and text-match accepted")
	}
	ind := propFilter{Name: "ATTENDEE", TextMatch: &textMatch{}}
	ind.IsNotDefined = &struct{}{}
	if err := ind.validate(); err == nil {
		t.Error("prop-filter with is-not-defined and text-match accepted")
	}
	if err := (propFilter{Name: "ATTENDEE", ParamFilters: []paramFilter{{Name: "CN", TextMatch: &textMatch{}}}}).validate(); err != nil {
		t.Errorf("valid prop-filter rejected: %v", err)
	}
}

func TestCardFilterValidation(t *testing.T) {
	bad := []cardFilterSpec{
		{PropFilters: []cardPropFilter{func() cardPropFilter {
			pf := cardPropFilter{Name: "FN", TextMatches: []cardTextMatch{{}}}
			pf.IsNotDefined = &struct{}{}
			return pf
		}()}},
		{PropFilters: []cardPropFilter{{Name: "EMAIL", ParamFilters: []cardParamFilter{func() cardParamFilter {
			pf := cardParamFilter{Name: "TYPE", TextMatch: &cardTextMatch{}}
			pf.IsNotDefined = &struct{}{}
			return pf
		}()}}}},
	}
	for i, f := range bad {
		if err := f.validate(); err == nil {
			t.Errorf("invalid card filter %d accepted", i)
		}
	}
	// RFC 6352 10.5.1/10.5.2: an empty prop-filter is an existence test
	// on the property, an empty param-filter on the parameter.
	good := []cardFilterSpec{
		{PropFilters: []cardPropFilter{{Name: "FN", TextMatches: []cardTextMatch{{Text: "bob"}}}}},
		{PropFilters: []cardPropFilter{{Name: "FN"}}},
		{PropFilters: []cardPropFilter{{Name: "EMAIL", ParamFilters: []cardParamFilter{{Name: "TYPE"}}}}},
	}
	for i, f := range good {
		if err := f.validate(); err != nil {
			t.Errorf("valid card filter %d rejected: %v", i, err)
		}
	}
}

func TestWeakETagMatcher(t *testing.T) {
	m := weakETagMatcher(`"abc", W/"def"`)
	if !m("abc") || !m("def") {
		t.Error("weak comparison must ignore the W/ prefix and honor lists")
	}
	if m("xyz") {
		t.Error("unrelated etag matched")
	}
	if !weakETagMatcher("*")("anything") {
		t.Error("* must match any etag")
	}
	// A compressing proxy (e.g. Caddy) appends "-gzip", "-br" or "-zstd"
	// to the ETag it hands out, inside the closing quote ("abc-gzip");
	// the client echoes that back, so the suffixes are stripped
	// deliberately. The after-the-quote form is tolerated too.
	if !weakETagMatcher(`"abc-gzip"`)(`abc`) || !weakETagMatcher(`"abc-br"`)(`abc`) || !weakETagMatcher(`"abc-zstd"`)(`abc`) {
		t.Error("proxy-suffixed validator must match")
	}
	if !weakETagMatcher(`"abc"-zstd`)(`abc`) || !weakETagMatcher(`W/"abc-gzip"`)(`abc`) {
		t.Error("proxy-suffixed validator must match")
	}
	if weakETagMatcher(`"abc-xyz"`)(`abc`) {
		t.Error("unrelated suffix matched")
	}
	if weakETagMatcher(`"abc-gzip"`)(`abcd`) {
		t.Error("suffix stripping must not make different etags match")
	}
}
