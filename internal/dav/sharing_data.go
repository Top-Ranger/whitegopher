package dav

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/emersion/go-ical"

	"github.com/Top-Ranger/whitegopher/internal/index"
	"github.com/Top-Ranger/whitegopher/internal/sched"
	"github.com/Top-Ranger/whitegopher/internal/store"
)

func cloneSharingComponent(c *ical.Component) *ical.Component {
	out := ical.NewComponent(c.Name)
	for name, properties := range c.Props {
		for _, property := range properties {
			clone := ical.Prop{Name: property.Name, Value: property.Value, Params: ical.Params{}}
			for key, values := range property.Params {
				clone.Params[key] = append([]string(nil), values...)
			}
			out.Props[name] = append(out.Props[name], clone)
		}
	}
	for _, child := range c.Children {
		out.Children = append(out.Children, cloneSharingComponent(child))
	}
	return out
}

func sharingComponentKey(c *ical.Component) string {
	recurrence := ""
	if property := c.Props.Get(ical.PropRecurrenceID); property != nil {
		recurrence = property.Value
	}
	return c.Name + "\x00" + recurrence
}

func stripSharingPrivate(c *ical.Component) {
	c.Props.Del(ical.PropTransparency)
	children := c.Children[:0]
	for _, child := range c.Children {
		if child.Name != ical.CompAlarm {
			children = append(children, child)
		}
	}
	c.Children = children
}

func copySharingPrivate(dst, src *ical.Component) {
	dst.Props.Del(ical.PropTransparency)
	if property := src.Props.Get(ical.PropTransparency); property != nil {
		dst.Props.Set(property)
	}
	children := dst.Children[:0]
	for _, child := range dst.Children {
		if child.Name != ical.CompAlarm {
			children = append(children, child)
		}
	}
	dst.Children = children
	for _, child := range src.Children {
		if child.Name == ical.CompAlarm {
			dst.Children = append(dst.Children, cloneSharingComponent(child))
		}
	}
}

func mergeSharingPrivate(shared, private []byte) ([]byte, error) {
	cal, err := index.Parse(shared)
	if err != nil {
		return nil, err
	}
	previous := map[string]*ical.Component{}
	if len(private) != 0 {
		old, err := index.Parse(private)
		if err != nil {
			return nil, err
		}
		for _, component := range old.Children {
			previous[sharingComponentKey(component)] = component
		}
	}
	for _, component := range cal.Children {
		if old := previous[sharingComponentKey(component)]; old != nil {
			copySharingPrivate(component, old)
		} else {
			stripSharingPrivate(component)
		}
	}
	return sched.Encode(cal), nil
}

func stripSharingPrivateData(data []byte) ([]byte, error) {
	return mergeSharingPrivate(data, nil)
}

func sharedCalendarDataEqual(a, b []byte) bool {
	if len(a) == 0 || len(b) == 0 {
		return len(a) == len(b)
	}
	left, err := stripSharingPrivateData(a)
	if err != nil {
		return false
	}
	right, err := stripSharingPrivateData(b)
	if err != nil {
		return false
	}
	return bytes.Equal(left, right)
}

func (s *Server) objectForUser(u store.User, c store.Collection, o store.Object) (store.Object, error) {
	if c.Access == "" || c.Kind != store.KindCalendar || c.Special != "" {
		return o, nil
	}
	if o.Data == nil {
		full, err := s.Store.GetObject(c.ID, o.URI)
		if err != nil {
			return o, err
		}
		o = full
	}
	variant, err := s.Store.GetUserObject(c.ID, o.URI, u.ID)
	if err == nil {
		o.ETag = variant.ETag
		o.Data = variant.Data
		o.Size = int64(len(variant.Data))
		return o, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return o, fmt.Errorf("get per-user object: %w", err)
	}
	data, err := stripSharingPrivateData(o.Data)
	if err != nil {
		return o, fmt.Errorf("project per-user object: %w", err)
	}
	o.ETag = index.ETag(data)
	o.Data = data
	o.Size = int64(len(data))
	return o, nil
}

func (s *Server) storeSharingVariants(u store.User, c store.Collection, uri string, base, variant []byte, variants []store.UserObject) error {
	for _, old := range variants {
		if c.Access != "" && old.UserID == u.ID {
			continue
		}
		data, err := mergeSharingPrivate(base, old.Data)
		if err != nil {
			return err
		}
		if err := s.Store.PutUserObject(c.ID, uri, old.UserID, index.ETag(data), data); err != nil {
			return err
		}
	}
	if c.Access != "" {
		return s.Store.PutUserObject(c.ID, uri, u.ID, index.ETag(variant), variant)
	}
	return nil
}
