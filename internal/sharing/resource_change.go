package sharing

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/Top-Ranger/whitegopher/internal/store"
)

const KindResourceChange = "resource-change"

func (s *Service) NotifyResourceChange(actor store.User, c store.Collection, objectURI, operation string) error {
	if c.Kind != store.KindCalendar || c.Special != "" {
		return nil
	}
	switch operation {
	case "created", "updated", "deleted":
	default:
		return fmt.Errorf("sharing: invalid resource change %q", operation)
	}
	base, err := s.Store.GetCollectionByID(c.ID)
	if err != nil {
		return err
	}
	owner, err := s.Store.UserByID(base.OwnerID)
	if err != nil {
		return err
	}
	recipients := []store.User{owner}
	sharees, err := s.Store.Sharees(c.ID)
	if err != nil {
		return err
	}
	for _, sharee := range sharees {
		if sharee.State != store.ShareAccepted {
			continue
		}
		user, err := s.Store.UserByID(sharee.UserID)
		if err != nil {
			return err
		}
		recipients = append(recipients, user)
	}
	href := s.collHref(owner, base) + objectURI
	for _, recipient := range recipients {
		if recipient.ID == actor.ID {
			continue
		}
		present, enabled, err := s.Store.NotifyChanges(c.ID, recipient.ID)
		if err != nil {
			return err
		}
		if present && !enabled {
			continue
		}
		var b strings.Builder
		b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n<CS:notification" + nsDecl + ">")
		b.WriteString("<CS:dtstamp>" + s.now().UTC().Format("20060102T150405Z") + "</CS:dtstamp>")
		b.WriteString("<CS:resource-change><CS:" + operation + "><D:href>" + esc(href) + "</D:href></CS:" + operation + "></CS:resource-change></CS:notification>")
		random := make([]byte, 8)
		if _, err := rand.Read(random); err != nil {
			return err
		}
		if err := s.put(recipient.ID, "change-"+hex.EncodeToString(random), KindResourceChange+":"+sharedType(base), []byte(b.String())); err != nil {
			return err
		}
	}
	return nil
}
