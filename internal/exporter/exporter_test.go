package exporter_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/Top-Ranger/whitegopher/internal/exporter"
	"github.com/Top-Ranger/whitegopher/internal/importer"
	"github.com/Top-Ranger/whitegopher/internal/store"
	"github.com/Top-Ranger/whitegopher/internal/storetest"
)

const (
	ev = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VEVENT\r\nUID:e1\r\nDTSTAMP:20260101T000000Z\r\n" +
		"DTSTART:20260301T100000Z\r\nDTEND:20260301T110000Z\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	vc = "BEGIN:VCARD\r\nVERSION:3.0\r\nUID:c1\r\nFN:Bob\r\nN:;Bob;;;\r\nEND:VCARD\r\n"
)

type metaFile struct {
	Format  string `json:"format"`
	Version int    `json:"version"`
	User    struct {
		Username      string `json:"username"`
		PasswordHash  string `json:"password_hash"`
		DigestHA1     string `json:"digest_ha1"`
		TOTPSecret    string `json:"totp_secret"`
		QuotaBytes    *int64 `json:"quota_bytes"`
		HideAttendees *bool  `json:"hide_attendees"`
	} `json:"user"`
	SharesGranted []struct {
		Kind   string `json:"kind"`
		Slug   string `json:"slug"`
		Sharee string `json:"sharee"`
		Access string `json:"access"`
		State  string `json:"state"`
	} `json:"shares_granted"`
	SharesReceived []struct {
		Owner  string `json:"owner"`
		Slug   string `json:"slug"`
		Access string `json:"access"`
		State  string `json:"state"`
	} `json:"shares_received"`
	AppPasswords []struct {
		Name      string `json:"name"`
		TokenHash string `json:"token_hash"`
	} `json:"app_passwords"`
	PublicLinks []struct {
		Slug  string `json:"slug"`
		Token string `json:"token"`
	} `json:"public_links"`
	Blinded []string `json:"blinded"`
}

func seed(t *testing.T, st *store.Store) (alice, bob store.User) {
	t.Helper()
	aliceID, err := st.CreateUser(store.User{Username: "alice", DisplayName: "Alice A", Email: "a@example.com", PasswordHash: "hash", TOTPSecret: "secret", TOTPEnabled: true})
	if err != nil {
		t.Fatal(err)
	}
	bobID, err := st.CreateUser(store.User{Username: "bob", DisplayName: "Bob B", Email: "b@example.com", PasswordHash: "hash"})
	if err != nil {
		t.Fatal(err)
	}
	alice, err = st.UserByID(aliceID)
	if err != nil {
		t.Fatal(err)
	}
	bob, err = st.UserByID(bobID)
	if err != nil {
		t.Fatal(err)
	}
	calID, err := st.CreateCollection(store.Collection{OwnerID: aliceID, Kind: store.KindCalendar, Slug: "work", DisplayName: "Work", Color: "#00ff00", SortOrder: 1})
	if err != nil {
		t.Fatal(err)
	}
	bookID, err := st.CreateCollection(store.Collection{OwnerID: aliceID, Kind: store.KindAddressBook, Slug: "contacts", DisplayName: "Contacts"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.PutObject(store.Object{CollectionID: calID, URI: "e1.ics", UID: "e1", Data: []byte(ev)}, store.PutCond{IfNoneMatch: func(string) bool { return true }}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.PutObject(store.Object{CollectionID: bookID, URI: "c1.vcf", UID: "c1", Data: []byte(vc)}, store.PutCond{IfNoneMatch: func(string) bool { return true }}); err != nil {
		t.Fatal(err)
	}
	cal, err := st.GetCollectionByID(calID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetShare(cal, bobID, store.AccessReadWrite, false); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateAppPassword(aliceID, "phone", "tokenhash"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.NewPublicLink(calID); err != nil {
		t.Fatal(err)
	}
	return alice, bob
}

func readZip(t *testing.T, b []byte) map[string][]byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		files[f.Name] = data
	}
	return files
}

func TestExport(t *testing.T) {
	st := storetest.New(t)
	alice, bob := seed(t, st)

	var buf bytes.Buffer
	res, err := exporter.Export(st, alice.ID, &buf)
	if err != nil {
		t.Fatal(err)
	}
	if res.Calendars != 1 || res.AddressBooks != 1 || res.Objects != 2 {
		t.Fatalf("counts: %+v", res)
	}
	files := readZip(t, buf.Bytes())

	var man struct {
		Format    string `json:"format"`
		Version   int    `json:"version"`
		Generator string `json:"generator"`
	}
	if err := json.Unmarshal(files["whitegopher-import.json"], &man); err != nil {
		t.Fatal(err)
	}
	if man.Format != "whitegopher-import" || man.Version != 1 || man.Generator != "whitegopher export" {
		t.Fatalf("manifest: %+v", man)
	}
	if string(files["users/alice/calendars/work/objects/e1.ics"]) != ev {
		t.Fatal("event bytes not exported verbatim")
	}
	if string(files["users/alice/addressbooks/contacts/objects/c1.vcf"]) != vc {
		t.Fatal("card bytes not exported verbatim")
	}
	var cf struct {
		DisplayName string            `json:"display_name"`
		Color       string            `json:"color"`
		ETags       map[string]string `json:"etags"`
	}
	if err := json.Unmarshal(files["users/alice/calendars/work/collection.json"], &cf); err != nil {
		t.Fatal(err)
	}
	if cf.DisplayName != "Work" || cf.Color != "#00ff00" || len(cf.ETags) != 1 {
		t.Fatalf("collection.json: %+v", cf)
	}

	var m metaFile
	if err := json.Unmarshal(files["users/alice/export.json"], &m); err != nil {
		t.Fatal(err)
	}
	if m.Format != "whitegopher-export" || m.Version != 1 {
		t.Fatalf("export.json header: %+v", m)
	}
	if m.User.Username != "alice" || m.User.PasswordHash != "[blinded]" || m.User.DigestHA1 != "[blinded]" || m.User.TOTPSecret != "[blinded]" {
		t.Fatalf("user meta: %+v", m.User)
	}
	if m.User.QuotaBytes != nil || m.User.HideAttendees != nil {
		t.Fatalf("unset optionals must be null: %+v", m.User)
	}
	if len(m.SharesGranted) != 1 || m.SharesGranted[0].Sharee != "bob" || m.SharesGranted[0].Access != "readwrite" || m.SharesGranted[0].State != "accepted" {
		t.Fatalf("shares_granted: %+v", m.SharesGranted)
	}
	if len(m.SharesReceived) != 0 {
		t.Fatalf("alice receives no shares: %+v", m.SharesReceived)
	}
	if len(m.AppPasswords) != 1 || m.AppPasswords[0].Name != "phone" || m.AppPasswords[0].TokenHash != "[blinded]" {
		t.Fatalf("app_passwords: %+v", m.AppPasswords)
	}
	if len(m.PublicLinks) != 1 || m.PublicLinks[0].Slug != "work" || m.PublicLinks[0].Token != "[blinded]" {
		t.Fatalf("public_links: %+v", m.PublicLinks)
	}
	if len(m.Blinded) == 0 {
		t.Fatal("blinded list empty")
	}

	// The other direction: bob's export lists the share he received.
	buf.Reset()
	if _, err := exporter.Export(st, bob.ID, &buf); err != nil {
		t.Fatal(err)
	}
	bm := readZip(t, buf.Bytes())
	var bmMeta metaFile
	if err := json.Unmarshal(bm["users/bob/export.json"], &bmMeta); err != nil {
		t.Fatal(err)
	}
	if len(bmMeta.SharesReceived) != 1 || bmMeta.SharesReceived[0].Owner != "alice" || bmMeta.SharesReceived[0].Access != "readwrite" {
		t.Fatalf("bob shares_received: %+v", bmMeta.SharesReceived)
	}
	if _, ok := bm["users/bob/calendars/work/objects/e1.ics"]; ok {
		t.Fatal("export must not contain objects of another user's calendar")
	}
}

func TestExportUnknownUser(t *testing.T) {
	st := storetest.New(t)
	var buf bytes.Buffer
	if _, err := exporter.Export(st, 4242, &buf); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestExportReimports(t *testing.T) {
	st := storetest.New(t)
	alice, _ := seed(t, st)

	var buf bytes.Buffer
	if _, err := exporter.Export(st, alice.ID, &buf); err != nil {
		t.Fatal(err)
	}
	files := readZip(t, buf.Bytes())

	dir := t.TempDir()
	for name, data := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	dry, err := importer.Import(dir, st, importer.Options{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if dry.Users != 1 || dry.Calendars != 1 || dry.Events != 1 || dry.AddressBooks != 1 || dry.Cards != 1 {
		t.Fatalf("re-import dry run counts: %+v", dry)
	}
	if len(dry.Warnings) != 0 {
		t.Fatalf("re-import warnings: %v", dry.Warnings)
	}
}
