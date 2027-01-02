package sharing

import (
	"errors"
	"fmt"

	"github.com/emersion/go-ical"

	"github.com/Top-Ranger/whitegopher/internal/index"
	"github.com/Top-Ranger/whitegopher/internal/store"
)

func cloneComponent(c *ical.Component) *ical.Component {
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
		out.Children = append(out.Children, cloneComponent(child))
	}
	return out
}

func componentKey(c *ical.Component) string {
	recurrence := ""
	if property := c.Props.Get(ical.PropRecurrenceID); property != nil {
		recurrence = property.Value
	}
	return c.Name + "\x00" + recurrence
}

func stripPrivate(c *ical.Component) {
	c.Props.Del(ical.PropTransparency)
	children := c.Children[:0]
	for _, child := range c.Children {
		if child.Name != ical.CompAlarm {
			children = append(children, child)
		}
	}
	c.Children = children
}

func copyPrivate(dst, src *ical.Component) {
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
			dst.Children = append(dst.Children, cloneComponent(child))
		}
	}
}

func MergePrivateCalendar(shared, private []byte) (*ical.Calendar, error) {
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
			previous[componentKey(component)] = component
		}
	}
	for _, component := range cal.Children {
		if old := previous[componentKey(component)]; old != nil {
			copyPrivate(component, old)
		} else {
			stripPrivate(component)
		}
	}
	return cal, nil
}

func StripPrivateCalendar(data []byte) (*ical.Calendar, error) {
	return MergePrivateCalendar(data, nil)
}

func CalendarForUser(st *store.Store, u store.User, c store.Collection, o store.Object) (*ical.Calendar, error) {
	if o.Data == nil {
		full, err := st.GetObject(c.ID, o.URI)
		if err != nil {
			return nil, err
		}
		o = full
	}
	if c.Access == "" || c.Kind != store.KindCalendar || c.Special != "" {
		return index.Parse(o.Data)
	}
	variant, err := st.GetUserObject(c.ID, o.URI, u.ID)
	if err == nil {
		return index.Parse(variant.Data)
	}
	if !errors.Is(err, store.ErrNotFound) {
		return nil, fmt.Errorf("get per-user object: %w", err)
	}
	cal, err := StripPrivateCalendar(o.Data)
	if err != nil {
		return nil, fmt.Errorf("project per-user object: %w", err)
	}
	return cal, nil
}
