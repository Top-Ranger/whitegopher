package sched

import (
	"github.com/emersion/go-ical"

	"github.com/Top-Ranger/whitegopher/internal/store"
)

func mergeComponentKey(c *ical.Component) string {
	return c.Name + "\x00" + ridKey(c)
}

func cloneProperty(p ical.Prop) ical.Prop {
	out := ical.Prop{Name: p.Name, Value: p.Value, Params: ical.Params{}}
	for key, values := range p.Params {
		out.Params[key] = append([]string(nil), values...)
	}
	return out
}

func (s *Service) mergeAttendees(owner store.User, current, next *ical.Component) {
	currentByAddress := map[string][]ical.Prop{}
	var currentOrder []string
	for _, property := range current.Props.Values(ical.PropAttendee) {
		address := normAddr(property.Value)
		if s.isUser(property.Value, owner) {
			continue
		}
		if _, seen := currentByAddress[address]; !seen {
			currentOrder = append(currentOrder, address)
		}
		currentByAddress[address] = append(currentByAddress[address], property)
	}
	var merged []ical.Prop
	emitted := map[string]bool{}
	for _, property := range next.Props.Values(ical.PropAttendee) {
		address := normAddr(property.Value)
		currentProperties, serverManaged := currentByAddress[address]
		if s.isUser(property.Value, owner) || !serverManaged {
			merged = append(merged, property)
			continue
		}
		if emitted[address] {
			continue
		}
		for _, currentProperty := range currentProperties {
			merged = append(merged, cloneProperty(currentProperty))
		}
		emitted[address] = true
	}
	for _, address := range currentOrder {
		if emitted[address] {
			continue
		}
		for _, property := range currentByAddress[address] {
			merged = append(merged, cloneProperty(property))
		}
	}
	if len(merged) == 0 {
		delete(next.Props, ical.PropAttendee)
		return
	}
	next.Props[ical.PropAttendee] = merged
}

func (s *Service) MergeScheduleTag(owner store.User, currentData, newData []byte) []byte {
	current, err := decode(currentData)
	if err != nil {
		return newData
	}
	next, err := decode(newData)
	if err != nil {
		return newData
	}
	currentByComponent := map[string]*ical.Component{}
	for _, component := range schedulable(current) {
		currentByComponent[mergeComponentKey(component)] = component
	}
	for _, component := range schedulable(next) {
		if currentComponent := currentByComponent[mergeComponentKey(component)]; currentComponent != nil {
			s.mergeAttendees(owner, currentComponent, component)
		}
	}
	return encode(next)
}
