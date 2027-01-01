package index

import (
	"bytes"
	"encoding/base64"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/emersion/go-ical"
)

var utcDateTimeRE = regexp.MustCompile(`^\d{8}T\d{6}Z$`)
var durationRE = regexp.MustCompile(`^[+-]?P(?:\d+W|\d+D(?:T(?:\d+H(?:\d+M(?:\d+S)?)?|\d+M(?:\d+S)?|\d+S))?|T(?:\d+H(?:\d+M(?:\d+S)?)?|\d+M(?:\d+S)?|\d+S))$`)
var positiveDurationRE = regexp.MustCompile(`^\+?P(?:\d+W|\d+D(?:T(?:\d+H(?:\d+M(?:\d+S)?)?|\d+M(?:\d+S)?|\d+S))?|T(?:\d+H(?:\d+M(?:\d+S)?)?|\d+M(?:\d+S)?|\d+S))$`)
var integerRE = regexp.MustCompile(`^\d+$`)
var cardTokenRE = regexp.MustCompile(`^[A-Za-z0-9-]+$`)

func validUTCDateTime(pr *ical.Prop) bool {
	if pr == nil || pr.Params.Get("TZID") != "" || !utcDateTimeRE.MatchString(pr.Value) {
		return false
	}
	_, err := time.Parse("20060102T150405Z", pr.Value)
	return err == nil
}

func dateTimeForm(pr *ical.Prop) string {
	if pr.ValueType() == ical.ValueDate {
		return "DATE"
	}
	if pr.Params.Get("TZID") != "" {
		return "ZONED"
	}
	if strings.HasSuffix(pr.Value, "Z") {
		return "UTC"
	}
	return "FLOATING"
}

func validDuration(value string, positive bool) bool {
	re := durationRE
	if positive {
		re = positiveDurationRE
	}
	if !re.MatchString(value) {
		return false
	}
	d, err := (&ical.Prop{Name: ical.PropDuration, Value: value}).Duration()
	return err == nil && (!positive || d > 0)
}

func validRequiredProperties(c *ical.Component, allowMissingDTSTAMP bool) bool {
	switch c.Name {
	case ical.CompEvent, ical.CompToDo, ical.CompJournal, ical.CompFreeBusy:
		stamps := c.Props.Values(ical.PropDateTimeStamp)
		if len(c.Props.Values(ical.PropUID)) != 1 || len(stamps) > 1 || len(stamps) == 0 && !allowMissingDTSTAMP {
			return false
		}
		uid, _ := c.Props.Text(ical.PropUID)
		if strings.TrimSpace(uid) == "" || len(stamps) == 1 && !validUTCDateTime(&stamps[0]) {
			return false
		}
	}
	if c.Name == ical.CompEvent && len(c.Props.Values(ical.PropDateTimeStart)) != 1 {
		return false
	}
	return true
}

func validTemporalProperties(c *ical.Component) bool {
	for _, name := range []string{ical.PropDateTimeStart, ical.PropDateTimeEnd, ical.PropDue, ical.PropDateTimeStamp, ical.PropRecurrenceID} {
		for _, pr := range c.Props[name] {
			if !validDateTime(pr) {
				return false
			}
		}
	}
	start := c.Props.Get(ical.PropDateTimeStart)
	for _, end := range []*ical.Prop{c.Props.Get(ical.PropDateTimeEnd), c.Props.Get(ical.PropDue)} {
		if start == nil || end == nil {
			continue
		}
		startForm, endForm := dateTimeForm(start), dateTimeForm(end)
		if startForm == "DATE" || endForm == "DATE" {
			if startForm != endForm {
				return false
			}
		} else if startForm != "ZONED" && endForm != "ZONED" && startForm != endForm {
			return false
		}
	}
	end := c.Props.Get(ical.PropDateTimeEnd)
	due := c.Props.Get(ical.PropDue)
	duration := c.Props.Get(ical.PropDuration)
	if duration != nil {
		if end != nil || due != nil || len(c.Props.Values(ical.PropDuration)) != 1 || !validDuration(duration.Value, true) {
			return false
		}
		if start != nil && start.ValueType() == ical.ValueDate && strings.Contains(duration.Value, "T") {
			return false
		}
	}
	if start != nil && end != nil {
		s, err1 := start.DateTime(time.UTC)
		e, err2 := end.DateTime(time.UTC)
		if err1 == nil && err2 == nil && !e.After(s) {
			return false
		}
	}
	if start != nil && due != nil {
		s, err1 := start.DateTime(time.UTC)
		e, err2 := due.DateTime(time.UTC)
		if err1 == nil && err2 == nil && !e.After(s) {
			return false
		}
	}
	return true
}

func validRecurrenceRule(c *ical.Component) bool {
	props := c.Props[ical.PropRecurrenceRule]
	if len(props) == 0 {
		return true
	}
	if len(props) != 1 {
		return false
	}
	parts := strings.Split(props[0].Value, ";")
	if len(parts) == 0 || !strings.HasPrefix(strings.ToUpper(parts[0]), "FREQ=") {
		return false
	}
	seen := map[string]bool{}
	allowed := map[string]bool{
		"FREQ": true, "UNTIL": true, "COUNT": true, "INTERVAL": true,
		"BYSECOND": true, "BYMINUTE": true, "BYHOUR": true, "BYDAY": true,
		"BYMONTHDAY": true, "BYYEARDAY": true, "BYWEEKNO": true,
		"BYMONTH": true, "BYSETPOS": true, "WKST": true,
	}
	frequencies := map[string]bool{
		"SECONDLY": true, "MINUTELY": true, "HOURLY": true, "DAILY": true,
		"WEEKLY": true, "MONTHLY": true, "YEARLY": true,
	}
	normalized := make([]string, 0, len(parts))
	var until string
	for _, part := range parts {
		key, value, ok := strings.Cut(part, "=")
		key = strings.ToUpper(key)
		value = strings.ToUpper(value)
		if !ok || value == "" || !allowed[key] || seen[key] {
			return false
		}
		seen[key] = true
		switch key {
		case "FREQ":
			if !frequencies[value] {
				return false
			}
		case "COUNT", "INTERVAL":
			n, err := strconv.Atoi(value)
			if !integerRE.MatchString(value) || err != nil || n <= 0 {
				return false
			}
		case "UNTIL":
			until = value
		}
		normalized = append(normalized, key+"="+value)
	}
	if seen["COUNT"] && seen["UNTIL"] {
		return false
	}
	if until != "" {
		u := &ical.Prop{Name: "UNTIL", Value: until, Params: make(ical.Params)}
		if len(until) == len("20060102") {
			u.SetValueType(ical.ValueDate)
		} else {
			u.SetValueType(ical.ValueDateTime)
		}
		if !validDateTime(*u) {
			return false
		}
		start := c.Props.Get(ical.PropDateTimeStart)
		if start != nil {
			want := dateTimeForm(start)
			if want == "ZONED" {
				want = "UTC"
			}
			if dateTimeForm(u) != want {
				return false
			}
		}
	}
	clone := *c
	clone.Props = make(ical.Props)
	for name, values := range c.Props {
		clone.Props[name] = values
	}
	clone.Props[ical.PropRecurrenceRule] = []ical.Prop{{Name: ical.PropRecurrenceRule, Value: strings.Join(normalized, ";")}}
	_, err := clone.Props.RecurrenceRule()
	return err == nil
}

func fixedOffsetZones(cal *ical.Calendar) map[string]int {
	offsets := map[string]int{}
	for _, zone := range cal.Children {
		if zone.Name != ical.CompTimezone || len(zone.Children) != 1 {
			continue
		}
		observance := zone.Children[0]
		if observance.Name != ical.CompTimezoneStandard && observance.Name != ical.CompTimezoneDaylight || len(observance.Props[ical.PropRecurrenceRule]) != 0 || len(observance.Props[ical.PropRecurrenceDates]) != 0 {
			continue
		}
		tzid, _ := zone.Props.Text(ical.PropTimezoneID)
		from := observance.Props.Get(ical.PropTimezoneOffsetFrom)
		to := observance.Props.Get(ical.PropTimezoneOffsetTo)
		if tzid == "" || from == nil || to == nil || from.Value != to.Value {
			continue
		}
		if offset, ok := parseUTCOffset(to.Value); ok {
			offsets[tzid] = offset
		}
	}
	return offsets
}

func parseUTCOffset(value string) (int, bool) {
	if len(value) != 5 && len(value) != 7 || value[0] != '+' && value[0] != '-' {
		return 0, false
	}
	digits := value[1:]
	for _, r := range digits {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	hours, _ := strconv.Atoi(digits[0:2])
	minutes, _ := strconv.Atoi(digits[2:4])
	seconds := 0
	if len(digits) == 6 {
		seconds, _ = strconv.Atoi(digits[4:6])
	}
	if hours > 23 || minutes > 59 || seconds > 59 {
		return 0, false
	}
	offset := hours*3600 + minutes*60 + seconds
	if value[0] == '-' {
		offset = -offset
	}
	return offset, true
}

func fixedOffsetTime(property *ical.Prop, offset int) (time.Time, bool) {
	if property == nil || property.ValueType() == ical.ValueDate {
		return time.Time{}, false
	}
	value, err := time.ParseInLocation("20060102T150405", property.Value, time.FixedZone("", offset))
	return value.UTC(), err == nil
}

func normalizeFixedOffsetRecurrence(master *ical.Component, rid *ical.Prop, offset int) (*ical.Component, bool) {
	start := master.Props.Get(ical.PropDateTimeStart)
	if start == nil || start.Params.Get(ical.PropTimezoneID) == "" || start.Params.Get(ical.PropTimezoneID) != rid.Params.Get(ical.PropTimezoneID) {
		return nil, false
	}
	for _, property := range master.Props[ical.PropRecurrenceDates] {
		if property.Params.Get(ical.PropTimezoneID) != "" {
			return nil, false
		}
	}
	value, ok := fixedOffsetTime(start, offset)
	if !ok {
		return nil, false
	}
	clone := *master
	clone.Props = make(ical.Props)
	for name, properties := range master.Props {
		clone.Props[name] = append([]ical.Prop(nil), properties...)
	}
	normalized := *start
	normalized.Params = ical.Params{}
	for name, values := range start.Params {
		normalized.Params[name] = append([]string(nil), values...)
	}
	normalized.Params.Del(ical.PropTimezoneID)
	normalized.Value = value.Format("20060102T150405Z")
	clone.Props[ical.PropDateTimeStart] = []ical.Prop{normalized}
	return &clone, true
}

func validRecurrenceIDs(cal *ical.Calendar, main []*ical.Component) bool {
	offsets := fixedOffsetZones(cal)
	for _, c := range main {
		rids := c.Props[ical.PropRecurrenceID]
		if len(rids) == 0 {
			continue
		}
		if len(rids) != 1 || !validDateTime(rids[0]) {
			return false
		}
		rid := &rids[0]
		if related := rid.Params.Get("RANGE"); related != "" && !strings.EqualFold(related, "THISANDFUTURE") {
			return false
		}
		uid, _ := c.Props.Text(ical.PropUID)
		var master *ical.Component
		for _, candidate := range main {
			otherUID, _ := candidate.Props.Text(ical.PropUID)
			if candidate != c && candidate.Name == c.Name && otherUID == uid && candidate.Props.Get(ical.PropRecurrenceID) == nil {
				master = candidate
				break
			}
		}
		if master == nil {
			continue
		}
		start := master.Props.Get(ical.PropDateTimeStart)
		if start == nil || dateTimeForm(start) != dateTimeForm(rid) {
			return false
		}
		clone := *master
		clone.Props = make(ical.Props)
		for name, values := range master.Props {
			if name != ical.PropExceptionDates {
				clone.Props[name] = values
			}
		}
		set, err := clone.RecurrenceSet(time.UTC)
		instance, instanceErr := rid.DateTime(time.UTC)
		if startTZID := start.Params.Get(ical.PropTimezoneID); startTZID != "" && startTZID == rid.Params.Get(ical.PropTimezoneID) {
			if offset, ok := offsets[startTZID]; ok {
				if normalized, ok := normalizeFixedOffsetRecurrence(&clone, rid, offset); ok {
					set, err = normalized.RecurrenceSet(time.UTC)
					fixedInstance, ok := fixedOffsetTime(rid, offset)
					if !ok {
						return false
					}
					instance, instanceErr = fixedInstance, nil
				}
			}
		}
		if err != nil || instanceErr != nil {
			return false
		}
		if set != nil && !set.Before(instance, true).Equal(instance) {
			return false
		}
	}
	return true
}

func validAlarm(alarm, parent *ical.Component) bool {
	if len(alarm.Props.Values(ical.PropAction)) != 1 || len(alarm.Props.Values(ical.PropTrigger)) != 1 {
		return false
	}
	action := strings.ToUpper(alarm.Props.Get(ical.PropAction).Value)
	if action == "" {
		return false
	}
	trigger := alarm.Props.Get(ical.PropTrigger)
	related := strings.ToUpper(trigger.Params.Get("RELATED"))
	if trigger.ValueType() == ical.ValueDateTime {
		if !validUTCDateTime(trigger) || related != "" {
			return false
		}
	} else {
		if !validDuration(trigger.Value, false) || related != "" && related != "START" && related != "END" {
			return false
		}
		if related == "END" {
			if parent.Name == ical.CompEvent && parent.Props.Get(ical.PropDateTimeEnd) == nil && parent.Props.Get(ical.PropDuration) == nil ||
				parent.Name == ical.CompToDo && parent.Props.Get(ical.PropDue) == nil && parent.Props.Get(ical.PropDuration) == nil {
				return false
			}
		} else if parent.Props.Get(ical.PropDateTimeStart) == nil {
			return false
		}
	}
	durations := alarm.Props[ical.PropDuration]
	repeats := alarm.Props[ical.PropRepeat]
	if len(durations) > 1 || len(repeats) > 1 || len(durations) != len(repeats) {
		return false
	}
	if len(durations) == 1 {
		n, err := strconv.Atoi(repeats[0].Value)
		if !validDuration(durations[0].Value, true) || !integerRE.MatchString(repeats[0].Value) || err != nil || n < 0 {
			return false
		}
	}
	count := func(name string) int { return len(alarm.Props.Values(name)) }
	switch action {
	case "DISPLAY":
		return count(ical.PropDescription) == 1 && count(ical.PropSummary) == 0 && count(ical.PropAttendee) == 0 && count(ical.PropAttach) == 0
	case "AUDIO":
		return count(ical.PropAttach) <= 1 && count(ical.PropDescription) == 0 && count(ical.PropSummary) == 0 && count(ical.PropAttendee) == 0
	case "EMAIL":
		return count(ical.PropDescription) == 1 && count(ical.PropSummary) == 1 && count(ical.PropAttendee) >= 1
	case "PROCEDURE":
		return count(ical.PropAttach) == 1 && count(ical.PropDescription) == 0 && count(ical.PropSummary) == 0 && count(ical.PropAttendee) == 0
	}
	return true
}

func validAlarms(main []*ical.Component) bool {
	var nested func([]*ical.Component) bool
	nested = func(comps []*ical.Component) bool {
		for _, c := range comps {
			if c.Name == ical.CompAlarm || !nested(c.Children) {
				return false
			}
		}
		return true
	}
	for _, c := range main {
		if c.Name != ical.CompEvent && c.Name != ical.CompToDo {
			if !nested(c.Children) {
				return false
			}
			continue
		}
		for _, sub := range c.Children {
			if sub.Name == ical.CompAlarm {
				if !validAlarm(sub, c) || !nested(sub.Children) {
					return false
				}
			} else if !nested(sub.Children) {
				return false
			}
		}
	}
	return true
}

func validSingleText(pr *ical.Prop) bool {
	escaped := false
	for i := 0; i < len(pr.Value); i++ {
		if escaped {
			escaped = false
			continue
		}
		if pr.Value[i] == '\\' {
			escaped = true
			continue
		}
		if pr.Value[i] == ',' || pr.Value[i] == ';' {
			return false
		}
	}
	values, err := pr.TextList()
	return err == nil && len(values) == 1
}

func validCalendarValues(c *ical.Component) bool {
	singleText := map[string]bool{
		ical.PropUID: true, ical.PropProductID: true, ical.PropVersion: true,
		ical.PropCalendarScale: true, ical.PropMethod: true, ical.PropSummary: true,
		ical.PropDescription: true, ical.PropLocation: true, ical.PropComment: true,
		ical.PropStatus: true, ical.PropTransparency: true, ical.PropClass: true,
		ical.PropTimezoneName: true, ical.PropTimezoneID: true, ical.PropAction: true,
		ical.PropContact: true,
	}
	for name, props := range c.Props {
		for i := range props {
			pr := &props[i]
			if singleText[name] && !validSingleText(pr) {
				return false
			}
			if pr.ValueType() == ical.ValueBinary || strings.EqualFold(pr.Params.Get("ENCODING"), "BASE64") {
				if _, err := base64.StdEncoding.Strict().DecodeString(pr.Value); err != nil {
					return false
				}
			}
		}
	}
	for _, sub := range c.Children {
		if !validCalendarValues(sub) {
			return false
		}
	}
	return true
}

func validCalendarData(cal *ical.Calendar, main []*ical.Component) bool {
	if !validCalendarValues(cal.Component) {
		return false
	}
	for _, c := range main {
		if strings.HasPrefix(c.Name, "X-") {
			continue
		}
		if !validTemporalProperties(c) || !validRecurrenceRule(c) {
			return false
		}
	}
	return validRecurrenceIDs(cal, main) && validAlarms(main)
}

func splitCardEscaped(value []byte, separator byte) [][]byte {
	var parts [][]byte
	start := 0
	for i := 0; i < len(value); i++ {
		if value[i] == '\\' {
			i++
			continue
		}
		if value[i] == separator {
			parts = append(parts, value[start:i])
			start = i + 1
		}
	}
	return append(parts, value[start:])
}

func validCardText(value []byte, version string, compound bool) bool {
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '\\':
			i++
			if i >= len(value) || !strings.ContainsRune(`\\;,nN`, rune(value[i])) {
				return false
			}
		case ',':
			return false
		case ';':
			if compound || version != "4.0" {
				return false
			}
		default:
			if value[i] < 0x20 && value[i] != '\t' {
				return false
			}
		}
	}
	return true
}

func validCardTypeParameter(value string) bool {
	for _, item := range strings.Split(value, ",") {
		if !cardTokenRE.MatchString(strings.TrimSpace(item)) {
			return false
		}
	}
	return true
}

var grandfatheredLanguageTags = map[string]bool{
	"en-gb-oed": true, "i-ami": true, "i-bnn": true, "i-default": true, "i-enochian": true,
	"i-hak": true, "i-klingon": true, "i-lux": true, "i-mingo": true, "i-navajo": true,
	"i-pwn": true, "i-tao": true, "i-tay": true, "i-tsu": true, "sgn-be-fr": true,
	"sgn-be-nl": true, "sgn-ch-de": true, "art-lojban": true, "cel-gaulish": true,
	"no-bok": true, "no-nyn": true, "zh-guoyu": true, "zh-hakka": true, "zh-min": true,
	"zh-min-nan": true, "zh-xiang": true,
}

func validLanguageTag(value string) bool {
	alpha := func(s string) bool {
		if s == "" {
			return false
		}
		for _, r := range s {
			if r < 'A' || r > 'Z' && r < 'a' || r > 'z' {
				return false
			}
		}
		return true
	}
	alnum := func(s string) bool {
		if s == "" {
			return false
		}
		for _, r := range s {
			if r < '0' || r > '9' && r < 'A' || r > 'Z' && r < 'a' || r > 'z' {
				return false
			}
		}
		return true
	}
	digits := func(s string) bool {
		if s == "" {
			return false
		}
		for _, r := range s {
			if r < '0' || r > '9' {
				return false
			}
		}
		return true
	}
	privateUse := func(parts []string) bool {
		if len(parts) == 0 {
			return false
		}
		for _, part := range parts {
			if len(part) > 8 || !alnum(part) {
				return false
			}
		}
		return true
	}
	lower := strings.ToLower(value)
	if grandfatheredLanguageTags[lower] {
		return true
	}
	parts := strings.Split(lower, "-")
	if parts[0] == "x" {
		return privateUse(parts[1:])
	}
	if len(parts[0]) < 2 || len(parts[0]) > 8 || !alpha(parts[0]) {
		return false
	}
	i := 1
	if len(parts[0]) <= 3 {
		for n := 0; n < 3 && i < len(parts) && len(parts[i]) == 3 && alpha(parts[i]); n++ {
			i++
		}
	}
	if i < len(parts) && len(parts[i]) == 4 && alpha(parts[i]) {
		i++
	}
	if i < len(parts) && (len(parts[i]) == 2 && alpha(parts[i]) || len(parts[i]) == 3 && digits(parts[i])) {
		i++
	}
	for i < len(parts) {
		part := parts[i]
		if len(part) >= 5 && len(part) <= 8 && alnum(part) || len(part) == 4 && part[0] >= '0' && part[0] <= '9' && alnum(part) {
			i++
			continue
		}
		break
	}
	for i < len(parts) && len(parts[i]) == 1 && parts[i] != "x" && alnum(parts[i]) {
		i++
		start := i
		for i < len(parts) && len(parts[i]) >= 2 && len(parts[i]) <= 8 && alnum(parts[i]) {
			i++
		}
		if i == start {
			return false
		}
	}
	if i < len(parts) && parts[i] == "x" {
		return privateUse(parts[i+1:])
	}
	return i == len(parts)
}

func cardParameterValue(line []byte, wanted string) (string, bool) {
	quoted := false
	colon := -1
	for i, b := range line {
		if b == '"' {
			quoted = !quoted
		} else if b == ':' && !quoted {
			colon = i
			break
		}
	}
	if colon < 0 {
		return "", false
	}
	for _, part := range splitCardEscaped(line[:colon], ';') {
		key, value, ok := strings.Cut(string(part), "=")
		if ok && strings.EqualFold(key, wanted) {
			return strings.Trim(strings.TrimSpace(value), `"`), true
		}
	}
	return "", false
}

func cardParameter(line []byte, wanted string) string {
	value, _ := cardParameterValue(line, wanted)
	return value
}

func validCardValues(data []byte, version string) bool {
	if version == "4.0" {
		for _, line := range bytes.Split(data, []byte("\r\n")) {
			if !utf8.Valid(line) {
				return false
			}
		}
	}
	for _, line := range bytes.Split(unfold(data), []byte("\n")) {
		name, value, ok := cardField(line)
		if !ok {
			continue
		}
		if value, present := cardParameterValue(line, "TYPE"); present && !validCardTypeParameter(value) {
			return false
		}
		if language, present := cardParameterValue(line, "LANGUAGE"); present && !validLanguageTag(language) {
			return false
		}
		switch name {
		case "LANG":
			if strings.EqualFold(cardParameter(line, "VALUE"), "language-tag") && !validLanguageTag(string(value)) {
				return false
			}
		case "FN":
			if !validCardText(value, version, false) {
				return false
			}
		case "ORG":
			for _, field := range splitCardEscaped(value, ';') {
				if !validCardText(field, version, true) {
					return false
				}
			}
		case "N", "ADR":
			for _, field := range splitCardEscaped(value, ';') {
				for _, item := range splitCardEscaped(field, ',') {
					if !validCardText(item, version, true) {
						return false
					}
				}
			}
		case "PHOTO", "LOGO", "SOUND", "KEY":
			encoded := string(value)
			if version == "4.0" {
				semi := strings.Index(encoded, ";base64,")
				if semi < 0 {
					continue
				}
				encoded = encoded[semi+len(";base64,"):]
			} else if !strings.EqualFold(cardParameter(line, "ENCODING"), "b") && !strings.EqualFold(cardParameter(line, "ENCODING"), "BASE64") {
				continue
			}
			if _, err := base64.StdEncoding.Strict().DecodeString(encoded); err != nil {
				return false
			}
		}
	}
	return true
}
