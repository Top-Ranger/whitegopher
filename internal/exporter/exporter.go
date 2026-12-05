// Package exporter writes user data as a ZIP archive in the documented
// data format (see docs/data-format.md). The ZIP contains the same tree
// `whitegopher import` reads, plus an export.json per user with the
// account's settings, shares, app passwords and public links.
//
// By default secrets are never written; they appear as "[blinded]" (GDPR
// export, also used by the admin UI). Only the CLI export with its explicit
// -with-secrets switch writes the real secrets, so an admin can move accounts
// between servers; the importer restores them from export.json.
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
	// Blinded replaces every secret value in export.json unless Options.WithSecrets is set.
	Blinded = "[blinded]"
)

// Options controls an export.
type Options struct {
	// WithSecrets writes the real credentials and tokens into export.json.
	// CLI-only (-with-secrets), for transfers between servers; the admin UI
	// export never sets it.
	WithSecrets bool
}

// Result summarises an export run.
type Result struct {
	Users, Calendars, AddressBooks, Objects int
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
	TOTPLastStep    int64  `json:"totp_last_step"`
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

type metaSession struct {
	TokenHash string `json:"token_hash"`
	CSRF      string `json:"csrf"`
	ExpiresAt string `json:"expires_at"`
}

type metaFile struct {
	Format             string              `json:"format"`
	Version            int                 `json:"version"`
	ExportedAt         string              `json:"exported_at"`
	User               metaUser            `json:"user"`
	SharesGranted      []metaShareGranted  `json:"shares_granted"`
	SharesReceived     []metaShareReceived `json:"shares_received"`
	AppPasswords       []metaAppPassword   `json:"app_passwords"`
	PublicLinks        []metaPublicLink    `json:"public_links"`
	RecoveryCodeHashes []string            `json:"recovery_code_hashes"`
	Sessions           []metaSession       `json:"sessions"`
	Blinded            []string            `json:"blinded"`
}

// Export writes the data of userID to w as a ZIP archive in the documented
// data format. Only data owned by the user is included; objects in other
// users' calendars where the user merely appears (e.g. as an attendee) are
// not part of the export.
func Export(st *store.Store, userID int64, w io.Writer, opt Options) (Result, error) {
	return ExportUsers(st, []int64{userID}, w, opt)
}

// ExportUsers writes the data of several users into one ZIP archive, one
// users/<name>/ tree each, so an admin can move whole accounts to another
// server with a single import run.
func ExportUsers(st *store.Store, userIDs []int64, w io.Writer, opt Options) (Result, error) {
	var res Result
	e := &exporter{st: st, zw: zip.NewWriter(w), opt: opt, res: &res}
	if err := e.writeJSON("whitegopher-import.json", manifest{Format: ManifestFormat, Version: ManifestVersion, Generator: Generator}); err != nil {
		e.zw.Close()
		return res, err
	}
	for _, id := range userIDs {
		u, err := st.UserByID(id)
		if err != nil {
			e.zw.Close()
			return res, err
		}
		if err := e.exportUser(u); err != nil {
			e.zw.Close()
			return res, err
		}
		res.Users++
	}
	if err := e.zw.Close(); err != nil {
		return res, err
	}
	return res, nil
}

type exporter struct {
	st  *store.Store
	zw  *zip.Writer
	opt Options
	res *Result
}

func (e *exporter) exportUser(u store.User) error {
	base := "users/" + url.PathEscape(u.Username) + "/"
	if err := e.writeJSON(base+"user.json", userFile{DisplayName: u.DisplayName, Email: u.Email}); err != nil {
		return err
	}
	if err := e.writeCollections(u, base, store.KindCalendar, &e.res.Calendars); err != nil {
		return err
	}
	if err := e.writeCollections(u, base, store.KindAddressBook, &e.res.AddressBooks); err != nil {
		return err
	}
	return e.writeMeta(u, base)
}

func (e *exporter) writeCollections(u store.User, base, kind string, count *int) error {
	colls, err := e.st.ListCollections(u.ID, kind)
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

func (e *exporter) writeMeta(u store.User, base string) error {
	m := metaFile{
		Format:     MetaFormat,
		Version:    MetaVersion,
		ExportedAt: time.Now().UTC().Format(time.RFC3339),
		User: metaUser{
			Username: u.Username, DisplayName: u.DisplayName, Email: u.Email,
			IsAdmin: u.IsAdmin, DefaultCalendar: u.DefaultCalendar, QuotaBytes: u.QuotaBytes,
			HideFreeBusy: u.HideFreeBusy, NotifyInvites: u.NotifyInvites, HideAttendees: u.HideAttendees,
			TOTPEnabled: u.TOTPEnabled, TOTPLastStep: u.TOTPLastStep,
			PasswordHash: Blinded, DigestHA1: Blinded, TOTPSecret: Blinded,
		},
		Blinded: []string{"password_hash", "digest_ha1", "totp_secret", "recovery_code_hashes", "session_tokens", "app_password_token_hashes", "public_link_tokens"},
	}
	if e.opt.WithSecrets {
		m.User.PasswordHash = u.PasswordHash
		m.User.DigestHA1 = u.DigestHA1
		m.User.TOTPSecret = u.TOTPSecret
		m.Blinded = []string{}
		hashes, err := e.st.ListRecoveryCodeHashes(u.ID)
		if err != nil {
			return err
		}
		m.RecoveryCodeHashes = hashes
		sessions, err := e.st.ListSessions(u.ID)
		if err != nil {
			return err
		}
		for _, sess := range sessions {
			m.Sessions = append(m.Sessions, metaSession{
				TokenHash: sess.TokenHash, CSRF: sess.CSRF,
				ExpiresAt: sess.ExpiresAt.UTC().Format(time.RFC3339),
			})
		}
	}
	for _, kind := range []string{store.KindCalendar, store.KindAddressBook} {
		colls, err := e.st.ListCollections(u.ID, kind)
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
	received, err := e.st.ListReceivedShares(u.ID)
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
	if e.opt.WithSecrets {
		apps, err := e.st.ListAppPasswordHashes(u.ID)
		if err != nil {
			return err
		}
		for _, a := range apps {
			ap := metaAppPassword{Name: a.Name, CreatedAt: a.CreatedAt.UTC().Format(time.RFC3339), TokenHash: a.TokenHash}
			if a.LastUsedAt != nil {
				s := a.LastUsedAt.UTC().Format(time.RFC3339)
				ap.LastUsedAt = &s
			}
			m.AppPasswords = append(m.AppPasswords, ap)
		}
	} else {
		apps, err := e.st.ListAppPasswords(u.ID)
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
	}
	links, err := e.st.ListPublicLinks(u.ID)
	if err != nil {
		return err
	}
	for _, p := range links {
		tok := p.Token
		if !e.opt.WithSecrets {
			tok = Blinded
		}
		m.PublicLinks = append(m.PublicLinks, metaPublicLink{
			Kind: p.Kind, Slug: p.Slug, CreatedAt: p.CreatedAt.UTC().Format(time.RFC3339), Token: tok,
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
