// Package importer loads a White Gopher import tree (see docs/data-format.md)
// into a store. The tree is either a plain directory or a ZIP archive
// holding the directory tree inside. The format is source-neutral:
// converters for other servers write the tree, this package reads it.
//
// When a user's export.json is present and was written with real secrets
// (CLI export -with-secrets), the importer restores the account's
// credentials, sessions, app passwords, public links and recovery codes for
// newly created users, so accounts can be moved between servers. Existing
// users are never modified.
package importer

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Top-Ranger/whitegopher/internal/dav"
	"github.com/Top-Ranger/whitegopher/internal/index"
	"github.com/Top-Ranger/whitegopher/internal/store"
)

// Format and Version identify the manifest this package understands.
const (
	Format  = "whitegopher-import"
	Version = 1

	DefaultMaxDecompressedBytes int64 = 1 << 30
)

// metaFormat and metaVersion identify a user's export.json, which the
// exporter adds on top of the import tree.
const (
	metaFormat  = "whitegopher-export"
	metaVersion = 1
)

// blinded is the placeholder the exporter writes instead of a secret.
const blinded = "[blinded]"

// Result summarises an import run.
type Result struct {
	Users, Calendars, AddressBooks, Events, Cards int
	// Warnings lists objects imported without full indexing, and anything skipped.
	Warnings []string
}

func (r *Result) warnf(format string, a ...any) {
	r.Warnings = append(r.Warnings, fmt.Sprintf(format, a...))
}

// Options controls an import.
type Options struct {
	// DryRun reads and validates everything but writes nothing.
	DryRun               bool
	MaxDecompressedBytes int64
}

type manifest struct {
	Format    string `json:"format"`
	Version   int    `json:"version"`
	Generator string `json:"generator"`
}

type userFile struct {
	DisplayName string `json:"display_name"`
	Email       string `json:"email"`
	DigestHA1   string `json:"digest_ha1"`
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

// exportFile mirrors the export.json the exporter writes. It is decoded
// strictly, so a field the exporter adds but this build does not know fails
// loudly instead of silently dropping data.
type exportFile struct {
	Format             string              `json:"format"`
	Version            int                 `json:"version"`
	ExportedAt         string              `json:"exported_at"`
	User               exportUser          `json:"user"`
	SharesGranted      []json.RawMessage   `json:"shares_granted"`
	SharesReceived     []json.RawMessage   `json:"shares_received"`
	AppPasswords       []exportAppPassword `json:"app_passwords"`
	PublicLinks        []exportPublicLink  `json:"public_links"`
	RecoveryCodeHashes []string            `json:"recovery_code_hashes"`
	Sessions           []exportSession     `json:"sessions"`
	Blinded            []string            `json:"blinded"`
}

type exportUser struct {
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

type exportAppPassword struct {
	Name       string  `json:"name"`
	CreatedAt  string  `json:"created_at"`
	LastUsedAt *string `json:"last_used_at"`
	TokenHash  string  `json:"token_hash"`
}

type exportPublicLink struct {
	Kind      string `json:"kind"`
	Slug      string `json:"slug"`
	CreatedAt string `json:"created_at"`
	Token     string `json:"token"`
}

type exportSession struct {
	TokenHash string `json:"token_hash"`
	CSRF      string `json:"csrf"`
	ExpiresAt string `json:"expires_at"`
}

// Import loads the tree rooted at root into dst. root is either a directory
// or a ZIP archive containing the tree. It is idempotent: existing users and
// collections are reused and objects are overwritten by URI.
func Import(root string, dst *store.Store, opt Options) (Result, error) {
	var res Result
	maxDecompressed := opt.MaxDecompressedBytes
	if maxDecompressed < 0 {
		return res, fmt.Errorf("import: negative decompressed-size limit %d", maxDecompressed)
	}
	var fsys fs.FS
	var closeTree func()
	var err error
	if maxDecompressed == 0 {
		fsys, closeTree, err = openTree(root)
	} else {
		fsys, closeTree, err = openTreeWithLimit(root, maxDecompressed)
	}
	if err != nil {
		return res, err
	}
	defer closeTree()
	var m manifest
	if err := readJSON(fsys, "whitegopher-import.json", &m); err != nil {
		return res, fmt.Errorf("manifest: %w", err)
	}
	if m.Format != Format {
		return res, fmt.Errorf("manifest: format %q, want %q", m.Format, Format)
	}
	if m.Version != Version {
		return res, fmt.Errorf("manifest: unsupported version %d (this build reads version %d)", m.Version, Version)
	}
	entries, err := fs.ReadDir(fsys, "users")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return res, err
	}
	im := &importer{dst: dst, fsys: fsys, opt: opt, res: &res}
	for _, e := range entries {
		if !e.IsDir() {
			res.warnf("users/%s: not a directory, ignored", e.Name())
			continue
		}
		if err := im.importUser(path.Join("users", e.Name()), e.Name()); err != nil {

			return res, err
		}
	}
	return res, nil
}

// openTree returns the import tree at path as an fs.FS: a directory is read
// in place, a regular file must be a ZIP archive holding the tree.
func openTree(root string) (fs.FS, func(), error) {
	return openTreeWithLimit(root, DefaultMaxDecompressedBytes)
}

func openTreeWithLimit(root string, maxDecompressed int64) (fs.FS, func(), error) {
	noClose := func() {}
	fi, err := os.Stat(root)
	if err != nil {
		return nil, noClose, err
	}
	if fi.IsDir() {
		return os.DirFS(root), noClose, nil
	}
	f, err := os.Open(root)
	if err != nil {
		return nil, noClose, err
	}
	zr, err := zip.NewReader(f, fi.Size())
	if err != nil {
		f.Close()
		if errors.Is(err, zip.ErrFormat) {
			return nil, noClose, fmt.Errorf("%s: not a ZIP archive (pass a directory or a .zip export)", root)
		}
		return nil, noClose, err
	}
	var total uint64
	limit := uint64(maxDecompressed)
	for _, file := range zr.File {
		if file.UncompressedSize64 > limit-total {
			f.Close()
			return nil, noClose, fmt.Errorf("%s: ZIP decompressed size exceeds the %d-byte limit", root, maxDecompressed)
		}
		total += file.UncompressedSize64
	}
	return zr, func() { f.Close() }, nil
}

type importer struct {
	dst  *store.Store
	fsys fs.FS
	opt  Options
	res  *Result
}

// readJSON decodes a file strictly: unknown fields are errors, so typos in a
// converter surface instead of silently dropping data.
func readJSON(fsys fs.FS, name string, v any) error {
	b, err := fs.ReadFile(fsys, name)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("%s: %w", path.Base(name), err)
	}
	return nil
}

// decodeName reverses the percent-encoding of directory and file names.
func decodeName(n string) (string, error) { return url.PathUnescape(n) }

func (im *importer) importUser(dir, encName string) error {
	name, err := decodeName(encName)
	if err != nil || strings.TrimSpace(name) == "" || strings.ContainsAny(name, "/\\\x00") {
		im.res.warnf("users/%s: invalid user name, skipped", encName)
		return nil
	}
	var uf userFile
	ufExists := true
	if err := readJSON(im.fsys, path.Join(dir, "user.json"), &uf); err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("user %q: %w", name, err)
		}
		ufExists = false
	}
	var ef exportFile
	efExists := true
	if err := readJSON(im.fsys, path.Join(dir, "export.json"), &ef); err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("user %q: %w", name, err)
		}
		efExists = false
	} else if ef.Format != metaFormat || ef.Version != metaVersion {
		return fmt.Errorf("user %q: export.json: format %q version %d, want %q version %d", name, ef.Format, ef.Version, metaFormat, metaVersion)
	}

	owner := int64(-1)
	created := false
	if im.opt.DryRun {
		im.res.Users++
	} else {
		u, err := im.dst.UserByName(name)
		switch {
		case err == nil:
			owner = u.ID
			if efExists {
				im.res.warnf("user %q: already exists, export.json not applied (re-running never overwrites credentials)", name)
			}
		case errors.Is(err, store.ErrNotFound):
			owner, err = im.dst.CreateUserFull(mergeUser(name, uf, ufExists, ef, efExists))
			if err != nil {
				return fmt.Errorf("user %q: %w", name, err)
			}
			created = true
			im.res.Users++
		default:
			return err
		}
	}
	colls := map[string]int64{}
	for _, k := range []struct{ dir, kind string }{{"calendars", store.KindCalendar}, {"addressbooks", store.KindAddressBook}} {
		entries, err := fs.ReadDir(im.fsys, path.Join(dir, k.dir))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		for _, c := range entries {
			if !c.IsDir() {
				continue
			}
			id, err := im.importCollection(path.Join(dir, k.dir, c.Name()), name, owner, k.kind, c.Name())
			if err != nil {
				return err
			}
			if id >= 0 {
				slug, _ := decodeName(c.Name())
				colls[k.kind+"/"+slug] = id
			}
		}
	}
	if created && efExists {
		if err := im.restoreMeta(name, owner, ef, colls); err != nil {
			return err
		}
	}
	return nil
}

// mergeUser builds the new account row from user.json and export.json.
// export.json carries the settings and credentials; user.json (written by
// converters) takes precedence for display name, email and the legacy
// digest. is_admin is never imported.
func mergeUser(name string, uf userFile, ufExists bool, ef exportFile, efExists bool) store.User {
	u := store.User{Username: name}
	if efExists {
		u.DisplayName = ef.User.DisplayName
		u.Email = ef.User.Email
		u.DefaultCalendar = ef.User.DefaultCalendar
		u.QuotaBytes = ef.User.QuotaBytes
		u.HideFreeBusy = ef.User.HideFreeBusy
		u.NotifyInvites = ef.User.NotifyInvites
		u.HideAttendees = ef.User.HideAttendees
		u.TOTPEnabled = ef.User.TOTPEnabled
		u.TOTPLastStep = ef.User.TOTPLastStep
		if ef.User.PasswordHash != "" && ef.User.PasswordHash != blinded {
			u.PasswordHash = ef.User.PasswordHash
		}
		if ef.User.DigestHA1 != "" && ef.User.DigestHA1 != blinded {
			u.DigestHA1 = ef.User.DigestHA1
		}
		if ef.User.TOTPSecret != "" && ef.User.TOTPSecret != blinded {
			u.TOTPSecret = ef.User.TOTPSecret
		}
	}
	if ufExists {
		u.DisplayName = uf.DisplayName
		u.Email = uf.Email
		if uf.DigestHA1 != "" {
			u.DigestHA1 = uf.DigestHA1
		}
	}
	return u
}

// restoreMeta applies the secrets and account state of a newly created user
// from export.json. Blinded values are skipped with a warning.
func (im *importer) restoreMeta(name string, owner int64, ef exportFile, colls map[string]int64) error {
	if ef.User.PasswordHash == blinded || ef.User.DigestHA1 == blinded {
		im.res.warnf("user %q: export.json secrets are blinded; credentials not restored (export with -with-secrets to carry them over)", name)
	}
	var hashes []string
	for _, h := range ef.RecoveryCodeHashes {
		if h != "" && h != blinded {
			hashes = append(hashes, h)
		}
	}
	if err := im.dst.RestoreRecoveryCodes(owner, hashes); err != nil {
		return fmt.Errorf("user %q: recovery codes: %w", name, err)
	}
	for _, s := range ef.Sessions {
		if s.TokenHash == "" || s.TokenHash == blinded {
			continue
		}
		exp, err := time.Parse(time.RFC3339, s.ExpiresAt)
		if err != nil {
			return fmt.Errorf("user %q: session: %w", name, err)
		}
		if exp.Before(time.Now()) {
			continue
		}
		if err := im.dst.CreateSession(store.Session{TokenHash: s.TokenHash, UserID: owner, CSRF: s.CSRF, ExpiresAt: exp}); err != nil {
			return fmt.Errorf("user %q: session: %w", name, err)
		}
	}
	for _, a := range ef.AppPasswords {
		if a.TokenHash == "" || a.TokenHash == blinded {
			continue
		}
		created, err := time.Parse(time.RFC3339, a.CreatedAt)
		if err != nil {
			return fmt.Errorf("user %q: app password %q: %w", name, a.Name, err)
		}
		ap := store.AppPasswordHash{Name: a.Name, TokenHash: a.TokenHash, CreatedAt: created}
		if a.LastUsedAt != nil {
			used, err := time.Parse(time.RFC3339, *a.LastUsedAt)
			if err != nil {
				return fmt.Errorf("user %q: app password %q: %w", name, a.Name, err)
			}
			ap.LastUsedAt = &used
		}
		if err := im.dst.RestoreAppPassword(owner, ap); err != nil {
			return fmt.Errorf("user %q: app password %q: %w", name, a.Name, err)
		}
	}
	for _, p := range ef.PublicLinks {
		if p.Token == "" || p.Token == blinded {
			continue
		}
		id, ok := colls[p.Kind+"/"+p.Slug]
		if !ok {
			im.res.warnf("user %q: public link for unknown collection %s/%s, skipped", name, p.Kind, p.Slug)
			continue
		}
		created, err := time.Parse(time.RFC3339, p.CreatedAt)
		if err != nil {
			return fmt.Errorf("user %q: public link %s/%s: %w", name, p.Kind, p.Slug, err)
		}
		if err := im.dst.RestorePublicLink(id, p.Token, created); err != nil {
			return fmt.Errorf("user %q: public link %s/%s: %w", name, p.Kind, p.Slug, err)
		}
	}
	return nil
}

// importCollection imports one collection directory and returns its ID (-1 in
// a dry run or when the slug was skipped).
func (im *importer) importCollection(dir, user string, owner int64, kind, encSlug string) (int64, error) {
	slug, err := decodeName(encSlug)
	if err != nil || !dav.ValidSlug(slug) {
		im.res.warnf("%s: invalid or reserved collection name %q, skipped", user, encSlug)
		return -1, nil
	}
	label := user + "/" + slug
	var cf collectionFile
	if err := readJSON(im.fsys, path.Join(dir, "collection.json"), &cf); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return -1, fmt.Errorf("%s: %w", label, err)
	}
	comps := cf.Components
	if kind == store.KindCalendar && comps == "" {
		comps = "VEVENT,VTODO"
	}
	if kind == store.KindAddressBook {
		comps, cf.Timezone, cf.Transparent = "", "", false
	}
	id := int64(-1)
	if !im.opt.DryRun {
		existing, err := im.dst.GetCollection(owner, kind, slug)
		switch {
		case err == nil:
			id = existing.ID
		case errors.Is(err, store.ErrNotFound):
			id, err = im.dst.CreateCollection(store.Collection{
				OwnerID: owner, Kind: kind, Slug: slug, DisplayName: cf.DisplayName, Description: cf.Description,
				Color: cf.Color, SortOrder: cf.SortOrder, Components: comps, Timezone: cf.Timezone, Transparent: cf.Transparent,
			})
			if err != nil {
				return -1, fmt.Errorf("%s: %w", label, err)
			}
		default:
			return -1, err
		}
	}
	if kind == store.KindCalendar {
		im.res.Calendars++
	} else {
		im.res.AddressBooks++
	}

	files, err := fs.ReadDir(im.fsys, path.Join(dir, "objects"))
	if errors.Is(err, fs.ErrNotExist) {
		return id, nil
	}
	if err != nil {
		return -1, err
	}
	for _, f := range files {
		uri, err := decodeName(f.Name())
		if f.IsDir() || err != nil || uri == "" || len(uri) > 255 || uri == "." || uri == ".." || strings.ContainsAny(uri, "/\\\x00") {
			im.res.warnf("%s/objects/%s: invalid object name, skipped", label, f.Name())
			continue
		}
		data, err := fs.ReadFile(im.fsys, path.Join(dir, "objects", f.Name()))
		if err != nil {
			return -1, err
		}
		if !utf8.Valid(data) {
			im.res.warnf("%s/%s: not valid UTF-8, skipped", label, uri)
			continue
		}
		var p index.Parsed
		var bad string
		if kind == store.KindCalendar {
			p, bad = index.Calendar(data, strings.Split(comps, ","))
			if bad != "" {
				p = index.Parsed{UID: uri, Component: "VEVENT", TimeIndexVersion: index.CurrentIndexVersion}
			}
			im.res.Events++
		} else {
			p, bad = index.Card(data)
			if bad != "" {
				p = index.Parsed{UID: uri, Component: "VCARD", TimeIndexVersion: index.CurrentIndexVersion}
			}
			im.res.Cards++
		}
		if bad != "" {
			im.res.warnf("%s/%s: failed validation (%s); imported without index data", label, uri, bad)
		}
		if im.opt.DryRun {
			continue
		}
		etag := strings.Trim(cf.ETags[uri], `"`)
		if etag == "" {
			etag = index.ETag(data)
		}
		if _, err := im.dst.PutObject(store.Object{
			CollectionID: id, URI: uri, UID: p.UID, ETag: etag, Data: data,
			Component: p.Component, FirstOcc: p.First, LastOcc: p.Last, TimeIndexVersion: p.TimeIndexVersion,
		}, store.PutCond{AllowDupUID: true}); err != nil {
			return -1, fmt.Errorf("%s/%s: %w", label, uri, err)
		}
	}
	return id, nil
}
