// Package index validates calendar and contact objects and extracts the
// metadata the store indexes (UID, component, occurrence bounds).
package index

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/emersion/go-ical"
	"github.com/emersion/go-vcard"

	"github.com/Top-Ranger/whitegopher/internal/icaltime"
)

const CurrentIndexVersion = icaltime.CurrentIndexVersion

// Parsed is the indexed metadata of a validated object.
type Parsed struct {
	UID              string
	Component        string
	First            sql.NullInt64
	Last             sql.NullInt64
	TimeIndexVersion int
}

// utf8BOM is stripped before parsing: some clients prefix iCalendar and
// vCard data with a byte order mark, which RFC 5545 does not allow but
// which must not make the object invalid.
var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// Parse decodes iCalendar data, ignoring a leading UTF-8 BOM.
func Parse(data []byte) (*ical.Calendar, error) {
	return ical.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, utf8BOM))).Decode()
}

func normalizeCardSemicolons(data []byte) []byte {
	var out bytes.Buffer
	var logical []byte
	flush := func() {
		if logical == nil {
			return
		}
		if _, value, ok := cardField(logical); ok {
			out.Write(logical[:len(logical)-len(value)])
			for i := 0; i < len(value); {
				if value[i] != '\\' {
					out.WriteByte(value[i])
					i++
					continue
				}
				j := i
				for j < len(value) && value[j] == '\\' {
					j++
				}
				if j < len(value) && value[j] == ';' && (j-i)%2 == 1 {
					out.Write(value[i : j-1])
					out.WriteByte(';')
					i = j + 1
					continue
				}
				out.Write(value[i:j])
				i = j
			}
		} else {
			out.Write(logical)
		}
		out.WriteString("\r\n")
		logical = nil
	}
	for len(data) > 0 {
		line := data
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			line = data[:i]
			data = data[i+1:]
		} else {
			data = nil
		}
		line = bytes.TrimSuffix(line, []byte("\r"))
		if len(line) > 1 && (line[0] == ' ' || line[0] == '\t') && logical != nil {
			logical = append(logical, line[1:]...)
			continue
		}
		flush()
		if len(line) == 0 {
			out.WriteString("\r\n")
			continue
		}
		logical = append(logical, line...)
	}
	flush()
	return out.Bytes()
}

// ParseCard decodes a single vCard, ignoring a leading UTF-8 BOM.
func ParseCard(data []byte) (vcard.Card, error) {
	data = normalizeCardSemicolons(bytes.TrimPrefix(data, utf8BOM))
	return vcard.NewDecoder(bytes.NewReader(data)).Decode()
}

// Calendar validates an iCalendar object resource per RFC 4791 5.3.2.1
// and returns its index data. A non-empty errInner is the precondition
// element to report with a 403.
func Calendar(data []byte, allowed []string) (p Parsed, errInner string) {
	return calendar(data, allowed, false)
}

func CalendarWithOptionalDTSTAMP(data []byte, allowed []string) (p Parsed, errInner string) {
	return calendar(data, allowed, true)
}

func calendar(data []byte, allowed []string, allowMissingDTSTAMP bool) (p Parsed, errInner string) {
	p.TimeIndexVersion = CurrentIndexVersion
	if !validUTF8Content(data) {
		return p, "<C:valid-calendar-data/>" // RFC 5545 3.1: content is UTF-8
	}
	cal, err := Parse(data)
	if err != nil {
		return p, "<C:valid-calendar-data/>"
	}
	if v, _ := cal.Props.Text(ical.PropVersion); v != "2.0" {
		return p, "<C:valid-calendar-data/>"
	}
	// RFC 5545 3.7.1/3.7.2: PRODID and VERSION MUST be present and MUST NOT
	// occur more than once.
	if v, _ := cal.Props.Text(ical.PropProductID); strings.TrimSpace(v) == "" {
		return p, "<C:valid-calendar-data/>"
	}
	if len(cal.Props.Values(ical.PropProductID)) > 1 || len(cal.Props.Values(ical.PropVersion)) > 1 {
		return p, "<C:valid-calendar-data/>"
	}
	if cal.Props.Get(ical.PropMethod) != nil {
		return p, "<C:valid-calendar-object-resource/>"
	}
	for _, c := range cal.Children {
		if c.Name == ical.CompAlarm {
			return p, "<C:valid-calendar-data/>"
		}
	}
	var main []*ical.Component
	for _, c := range cal.Children {
		if c.Name != ical.CompTimezone {
			main = append(main, c)
		}
	}
	if len(main) == 0 {
		return p, "<C:valid-calendar-data/>"
	}
	// isXName reports an non-standard (X-) component or property name,
	// which RFC 4791 5.3.3 requires servers to accept and preserve.
	isXName := func(name string) bool {
		return len(name) > 2 && (name[:2] == "X-" || name[:2] == "x-")
	}
	// The object's identity comes from the first standard (non-X-) component:
	// RFC 4791 5.3.3 makes X- components opaque extensions with no UID
	// requirement of their own. When every component is an X- extension the
	// object carries no UID and is stored unindexed.
	var primary *ical.Component
	for _, c := range main {
		if !isXName(c.Name) {
			primary = c
			break
		}
	}
	if primary == nil {
		p.Component = main[0].Name
	} else {
		p.Component = primary.Name
		p.UID, _ = primary.Props.Text(ical.PropUID)
		if p.UID == "" {
			return p, "<C:valid-calendar-data/>"
		}
	}
	for _, c := range main {
		if isXName(c.Name) {
			continue // non-standard components are opaque extensions
		}
		if !validRequiredProperties(c, allowMissingDTSTAMP) {
			return p, "<C:valid-calendar-data/>"
		}
		uid, _ := c.Props.Text(ical.PropUID)
		if c.Name != p.Component || uid != p.UID {
			return p, "<C:valid-calendar-object-resource/>"
		}
	}
	// RFC 6638 3.2.4.2: every component of a scheduling object resource must
	// carry the same ORGANIZER value when one is present, and RFC 6638 7.1
	// requires the SCHEDULE-AGENT parameter to agree on every ORGANIZER and
	// on every ATTENDEE naming the same calendar user (absent means SERVER).
	var organizerVal, organizerAgent string
	attendeeAgent := map[string]string{}
	agentOf := func(pr *ical.Prop) string {
		if a := pr.Params.Get("SCHEDULE-AGENT"); a != "" {
			return strings.ToUpper(a)
		}
		return "SERVER"
	}
	for _, c := range main {
		if isXName(c.Name) {
			continue
		}
		if o := c.Props.Get(ical.PropOrganizer); o != nil {
			v := strings.ToLower(strings.TrimSpace(o.Value))
			a := agentOf(o)
			if organizerVal == "" {
				organizerVal, organizerAgent = v, a
			} else if v != organizerVal {
				return p, "<C:same-organizer-in-all-components/>"
			} else if a != organizerAgent {
				return p, "<C:valid-calendar-data/>"
			}
		}
		for i := range c.Props[ical.PropAttendee] {
			at := &c.Props[ical.PropAttendee][i]
			key := strings.ToLower(strings.TrimSpace(at.Value))
			a := agentOf(at)
			if prev, ok := attendeeAgent[key]; ok && prev != a {
				return p, "<C:valid-calendar-data/>"
			}
			attendeeAgent[key] = a
		}
	}
	// RFC 5545 3.1: every content line's name must be an iana-token/x-name
	// and parameters must be well-formed; 3.3: values must match their
	// value-type grammar (an unparseable DTSTART/DTEND/DUE/DTSTAMP/DURATION
	// makes the object invalid data).
	if !checkLines(data) || !validCalendarData(cal, main) {
		return p, "<C:valid-calendar-data/>"
	}
	// RFC 5545 3.2.19/3.6.5: VTIMEZONE components must be well-formed,
	// uniquely identified, and every TZID used alongside them must match a
	// definition. Objects that use a TZID without defining any VTIMEZONE at
	// all are accepted (treated as unindexed) for interoperability with
	// clients that send bare IANA zone names; see docs/features.md.
	if bad := validateTimezones(cal); bad != "" {
		return p, bad
	}
	ok := false
	for _, a := range allowed {
		ok = ok || a == p.Component || isXName(p.Component)
	}
	if !ok {
		return p, "<C:supported-calendar-component/>"
	}
	p.First, p.Last = occurrenceBounds(cal, main)
	return p, ""
}

// unfold returns the content with folded continuation lines joined back, so
// validation runs on logical lines. RFC 5545 3.1 notes that simple
// implementations may fold in the middle of a UTF-8 multi-octet sequence and
// that implementations must unfold so the original sequence is restored; the
// raw bytes of such a line are not valid UTF-8, the unfolded bytes are.
func unfold(data []byte) []byte {
	data = bytes.TrimPrefix(data, utf8BOM)
	lines := bytes.Split(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n")), []byte("\n"))
	var out []byte
	for _, ln := range lines {
		if len(ln) == 0 {
			continue
		}
		if (ln[0] == ' ' || ln[0] == '\t') && len(out) > 0 {
			out = append(out, ln[1:]...)
			continue
		}
		if len(out) > 0 {
			out = append(out, '\n')
		}
		out = append(out, ln...)
	}
	return out
}

// validUTF8Content reports whether the content is valid UTF-8 once folded
// lines are joined (RFC 5545 3.1 / RFC 6350 3.2: content is UTF-8).
func validUTF8Content(data []byte) bool {
	return utf8.Valid(unfold(data))
}

// validateTimezones checks the VTIMEZONE components of an object and the
// TZID parameter values used in it (RFC 5545 3.2.19, 3.6.5). It returns the
// precondition element to report, or "" when the object is acceptable.
//
// Objects that define no VTIMEZONE at all are accepted: clients commonly
// send bare IANA zone names (Europe/Berlin, America/New_York) without an
// embedded definition, and rejecting those would break interoperability;
// such times are indexed as unindexed (docs/features.md). Once an object
// does define VTIMEZONE components, every TZID it uses must match one of
// them (a solidus-prefixed value names a globally registered zone and needs
// no local definition).
func validateTimezones(cal *ical.Calendar) string {
	defined := map[string]bool{}
	zones := 0
	for _, c := range cal.Children {
		if c.Name != ical.CompTimezone {
			continue
		}
		zones++
		tzid, _ := c.Props.Text(ical.PropTimezoneID)
		if tzid == "" || len(c.Props.Values(ical.PropTimezoneID)) != 1 || defined[tzid] {
			// RFC 5545 3.6.5: TZID is REQUIRED and unique per VTIMEZONE.
			return "<C:valid-calendar-data/>"
		}
		defined[tzid] = true
		observances := 0
		for _, sub := range c.Children {
			if sub.Name != ical.CompTimezoneStandard && sub.Name != ical.CompTimezoneDaylight {
				continue
			}
			observances++
			for _, name := range []string{ical.PropDateTimeStart, ical.PropTimezoneOffsetFrom, ical.PropTimezoneOffsetTo} {
				if len(sub.Props.Values(name)) != 1 {
					return "<C:valid-calendar-data/>"
				}
			}
			if !validDateTime(*sub.Props.Get(ical.PropDateTimeStart)) {
				return "<C:valid-calendar-data/>"
			}
		}
		if observances == 0 {
			return "<C:valid-calendar-data/>"
		}
	}
	if zones == 0 {
		return ""
	}
	var walk func(comps []*ical.Component) string
	walk = func(comps []*ical.Component) string {
		for _, c := range comps {
			if c.Name == ical.CompTimezone {
				continue
			}
			for _, props := range c.Props {
				for _, pr := range props {
					tzid := pr.Params.Get(ical.PropTimezoneID)
					if tzid == "" || strings.HasPrefix(tzid, "/") {
						continue
					}
					if !defined[tzid] {
						return "<C:valid-calendar-object-resource/>"
					}
				}
			}
			if bad := walk(c.Children); bad != "" {
				return bad
			}
		}
		return ""
	}
	return walk(cal.Children)
}

// dateTimeRE matches the RFC 5545 3.3.5 DATE / DATE-TIME value grammar.
var dateTimeRE = regexp.MustCompile(`^\d{8}(T\d{6}(Z)?)?$`)

// validDateTime checks a DATE-TIME property value: with a TZID parameter the
// zone cannot be resolved here, so the value grammar is checked; otherwise the
// value must parse as a date-time.
func validDateTime(pr ical.Prop) bool {
	if pr.ValueType() != ical.ValueDate && pr.ValueType() != ical.ValueDateTime || !dateTimeRE.MatchString(pr.Value) {
		return false
	}
	if pr.ValueType() == ical.ValueDate {
		if pr.Params.Get("TZID") != "" || strings.Contains(pr.Value, "T") {
			return false
		}
		_, err := time.Parse("20060102", pr.Value)
		return err == nil
	}
	if strings.Contains(pr.Value, "T") == false {
		return false
	}
	if pr.Params.Get("TZID") != "" {
		if strings.HasSuffix(pr.Value, "Z") {
			return false
		}
		_, err := time.Parse("20060102T150405", pr.Value)
		return err == nil
	}
	layout := "20060102T150405"
	if strings.HasSuffix(pr.Value, "Z") {
		layout = "20060102T150405Z"
	}
	_, err := time.Parse(layout, pr.Value)
	return err == nil
}

// checkLines validates the content-line grammar of RFC 5545 3.1 (shared with
// RFC 6350 3.3): each unfolded line is [group "."] name *(";" param) ":" value,
// where group, name and parameter names are 1*(ALPHA / DIGIT / "-") and a
// parameter value is paramtext (no DQUOTE, ";" or ":") or a properly closed
// quoted-string. The group prefix is vCard-only (RFC 6350 3.3 / RFC 2426 2.2);
// RFC 5545 has no group construct, but accepting it there too is harmless
// because iana-token names never contain ".".
func checkLines(data []byte) bool {
	data = bytes.TrimPrefix(data, utf8BOM)
	if len(data) < 2 || !bytes.HasSuffix(data, []byte("\r\n")) {
		return false
	}
	for i, b := range data {
		if b == '\r' && (i+1 >= len(data) || data[i+1] != '\n') || b == '\n' && (i == 0 || data[i-1] != '\r') {
			return false
		}
	}
	lines := bytes.Split(data, []byte("\r\n"))
	var logical []byte
	isNameChar := func(c byte) bool {
		return c == '-' || c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z'
	}
	check := func(line []byte) bool {
		if len(line) == 0 {
			return false
		}
		i := 0
		for i < len(line) && isNameChar(line[i]) {
			i++
		}
		if i == 0 {
			return false
		}
		// Optional group prefix: group "." name (RFC 6350 3.3).
		if i < len(line) && line[i] == '.' {
			i++
			start := i
			for i < len(line) && isNameChar(line[i]) {
				i++
			}
			if i == start {
				return false
			}
		}
		if i >= len(line) || (line[i] != ':' && line[i] != ';') {
			return false
		}
		if line[i] == ':' {
			return true
		}
		// parameter section: scan to the ':' that ends it, tracking quotes
		j := i
		for j < len(line) {
			switch line[j] {
			case '"':
				j++
				closed := false
				for j < len(line) {
					if line[j] == '"' {
						closed = true
						j++
						break
					}
					j++
				}
				if !closed {
					return false
				}
			case ';':
				j++
			case ':':
				return true
			default:
				j++
			}
		}
		return false
	}
	for i, ln := range lines {
		if len(ln) == 0 {
			if i == len(lines)-1 {
				continue
			}
			return false
		}
		if ln[0] == ' ' || ln[0] == '\t' {
			if len(ln) == 1 || logical == nil {
				return false
			}
			logical = append(logical, ln[1:]...)
			continue
		}
		if logical != nil && !check(logical) {
			return false
		}
		logical = append([]byte(nil), ln...)
	}
	if logical != nil && !check(logical) {
		return false
	}
	return true
}

// cardNameChar reports whether c is valid in a group, property or parameter
// name (RFC 6350 3.3, RFC 2426 2.2).
func cardNameChar(c byte) bool {
	return c == '-' || c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z'
}

// cardField splits one logical content line into its upper-cased property
// name and raw value, mirroring the grammar checkLines enforces.
func cardField(line []byte) (name string, value []byte, ok bool) {
	i := 0
	for i < len(line) && cardNameChar(line[i]) {
		i++
	}
	if i == 0 {
		return "", nil, false
	}
	start := 0
	if i < len(line) && line[i] == '.' {
		i++
		start = i
		for i < len(line) && cardNameChar(line[i]) {
			i++
		}
		if i == start {
			return "", nil, false
		}
	}
	name = strings.ToUpper(string(line[start:i]))
	for i < len(line) && line[i] != ':' {
		if line[i] == '"' {
			i++
			for i < len(line) && line[i] != '"' {
				i++
			}
			if i >= len(line) {
				return "", nil, false
			}
		}
		i++
	}
	if i >= len(line) {
		return "", nil, false
	}
	return name, line[i+1:], true
}

// cardComponents counts the SEMI-COLON-separated components of a structured
// value; a backslash escapes the following character (RFC 6350 3.3).
func cardComponents(value []byte) int {
	n := 1
	for i := 0; i < len(value); i++ {
		if value[i] == '\\' {
			i++
			continue
		}
		if value[i] == ';' {
			n++
		}
	}
	return n
}

// checkCardStructured enforces the structured N and ADR value grammars. For
// 3.0 cards RFC 2426 allows 1-5 N components (n-value = 0*4(text-value
// *("," text-value) ";") text-value) and 1-7 ADR components (adr-value =
// 0*6(text-value ";") text-value) and requires N to be present; for 4.0 cards
// RFC 6350 6.2.2/6.3.1 fix N at five components (N-value = list-component
// 4(";" list-component)) and ADR at seven.
func checkCardStructured(data []byte, version string) bool {
	if version != "3.0" && version != "4.0" {
		return true
	}
	var logical []byte
	hasN := false
	check := func(line []byte) bool {
		name, value, ok := cardField(line)
		if !ok {
			return true
		}
		switch name {
		case "N":
			hasN = true
			if version == "3.0" {
				return cardComponents(value) <= 5
			}
			return cardComponents(value) == 5
		case "ADR":
			if version == "3.0" {
				return cardComponents(value) <= 7
			}
			return cardComponents(value) == 7
		}
		return true
	}
	for _, ln := range bytes.Split(bytes.ReplaceAll(bytes.TrimPrefix(data, utf8BOM), []byte("\r\n"), []byte("\n")), []byte("\n")) {
		if len(ln) == 0 {
			continue
		}
		if ln[0] == ' ' || ln[0] == '\t' {
			logical = append(logical, ln[1:]...)
			continue
		}
		if logical != nil && !check(logical) {
			return false
		}
		logical = append([]byte(nil), ln...)
	}
	if logical != nil && !check(logical) {
		return false
	}
	return version != "3.0" || hasN
}

// occurrenceBounds computes unix-second bounds over all components of one
// object. Only complete, finite evaluations receive authoritative bounds.
// Anything else yields NULL so the object remains a candidate for every query.
func occurrenceBounds(cal *ical.Calendar, comps []*ical.Component) (first, last sql.NullInt64) {
	evaluator, err := icaltime.NewEvaluator(cal, nil)
	if err != nil || unindexedTemporalComponents(comps, evaluator) {
		return first, last
	}
	var lo, hi time.Time
	haveBounds := false
	for _, c := range comps {
		if strings.HasPrefix(c.Name, "X-") || strings.HasPrefix(c.Name, "x-") {
			continue
		}
		if c.Name == ical.CompFreeBusy {
			return sql.NullInt64{}, sql.NullInt64{}
		}
		if c.Props.Get(ical.PropRecurrenceID) != nil && hasRecurrenceMaster(comps, c) {
			continue
		}
		result := evaluator.Occurrences(c, icaltime.Window{})
		if !result.Complete() {
			return sql.NullInt64{}, sql.NullInt64{}
		}
		for _, instance := range result.Instances {
			if !haveBounds || instance.Start.Before(lo) {
				lo = instance.Start
			}
			if !haveBounds || instance.End.After(hi) {
				hi = instance.End
			}
			haveBounds = true
		}
	}
	if !haveBounds {
		return first, last
	}
	return sql.NullInt64{Int64: lo.Unix(), Valid: true}, sql.NullInt64{Int64: hi.Unix(), Valid: true}
}

func unindexedTemporalComponents(comps []*ical.Component, evaluator *icaltime.Evaluator) bool {
	work := 0
	for _, c := range comps {
		if strings.HasPrefix(c.Name, "X-") || strings.HasPrefix(c.Name, "x-") {
			continue
		}
		for _, name := range []string{ical.PropDateTimeStart, ical.PropDateTimeEnd, ical.PropDue, ical.PropRecurrenceID, ical.PropRecurrenceDates, ical.PropExceptionDates} {
			for _, property := range c.Props.Values(name) {
				values := []string{property.Value}
				if name == ical.PropRecurrenceDates || name == ical.PropExceptionDates {
					values = strings.Split(property.Value, ",")
				}
				for _, value := range values {
					work++
					if work > icaltime.MaxRecurrenceInstances {
						return true
					}
					candidate := property
					candidate.Value = value
					wall, err := icaltime.ParseWallTime(&candidate)
					if err != nil || wall.Form == icaltime.FormFloating || wall.Form == icaltime.FormDate {
						return true
					}
					if _, err := evaluator.Resolve(&candidate); err != nil {
						return true
					}
				}
			}
		}
	}
	return false
}

func hasRecurrenceMaster(comps []*ical.Component, override *ical.Component) bool {
	uid, _ := override.Props.Text(ical.PropUID)
	for _, candidate := range comps {
		if candidate == override || candidate.Name != override.Name || candidate.Props.Get(ical.PropRecurrenceID) != nil {
			continue
		}
		otherUID, _ := candidate.Props.Text(ical.PropUID)
		if otherUID == uid {
			return true
		}
	}
	return false
}

// Span returns DTSTART and the end (DTEND/DUE/DURATION/start).
func Span(c *ical.Component) (start, end time.Time, ok bool) {
	sp := c.Props.Get(ical.PropDateTimeStart)
	if sp == nil {
		if c.Name != ical.CompToDo {
			return start, end, false
		}
		if d := c.Props.Get(ical.PropDue); d != nil {
			t, err := d.DateTime(time.UTC)
			return t, t, err == nil
		}
		return start, end, false
	}
	start, err := sp.DateTime(time.UTC)
	if err != nil {
		return start, end, false
	}
	end = start
	switch {
	case c.Props.Get(ical.PropDateTimeEnd) != nil:
		end, err = c.Props.Get(ical.PropDateTimeEnd).DateTime(time.UTC)
	case c.Props.Get(ical.PropDue) != nil:
		end, err = c.Props.Get(ical.PropDue).DateTime(time.UTC)
	case c.Props.Get(ical.PropDuration) != nil:
		var d time.Duration
		d, err = c.Props.Get(ical.PropDuration).Duration()
		end = start.Add(d)
	case sp.ValueType() == ical.ValueDate:
		end = start.Add(24 * time.Hour)
	}
	if err != nil || end.Before(start) {
		return start, end, false
	}
	return start, end, true
}

// ParsePeriod parses one RFC 5545 3.3.9 period value ("start/end" or
// "start/duration") as a UTC, floating or all-day date-time pair.
func ParsePeriod(v string) (start, end time.Time, ok bool) {
	parts := strings.SplitN(v, "/", 2)
	if len(parts) != 2 {
		return start, end, false
	}
	parseTime := func(s string) (time.Time, error) {
		for _, f := range []string{"20060102T150405Z", "20060102T150405", "20060102"} {
			if t, err := time.Parse(f, s); err == nil {
				return t, nil
			}
		}
		return time.Time{}, errBadPeriod
	}
	var err error
	if start, err = parseTime(parts[0]); err != nil {
		return start, end, false
	}
	if end, err = parseTime(parts[1]); err != nil {
		d, derr := (&ical.Prop{Name: "X-PERIOD-END", Value: parts[1]}).Duration()
		if derr != nil {
			return start, end, false
		}
		end = start.Add(d)
	}
	if end.Before(start) {
		return start, end, false
	}
	return start, end, true
}

var errBadPeriod = errors.New("bad period value")

// Card validates a single vCard: RFC 6350 makes FN and UID mandatory, and
// RFC 6352 5.1 requires every card in an address book to carry a UID.
func Card(data []byte) (p Parsed, errInner string) {
	p.TimeIndexVersion = CurrentIndexVersion
	if !validUTF8Content(data) {
		return p, "<A:valid-address-data/>" // RFC 6350 3.2: content is UTF-8
	}
	// RFC 6350 3.3/5: content-line and parameter grammar (go-vcard is lenient,
	// so the raw lines are checked here).
	if !checkLines(data) {
		return p, "<A:valid-address-data/>"
	}
	dec := vcard.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, utf8BOM)))
	card, err := dec.Decode()
	if err != nil {
		return p, "<A:valid-address-data/>"
	}
	if _, err := dec.Decode(); !errors.Is(err, io.EOF) {
		return p, "<A:valid-address-data/>" // more than one card
	}
	version := card.Value(vcard.FieldVersion)
	if version != "3.0" && version != "4.0" && version != "2.1" {
		return p, "<A:valid-address-data/>"
	}
	if !checkCardStructured(data, version) || !validCardValues(data, version) || !validCardSemantics(data, version) {
		return p, "<A:valid-address-data/>"
	}
	p.Component = "VCARD"
	if strings.TrimSpace(card.Value(vcard.FieldFormattedName)) == "" {
		return p, "<A:valid-address-data/>" // RFC 6350 6.1.1: FN MUST be present
	}
	p.UID = strings.TrimSpace(card.Value(vcard.FieldUID))
	if p.UID == "" {
		return p, "<A:valid-address-data/>" // RFC 6352 5.1: a card MUST have a UID
	}
	return p, ""
}

// ETag returns the (unquoted) entity tag for object data.
func ETag(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:16])
}
