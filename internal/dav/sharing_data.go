package dav

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/Top-Ranger/whitegopher/internal/index"
	"github.com/Top-Ranger/whitegopher/internal/sched"
	"github.com/Top-Ranger/whitegopher/internal/sharing"
	"github.com/Top-Ranger/whitegopher/internal/store"
)

func mergeSharingPrivate(shared, private []byte) ([]byte, error) {
	cal, err := sharing.MergePrivateCalendar(shared, private)
	if err != nil {
		return nil, err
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
