package icaltime

import (
	"bytes"
	"strings"

	"github.com/emersion/go-ical"
)

func ParseTimezone(data []byte) (*ical.Component, error) {
	data = bytes.TrimSpace(data)
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	parsed, err := ical.NewDecoder(bytes.NewReader(data)).Decode()
	if err != nil {
		return nil, invalidValuef("invalid calendar-timezone: %v", err)
	}
	if version, _ := parsed.Props.Text(ical.PropVersion); version != "2.0" {
		return nil, invalidValuef("calendar-timezone must have VERSION 2.0")
	}
	var zone *ical.Component
	for _, child := range parsed.Children {
		if child.Name != ical.CompTimezone || zone != nil {
			return nil, invalidValuef("calendar-timezone must contain exactly one VTIMEZONE and no other components")
		}
		zone = child
	}
	if zone == nil || len(zone.Props.Values(ical.PropTimezoneID)) != 1 {
		return nil, invalidValuef("calendar-timezone must contain exactly one VTIMEZONE TZID")
	}
	tzid, err := zone.Props.Text(ical.PropTimezoneID)
	if err != nil || strings.TrimSpace(tzid) == "" {
		return nil, invalidValuef("calendar-timezone has an empty TZID")
	}
	return zone, nil
}
