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
)

// Parsed is the indexed metadata of a validated object.
type Parsed struct {
	UID       string
	Component string
	First     sql.NullInt64
	Last      sql.NullInt64
}

// utf8BOM is stripped before parsing: some clients prefix iCalendar and
// vCard data with a byte order mark, which RFC 5545 does not allow but
// which must not make the object invalid.
var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// Parse decodes iCalendar data, ignoring a leading UTF-8 BOM.
func Parse(data []byte) (*ical.Calendar, error) {
	return ical.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, utf8BOM))).Decode()
}

// ParseCard decodes a single vCard, ignoring a leading UTF-8 BOM.
func ParseCard(data []byte) (vcard.Card, error) {
	return vcard.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, utf8BOM))).Decode()
}

// Calendar validates an iCalendar object resource per RFC 4791 5.3.2.1
// and returns its index data. A non-empty errInner is the precondition
// element to report with a 403.
func Calendar(data []byte, allowed []string) (p Parsed, errInner string) {
	if !utf8.Valid(data) {
		return p, "<C:valid-calendar-data/>" // RFC 5545 3.1: content is UTF-8
	}
	cal, err := Parse(data)
	if err != nil {
		return p, "<C:valid-calendar-data/>"
	}
	if v, _ := cal.Props.Text(ical.PropVersion); v != "2.0" {
		return p, "<C:valid-calendar-data/>"
	}
	// RFC 5545 3.7: the PRODID property MUST be present in every iCalendar
	// object, so its absence is invalid data, not merely a SHOULD-level gap.
	if v, _ := cal.Props.Text(ical.PropProductID); strings.TrimSpace(v) == "" {
		return p, "<C:valid-calendar-data/>"
	}
	if cal.Props.Get(ical.PropMethod) != nil {
		return p, "<C:valid-calendar-object-resource/>"
	}
	var main []*ical.Component
	for _, c := range cal.Children {
		if c.Name != ical.CompTimezone {
			main = append(main, c)
		}
	}
	if len(main) == 0 {
		return p, "<C:valid-calendar-object-resource/>"
	}
	p.Component = main[0].Name
	p.UID, _ = main[0].Props.Text(ical.PropUID)
	if p.UID == "" {
		return p, "<C:valid-calendar-object-resource/>"
	}
	for _, c := range main {
		uid, _ := c.Props.Text(ical.PropUID)
		if c.Name != p.Component || uid != p.UID {
			return p, "<C:valid-calendar-object-resource/>"
		}
	}
	// RFC 5545 3.1: every content line's name must be an iana-token/x-name
	// and parameters must be well-formed; 3.3: values must match their
	// value-type grammar (an unparseable DTSTART/DTEND/DUE/DTSTAMP/DURATION
	// makes the object invalid data).
	if !checkLines(data) {
		return p, "<C:valid-calendar-data/>"
	}
	for _, c := range main {
		for _, name := range []string{ical.PropDateTimeStart, ical.PropDateTimeEnd, ical.PropDue, ical.PropDateTimeStamp, ical.PropRecurrenceID} {
			if pr := c.Props.Get(name); pr != nil && !validDateTime(*pr) {
				return p, "<C:valid-calendar-data/>"
			}
		}
		if pr := c.Props.Get(ical.PropDuration); pr != nil {
			if _, err := pr.Duration(); err != nil {
				return p, "<C:valid-calendar-data/>"
			}
		}
	}
	// RFC 5545 3.8.4.4: a component with RECURRENCE-ID is an override of a
	// recurrence instance of a master; an orphan override is invalid.
	hasMaster := false
	for _, c := range main {
		if c.Props.Get(ical.PropRecurrenceID) == nil {
			hasMaster = true
		}
	}
	for _, c := range main {
		if c.Props.Get(ical.PropRecurrenceID) != nil && !hasMaster {
			return p, "<C:valid-calendar-object-resource/>"
		}
	}
	ok := false
	for _, a := range allowed {
		ok = ok || a == p.Component
	}
	if !ok {
		return p, "<C:supported-calendar-component/>"
	}
	p.First, p.Last = occurrenceBounds(main)
	return p, ""
}

// dateTimeRE matches the RFC 5545 3.3.5 DATE / DATE-TIME value grammar.
var dateTimeRE = regexp.MustCompile(`^\d{8}(T\d{6}(Z)?)?$`)

// validDateTime checks a DATE-TIME property value: with a TZID parameter the
// zone cannot be resolved here, so the value grammar is checked; otherwise the
// value must parse as a date-time.
func validDateTime(pr ical.Prop) bool {
	if pr.Params.Get("TZID") != "" {
		return dateTimeRE.MatchString(pr.Value)
	}
	_, err := pr.DateTime(time.UTC)
	return err == nil
}

// checkLines validates the content-line grammar of RFC 5545 3.1 (shared with
// RFC 6350 3.3): each unfolded line is name *(";" param) ":" value, where
// name and parameter names are 1*(ALPHA / DIGIT / "-") and a parameter value
// is paramtext (no DQUOTE, ";" or ":") or a properly closed quoted-string.
func checkLines(data []byte) bool {
	lines := bytes.Split(bytes.ReplaceAll(bytes.TrimPrefix(data, utf8BOM), []byte("\r\n"), []byte("\n")), []byte("\n"))
	var logical []byte
	check := func(line []byte) bool {
		if len(line) == 0 {
			return false
		}
		i := 0
		for i < len(line) && (line[i] == '-' || line[i] >= '0' && line[i] <= '9' || line[i] >= 'A' && line[i] <= 'Z' || line[i] >= 'a' && line[i] <= 'z') {
			i++
		}
		if i == 0 || i >= len(line) || (line[i] != ':' && line[i] != ';') {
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
	for _, ln := range lines {
		if len(ln) == 0 {
			continue
		}
		if ln[0] == ' ' || ln[0] == '\t' {
			logical = append(logical, ln[1:]...) // folded continuation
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

// occurrenceBounds computes unix-second bounds over all components of one
// object. Anything it cannot determine yields NULL (unknown/unbounded),
// which keeps the object a candidate for every time-range query.
func occurrenceBounds(comps []*ical.Component) (first, last sql.NullInt64) {
	var lo, hi time.Time
	bounded := true
	for _, c := range comps {
		start, end, ok := Span(c)
		if !ok {
			return first, last
		}
		if lo.IsZero() || start.Before(lo) {
			lo = start
		}
		if end.After(hi) {
			hi = end
		}
		if c.Props.Get(ical.PropRecurrenceRule) != nil {
			ro, err := c.Props.RecurrenceRule()
			if err != nil {
				return first, last
			}
			switch {
			case ro.Count > 0 && ro.Count <= 5000:
				set, err := c.RecurrenceSet(time.UTC)
				if err != nil || set == nil {
					return first, last
				}
				all := set.All()
				if len(all) > 0 {
					if e := all[len(all)-1].Add(end.Sub(start)); e.After(hi) {
						hi = e
					}
				}
			case !ro.Until.IsZero():
				if e := ro.Until.Add(end.Sub(start)); e.After(hi) {
					hi = e
				}
			default:
				bounded = false
			}
		}
		if c.Props.Get(ical.PropRecurrenceDates) != nil {
			bounded = false
		}
	}
	first = sql.NullInt64{Int64: lo.Unix(), Valid: true}
	if bounded {
		last = sql.NullInt64{Int64: hi.Unix(), Valid: true}
	}
	return first, last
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

// Card validates a single vCard: RFC 6350 makes FN and UID mandatory, and
// RFC 6352 5.1 requires every card in an address book to carry a UID.
func Card(data []byte) (p Parsed, errInner string) {
	if !utf8.Valid(data) {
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
	if v := card.Value(vcard.FieldVersion); v != "3.0" && v != "4.0" && v != "2.1" {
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
