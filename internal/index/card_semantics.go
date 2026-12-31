package index

import (
	"bytes"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type cardSemanticProperty struct {
	name  string
	value string
	line  []byte
}

var cardV3FractionRE = regexp.MustCompile(`^(.*T[0-9]{2}:?[0-9]{2}:?[0-9]{2})[.,]([0-9]+)(.*)$`)
var cardIntegerRE = regexp.MustCompile(`^[+-]?[0-9]+$`)
var cardFloatRE = regexp.MustCompile(`^[+-]?[0-9]+(\.[0-9]+)?$`)

func cardSemanticProperties(data []byte) []cardSemanticProperty {
	var properties []cardSemanticProperty
	for _, line := range bytes.Split(unfold(data), []byte("\n")) {
		name, value, ok := cardField(line)
		if ok {
			properties = append(properties, cardSemanticProperty{name: name, value: string(value), line: line})
		}
	}
	return properties
}

func cardDigits(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func cardRange(value string, minimum, maximum int) bool {
	if !cardDigits(value) {
		return false
	}
	number, err := strconv.Atoi(value)
	return err == nil && number >= minimum && number <= maximum
}

func validCardURI(value string) bool {
	parsed, err := url.Parse(value)
	return err == nil && parsed.Scheme != ""
}

func validCardV4Offset(value string) bool {
	if value == "" || value == "Z" {
		return true
	}
	if len(value) != 3 && len(value) != 5 || value[0] != '+' && value[0] != '-' {
		return false
	}
	if !cardRange(value[1:3], 0, 23) {
		return false
	}
	return len(value) == 3 || cardRange(value[3:5], 0, 59)
}

func validCardV3Offset(value string) bool {
	if len(value) != 6 || value[0] != '+' && value[0] != '-' || value[3] != ':' {
		return false
	}
	return cardRange(value[1:3], 0, 23) && cardRange(value[4:6], 0, 59)
}

func splitCardV4Zone(value string) (string, string, bool) {
	if strings.HasSuffix(value, "Z") {
		return value[:len(value)-1], "Z", true
	}
	minimum := 2
	if designator := strings.Index(value, "T"); designator >= 0 {
		minimum = designator + 1
	}
	if sign := strings.LastIndexAny(value, "+-"); sign >= minimum {
		zone := value[sign:]
		if !validCardV4Offset(zone) {
			return "", "", false
		}
		return value[:sign], zone, true
	}
	return value, "", true
}

func validCardMonthDay(month, day string) bool {
	if !cardRange(month, 1, 12) || !cardRange(day, 1, 31) {
		return false
	}
	monthNumber, _ := strconv.Atoi(month)
	dayNumber, _ := strconv.Atoi(day)
	switch monthNumber {
	case 4, 6, 9, 11:
		return dayNumber <= 30
	case 2:
		return dayNumber <= 29
	}
	return true
}

func validCardV4Date(value string, noReduced bool) bool {
	if len(value) == 8 && cardDigits(value) {
		_, err := time.Parse("20060102", value)
		return err == nil
	}
	if noReduced {
		if len(value) == 6 && strings.HasPrefix(value, "--") {
			return validCardMonthDay(value[2:4], value[4:6])
		}
		return len(value) == 5 && strings.HasPrefix(value, "---") && cardRange(value[3:5], 1, 31)
	}
	if len(value) == 7 && value[4] == '-' {
		return cardDigits(value[:4]) && cardRange(value[5:7], 1, 12)
	}
	if len(value) == 4 {
		return cardDigits(value)
	}
	if len(value) == 6 && strings.HasPrefix(value, "--") {
		return validCardMonthDay(value[2:4], value[4:6])
	}
	return len(value) == 5 && strings.HasPrefix(value, "---") && cardRange(value[3:5], 1, 31)
}

func validCardV4Time(value string, complete, allowTruncated bool) bool {
	encoded, _, ok := splitCardV4Zone(value)
	if !ok {
		return false
	}
	var fields [][2]int
	var limits [][2]int
	switch {
	case len(encoded) == 6 && cardDigits(encoded):
		fields = [][2]int{{0, 2}, {2, 4}, {4, 6}}
		limits = [][2]int{{0, 23}, {0, 59}, {0, 60}}
	case !complete && len(encoded) == 4 && cardDigits(encoded):
		fields = [][2]int{{0, 2}, {2, 4}}
		limits = [][2]int{{0, 23}, {0, 59}}
	case !complete && len(encoded) == 2 && cardDigits(encoded):
		fields = [][2]int{{0, 2}}
		limits = [][2]int{{0, 23}}
	case !complete && allowTruncated && len(encoded) == 3 && encoded[0] == '-' && cardDigits(encoded[1:]):
		fields = [][2]int{{1, 3}}
		limits = [][2]int{{0, 59}}
	case !complete && allowTruncated && len(encoded) == 5 && encoded[0] == '-' && encoded[1] != '-' && cardDigits(encoded[1:]):
		fields = [][2]int{{1, 3}, {3, 5}}
		limits = [][2]int{{0, 59}, {0, 60}}
	case !complete && allowTruncated && len(encoded) == 4 && strings.HasPrefix(encoded, "--") && cardDigits(encoded[2:]):
		fields = [][2]int{{2, 4}}
		limits = [][2]int{{0, 60}}
	default:
		return false
	}
	for i, field := range fields {
		if !cardRange(encoded[field[0]:field[1]], limits[i][0], limits[i][1]) {
			return false
		}
	}
	return true
}

func validCardV4DateTime(value string, timestamp bool) bool {
	encoded, _, ok := splitCardV4Zone(value)
	if !ok || strings.Count(encoded, "T") != 1 {
		return false
	}
	date, clock, _ := strings.Cut(encoded, "T")
	if timestamp && len(date) != 8 {
		return false
	}
	return validCardV4Date(date, true) && validCardV4Time(clock, timestamp, false)
}

func validCardV4Temporal(value, expected string) bool {
	switch expected {
	case "date":
		return validCardV4Date(value, false)
	case "time":
		return validCardV4Time(value, false, true)
	case "date-time":
		return validCardV4DateTime(value, false)
	case "timestamp":
		return validCardV4DateTime(value, true)
	case "date-and-or-time":
		if strings.HasPrefix(value, "T") {
			return validCardV4Time(value[1:], false, true)
		}
		if strings.Contains(value, "T") {
			return validCardV4DateTime(value, false)
		}
		return validCardV4Date(value, false)
	}
	return false
}

func validCardV3Temporal(value, expected string) bool {
	if strings.ContainsAny(value, ",.") {
		match := cardV3FractionRE.FindStringSubmatch(value)
		if match == nil {
			return false
		}
		value = match[1] + match[3]
	}
	layouts := []string{"2006-01-02", "20060102"}
	if expected == "date-time" {
		layouts = []string{"2006-01-02T15:04:05Z07:00", "20060102T150405Z0700", "20060102T150405Z07", "2006-01-02T15:04:05", "20060102T150405"}
	} else if expected != "date" {
		return false
	}
	for _, layout := range layouts {
		if _, err := time.Parse(layout, value); err == nil {
			return true
		}
	}
	return false
}

func validCardTemporal(value, version, expected string) bool {
	if version == "3.0" {
		return validCardV3Temporal(value, expected)
	}
	return validCardV4Temporal(value, expected)
}

func validCardGenericValue(value, version, valueType string) bool {
	switch valueType {
	case "":
		return true
	case "text":
		return validCardText([]byte(value), version, false)
	case "boolean":
		return strings.EqualFold(value, "true") || strings.EqualFold(value, "false")
	case "integer":
		if !cardIntegerRE.MatchString(value) {
			return false
		}
		_, err := strconv.ParseInt(value, 10, 64)
		return err == nil
	case "float":
		if !cardFloatRE.MatchString(value) {
			return false
		}
		_, err := strconv.ParseFloat(value, 64)
		return err == nil
	case "uri":
		return validCardURI(value)
	case "language-tag":
		return validLanguageTag(value)
	case "utc-offset":
		if version == "3.0" {
			return validCardV3Offset(value)
		}
		return validCardV4Offset(value) && value != "" && value != "Z"
	case "date", "time", "date-time", "date-and-or-time", "timestamp":
		return validCardTemporal(value, version, valueType)
	default:
		return true
	}
}

func validCardPropertyValue(property cardSemanticProperty, version string) bool {
	valueType := strings.ToLower(cardParameter(property.line, "VALUE"))
	value := property.value
	switch property.name {
	case "BDAY", "ANNIVERSARY":
		if version == "3.0" {
			expected := "date"
			if valueType == "date-time" {
				expected = "date-time"
			} else if valueType != "" && valueType != "date" {
				return false
			}
			return validCardV3Temporal(value, expected)
		}
		if valueType == "text" {
			return validCardText([]byte(value), version, false)
		}
		if valueType != "" && valueType != "date-and-or-time" {
			return false
		}
		return validCardV4Temporal(value, "date-and-or-time")
	case "REV":
		if version == "3.0" {
			expected := "date-time"
			if valueType == "date" {
				expected = "date"
			} else if valueType != "" && valueType != "date-time" {
				return false
			}
			return validCardV3Temporal(value, expected)
		}
		if valueType != "" && valueType != "timestamp" {
			return false
		}
		return validCardV4Temporal(value, "timestamp")
	case "TZ":
		if version == "3.0" {
			if valueType == "text" {
				return validCardText([]byte(value), version, false)
			}
			if valueType != "" && valueType != "utc-offset" {
				return false
			}
			return validCardV3Offset(value)
		}
		switch valueType {
		case "", "text":
			return validCardText([]byte(value), version, false)
		case "uri":
			return validCardURI(value)
		case "utc-offset":
			return validCardV4Offset(value) && value != "" && value != "Z"
		default:
			return false
		}
	case "LANG":
		if version == "4.0" {
			return (valueType == "" || valueType == "language-tag") && validLanguageTag(value)
		}
	case "KIND", "CLASS":
		return (valueType == "" || valueType == "text") && cardTokenRE.MatchString(value)
	case "GENDER":
		if version == "4.0" {
			if valueType != "" && valueType != "text" {
				return false
			}
			fields := splitCardEscaped([]byte(value), ';')
			if len(fields) > 2 {
				return false
			}
			sex := strings.ToUpper(string(fields[0]))
			if sex != "" && sex != "M" && sex != "F" && sex != "O" && sex != "N" && sex != "U" {
				return false
			}
			return len(fields) == 1 || validCardText(fields[1], version, true)
		}
	case "CLIENTPIDMAP":
		return version != "4.0" || valueType == "" || valueType == "text"
	case "UID":
		if valueType == "text" {
			return validCardText([]byte(value), version, false)
		}
		if valueType == "uri" {
			return validCardURI(value)
		}
		if valueType != "" {
			return false
		}
	}
	return validCardGenericValue(value, version, valueType)
}

func validCardSemantics(data []byte, version string) bool {
	if version != "3.0" && version != "4.0" {
		return true
	}
	properties := cardSemanticProperties(data)
	if version == "4.0" && (len(properties) < 2 || properties[0].name != "BEGIN" || properties[1].name != "VERSION" || properties[1].value != "4.0") {
		return false
	}
	clientPIDMaps := map[string]bool{}
	for _, property := range properties {
		if property.name != "CLIENTPIDMAP" {
			continue
		}
		source, uri, found := strings.Cut(property.value, ";")
		if !cardDigits(source) || source == "0" || !found || !validCardURI(uri) {
			return false
		}
		if number, err := strconv.Atoi(source); err != nil || number <= 0 {
			return false
		}
		clientPIDMaps[source] = true
	}
	logicalCounts := map[string]int{}
	logicalSeen := map[string]bool{}
	versionCount := 0
	single := map[string]bool{"UID": true, "N": true, "BDAY": true, "ANNIVERSARY": true, "GENDER": true, "REV": true, "KIND": true}
	for index, property := range properties {
		if property.name == "VERSION" {
			versionCount++
		}
		if version == "4.0" && single[property.name] {
			key := property.name + "\x00" + strconv.Itoa(index)
			if altid, present := cardParameterValue(property.line, "ALTID"); present {
				key = property.name + "\x00" + altid
			}
			if !logicalSeen[key] {
				logicalCounts[property.name]++
				logicalSeen[key] = true
			}
		}
		if version == "4.0" {
			if pref, present := cardParameterValue(property.line, "PREF"); present {
				number, err := strconv.Atoi(pref)
				if property.name == "N" || !cardDigits(pref) || err != nil || number < 1 || number > 100 {
					return false
				}
			}
			if pid, present := cardParameterValue(property.line, "PID"); present {
				if property.name == "N" || property.name == "CLIENTPIDMAP" {
					return false
				}
				for _, item := range strings.Split(pid, ",") {
					fields := strings.Split(item, ".")
					if len(fields) > 2 || !cardDigits(fields[0]) || fields[0] == "0" {
						return false
					}
					if len(fields) == 2 && (!cardDigits(fields[1]) || fields[1] == "0" || !clientPIDMaps[fields[1]]) {
						return false
					}
				}
			}
			if sortAs, present := cardParameterValue(property.line, "SORT-AS"); present && (property.name == "N" || property.name == "ORG") {
				if len(splitCardEscaped([]byte(sortAs), ',')) > cardComponents([]byte(property.value)) {
					return false
				}
			}
		}
		if !validCardPropertyValue(property, version) {
			return false
		}
	}
	if version == "4.0" {
		if versionCount != 1 {
			return false
		}
		for name := range single {
			if logicalCounts[name] > 1 {
				return false
			}
		}
	}
	return true
}
