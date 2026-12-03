// Package exporter writes a user's data as a ZIP archive in the documented
// data format (see docs/data-format.md), for GDPR export requests. The ZIP
// contains the same tree `whitegopher import` reads, plus an export.json
// with the account's settings, shares, app passwords and public links.
// Secrets are never written; they appear as "[blinded]".
package exporter

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"time"

	"github.com/Top-Ranger/whitegopher/internal/store"
)

const (
	// ManifestFormat and ManifestVersion identify whitegopher-import.json.
	ManifestFormat  = "whitegopher-import"
	ManifestVersion = 1
	// MetaFormat and MetaVersion identify export.json.
	MetaFormat  = "whitegopher-export"
	MetaVersion = 1
	// Generator is written into the manifest.
	Generator = "whitegopher export"
	// Blinded replaces every secret value in export.json.
	Blinded = "[blinded]"
)

// Result summarises an export run.
type Result struct {
	Calendars, AddressBooks, Objects int
}

type manifest struct {
	Format    string `json:"format"`
	Version   int    `json:"version"`
	Generator string `json:"generator"`
}

type userFile struct {
	DisplayName string `json:"display_name"`
	Email       string `json:"email"`
}

type collectionFile struct {
	DisplayName string            `json:"display_name"`
	Description string            `json:"description"`
	Color       string            `json:"color"`
	SortOrder   int               `json:"sort_order"`
	Components  string            `json:"components"`
	Timezone    string            `json:"timezone"`
	Transparent bool              `json:"transparent"`
	ETags       map[string]string `json:"etags"`
}

type metaUser struct {
	Username        string `json:"username"`
	DisplayName     string `json:"display_name"`
	Email           string `json:"email"`
	IsAdmin         bool   `json:"is_admin"`
	DefaultCalendar string `json:"default_calendar"`
	QuotaBytes      *int64 `json:"quota_bytes"`
	HideFreeBusy    bool   `json:"hide_freebusy"`
	NotifyInvites   bool   `json:"notify_invites"`
	HideAttendees   *bool  `json:"hide_attendees"`
	TOTPEnabled     bool   `json:"totp_enabled"`
	PasswordHash    string `json:"password_hash"`
	DigestHA1       string `json:"digest_ha1"`
	TOTPSecret      string `json:"totp_secret"`
}

type metaShareGranted struct {
	Kind   string `json:"kind"`
	Slug   string `json:"slug"`
	Sharee string `json:"sharee"`
	Access string `json:"access"`
	State  string `json:"state"`
}

type metaShareReceived struct {
	Kind        string `json:"kind"`
	Owner       string `json:"owner"`
	Slug        string `json:"slug"`
	Access      string `json:"access"`
	DisplayName string `json:"display_name"`
	Color       string `json:"color"`
	SortOrder   int    `json:"sort_order"`
	Transparent bool   `json:"transparent"`
	State       string `json:"state"`
}

type metaAppPassword struct {
	Name       string  `json:"name"`
	CreatedAt  string  `json:"created_at"`
	LastUsedAt *string `json:"last_used_at"`
	TokenHash  string  `json:"token_hash"`
}

type metaPublicLink struct {
	Kind      string `json:"kind"`
	Slug      string `json:"slug"`
	CreatedAt string `json:"created_at"`
	Token     string `json:"token"`
}

type metaFile struct {
	Format         string              `json:"format"`
	Version        int                 `json:"version"`
	ExportedAt     string              `json:"exported_at"`
	User           metaUser            `json:"user"`
	SharesGranted  []metaShareGranted  `json:"shares_granted"`
	SharesReceived []metaShareReceived `json:"shares_received"`
	AppPasswords   []metaAppPassword   `json:"app_passwords"`
	PublicLinks    []metaPublicLink    `json:"public_links"`
	Blinded        []string            `json:"blinded"`
}

// Export writes the data of userID to w as a ZIP archive in the documented
// data format. Only data owned by the user is included; objects in other
// users' calendars where the user merely appears (e.g. as an attendee) are
// not part of the export.
func Export(st *store.Store, userID int64, w io.Writer) (Result, error) {
	var res Result
	u, err := st.UserByID(userID)
	if err != nil {
		return res, err
	}
	e := &exporter{st: st, u: u, zw: zip.NewWriter(w), res: &res}
	if err := e.run(); err != nil {
		e.zw.Close()
		return res, err
	}
	if err := e.zw.Close(); err != nil {
		return res, err
	}
	return res, nil
}

type exporter struct {
	st  *store.Store
	u   store.User
	zw  *zip.Writer
	res *Result
}

func (e *exporter) run() error {
	if err := e.writeJSON("whitegopher-import.json", manifest{Format: ManifestFormat, Version: ManifestVersion, Generator: Generator}); err != nil {
		return err
	}
	base := "users/" + url.PathEscape(e.u.Username) + "/"
	if err := e.writeJSON(base+"user.json", userFile{DisplayName: e.u.DisplayName, Email: e.u.Email}); err != nil {
		return err
	}
	if err := e.writeCollections(base, store.KindCalendar, &e.res.Calendars); err != nil {
		return err
	}
	if err := e.writeCollections(base, store.KindAddressBook, &e.res.AddressBooks); err != nil {
		return err
	}
	return e.writeMeta(base)
}

func (e *exporter) writeCollections(base, kind string, count *int) error {
	colls, err := e.st.ListCollections(e.u.ID, kind)
	if err != nil {
		return err
	}
	dir := "calendars"
	if kind == store.KindAddressBook {
		dir = "addressbooks"
	}
	for _, c := range colls {
		cdir := base + dir + "/" + url.PathEscape(c.Slug) + "/"
		objects, err := e.st.ListObjects(c.ID)
		if err != nil {
			return err
		}
		etags := make(map[string]string, len(objects))
		for _, o := range objects {
			etags[o.URI] = o.ETag
			full, err := e.st.GetObject(c.ID, o.URI)
			if err != nil {
				return err
			}
			if err := e.writeFile(cdir+"objects/"+url.PathEscape(o.URI), full.Data); err != nil {
				return err
			}
			e.res.Objects++
		}
		cf := collectionFile{
			DisplayName: c.DisplayName, Description: c.Description, Color: c.Color,
			SortOrder: c.SortOrder, Components: c.Components, Timezone: c.Timezone,
			Transparent: c.Transparent, ETags: etags,
		}
		if err := e.writeJSON(cdir+"collection.json", cf); err != nil {
			return err
		}
		*count++
	}
	return nil
}

func (e *exporter) writeMeta(base string) error {
	m := metaFile{
		Format:     MetaFormat,
		Version:    MetaVersion,
		ExportedAt: time.Now().UTC().Format(time.RFC3339),
		User: metaUser{
			Username: e.u.Username, DisplayName: e.u.DisplayName, Email: e.u.Email,
			IsAdmin: e.u.IsAdmin, DefaultCalendar: e.u.DefaultCalendar, QuotaBytes: e.u.QuotaBytes,
			HideFreeBusy: e.u.HideFreeBusy, NotifyInvites: e.u.NotifyInvites, HideAttendees: e.u.HideAttendees,
			TOTPEnabled:  e.u.TOTPEnabled,
			PasswordHash: Blinded, DigestHA1: Blinded, TOTPSecret: Blinded,
		},
		Blinded: []string{"password_hash", "digest_ha1", "totp_secret", "recovery_code_hashes", "session_tokens", "app_password_token_hashes", "public_link_tokens"},
	}
	for _, kind := range []string{store.KindCalendar, store.KindAddressBook} {
		colls, err := e.st.ListCollections(e.u.ID, kind)
		if err != nil {
			return err
		}
		for _, c := range colls {
			sharees, err := e.st.Sharees(c.ID)
			if err != nil {
				return err
			}
			for _, sh := range sharees {
				m.SharesGranted = append(m.SharesGranted, metaShareGranted{
					Kind: kind, Slug: c.Slug, Sharee: sh.Username, Access: sh.Access, State: sh.State,
				})
			}
		}
	}
	received, err := e.st.ListReceivedShares(e.u.ID)
	if err != nil {
		return err
	}
	for _, sh := range received {
		m.SharesReceived = append(m.SharesReceived, metaShareReceived{
			Kind: sh.Kind, Owner: sh.OwnerName, Slug: sh.Slug, Access: sh.Access,
			DisplayName: sh.DisplayName, Color: sh.Color, SortOrder: sh.SortOrder,
			Transparent: sh.Transparent, State: sh.State,
		})
	}
	apps, err := e.st.ListAppPasswords(e.u.ID)
	if err != nil {
		return err
	}
	for _, a := range apps {
		ap := metaAppPassword{Name: a.Name, CreatedAt: a.CreatedAt.UTC().Format(time.RFC3339), TokenHash: Blinded}
		if a.LastUsedAt != nil {
			s := a.LastUsedAt.UTC().Format(time.RFC3339)
			ap.LastUsedAt = &s
		}
		m.AppPasswords = append(m.AppPasswords, ap)
	}
	links, err := e.st.ListPublicLinks(e.u.ID)
	if err != nil {
		return err
	}
	for _, p := range links {
		m.PublicLinks = append(m.PublicLinks, metaPublicLink{
			Kind: p.Kind, Slug: p.Slug, CreatedAt: p.CreatedAt.UTC().Format(time.RFC3339), Token: Blinded,
		})
	}
	return e.writeJSON(base+"export.json", m)
}

func (e *exporter) writeJSON(name string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("export: %s: %w", name, err)
	}
	return e.writeFile(name, append(b, '\n'))
}

func (e *exporter) writeFile(name string, b []byte) error {
	f, err := e.zw.Create(name)
	if err != nil {
		return fmt.Errorf("export: %s: %w", name, err)
	}
	if _, err := f.Write(b); err != nil {
		return fmt.Errorf("export: %s: %w", name, err)
	}
	return nil
}
