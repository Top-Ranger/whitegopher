package store_test

import (
	"bytes"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Top-Ranger/whitegopher/internal/store"
	"github.com/Top-Ranger/whitegopher/internal/storetest"
)

func newCollection(t *testing.T, st *store.Store, owner string) store.Collection {
	t.Helper()
	uid, err := st.CreateUser(store.User{Username: owner})
	if err != nil {
		t.Fatal(err)
	}
	c := store.Collection{OwnerID: uid, Kind: store.KindCalendar, Slug: "c"}
	if c.ID, err = st.CreateCollection(c); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestConcurrentUIDConflict(t *testing.T) {
	st := storetest.New(t)
	c := newCollection(t, st, "alice")
	var ok, conflicts atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := st.PutObject(store.Object{
				CollectionID: c.ID, URI: string(rune('a'+i)) + ".ics", UID: "same", ETag: "e", Data: []byte("x"), Component: "VEVENT",
			}, store.PutCond{})
			var uc *store.UIDConflictError
			switch {
			case err == nil:
				ok.Add(1)
			case errors.As(err, &uc):
				conflicts.Add(1)
			default:
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	if ok.Load() != 1 || conflicts.Load() != 15 {
		t.Fatalf("ok=%d conflicts=%d, want 1 and 15", ok.Load(), conflicts.Load())
	}
}

func TestFirstUserRace(t *testing.T) {
	st := storetest.New(t)
	var ok atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := st.CreateUserIfNone(store.User{Username: string(rune('a' + i)), IsAdmin: true})
			if err == nil {
				ok.Add(1)
			} else if !errors.Is(err, store.ErrExists) {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	if n, _ := st.CountUsers(); ok.Load() != 1 || n != 1 {
		t.Fatalf("created %d, users %d", ok.Load(), n)
	}
}

func TestCaseSensitivityAndDuplicates(t *testing.T) {
	st := storetest.New(t)
	for _, n := range []string{"Alice", "alice"} {
		if _, err := st.CreateUser(store.User{Username: n}); err != nil {
			t.Fatalf("%s: %v", n, err)
		}
	}
	if _, err := st.CreateUser(store.User{Username: "alice"}); !errors.Is(err, store.ErrExists) {
		t.Fatalf("duplicate user: %v", err)
	}
	if u, err := st.UserByName("ALICE"); err == nil {
		t.Fatalf("case-insensitive lookup matched %+v", u)
	}
	u, _ := st.UserByName("alice")
	for _, slug := range []string{"Cal", "cal"} {
		if _, err := st.CreateCollection(store.Collection{OwnerID: u.ID, Kind: store.KindCalendar, Slug: slug}); err != nil {
			t.Fatalf("%s: %v", slug, err)
		}
	}
	if _, err := st.CreateCollection(store.Collection{OwnerID: u.ID, Kind: store.KindCalendar, Slug: "cal"}); !errors.Is(err, store.ErrExists) {
		t.Fatalf("duplicate collection: %v", err)
	}
}

func TestObjectRoundTrip(t *testing.T) {
	st := storetest.New(t)
	c := newCollection(t, st, "alice")
	big := bytes.Repeat([]byte("0123456789abcdef"), 1<<18) // 4 MiB
	long := string(bytes.Repeat([]byte("u"), 400))         // UIDs may exceed typical index limits
	for _, o := range []store.Object{
		{CollectionID: c.ID, URI: "ünï.ics", UID: "ünï-☃", ETag: "1", Data: []byte("héllo ☃"), Component: "VEVENT"},
		{CollectionID: c.ID, URI: "big.ics", UID: long, ETag: "2", Data: big, Component: "VEVENT"},
		{CollectionID: c.ID, URI: "bin.ics", UID: "bin", ETag: "3", Data: []byte{0, 1, 2, 0xff, 0xfe}, Component: "VEVENT"},
	} {
		if _, err := st.PutObject(o, store.PutCond{}); err != nil {
			t.Fatalf("%s: %v", o.URI, err)
		}
		got, err := st.GetObject(c.ID, o.URI)
		if err != nil || !bytes.Equal(got.Data, o.Data) || got.UID != o.UID || got.Size != int64(len(o.Data)) {
			t.Fatalf("%s: %v size %d uid ok=%v", o.URI, err, got.Size, got.UID == o.UID)
		}
	}
	// A different object with the same long UID is a conflict.
	_, err := st.PutObject(store.Object{CollectionID: c.ID, URI: "other.ics", UID: long, ETag: "x", Data: []byte("x")}, store.PutCond{})
	var uc *store.UIDConflictError
	if !errors.As(err, &uc) || uc.URI != "big.ics" {
		t.Fatalf("long uid conflict: %v", err)
	}
}

func TestSyncSequenceAndCascade(t *testing.T) {
	st := storetest.New(t)
	c := newCollection(t, st, "alice")
	put := func(uri string) {
		if _, err := st.PutObject(store.Object{CollectionID: c.ID, URI: uri, UID: uri, ETag: "e", Data: []byte("x")}, store.PutCond{}); err != nil {
			t.Fatal(err)
		}
	}
	put("a")
	put("b")
	seq1, _ := st.SyncSeq(c.ID)
	put("a")
	if err := st.DeleteObject(c.ID, "b", nil); err != nil {
		t.Fatal(err)
	}
	seq2, _ := st.SyncSeq(c.ID)
	if seq2 <= seq1 {
		t.Fatalf("seq did not advance: %d -> %d", seq1, seq2)
	}
	uris, err := st.ChangedURIs(c.ID, seq1, seq2)
	if err != nil || len(uris) != 2 {
		t.Fatalf("changed: %v %v", uris, err)
	}
	if err := st.DeleteUser(c.OwnerID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetCollectionByID(c.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("collection survived user deletion: %v", err)
	}
	if objs, _ := st.ListObjects(c.ID); len(objs) != 0 {
		t.Fatal("objects survived cascade")
	}
}

func TestReopenKeepsData(t *testing.T) {
	dsn := storetest.DSN(t)
	st, err := store.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	st.CreateUser(store.User{Username: "alice"})
	st.Close()
	st, err = store.Open(dsn) // migrations must be idempotent
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.UserByName("alice"); err != nil {
		t.Fatal(err)
	}
}

func TestBadDSN(t *testing.T) {
	if _, err := store.Open("not a dsn"); err == nil {
		t.Fatal("expected error")
	}
}

func TestShares(t *testing.T) {
	st := storetest.New(t)
	aid, _ := st.CreateUser(store.User{Username: "alice"})
	bid, _ := st.CreateUser(store.User{Username: "bob"})
	cal := store.Collection{OwnerID: aid, Kind: store.KindCalendar, Slug: "work", DisplayName: "Work", Color: "#111111"}
	cal.ID, _ = st.CreateCollection(cal)
	book := store.Collection{OwnerID: aid, Kind: store.KindAddressBook, Slug: "people"}
	book.ID, _ = st.CreateCollection(book)
	// Bob already owns a calendar called "work": the mount must get another name.
	st.CreateCollection(store.Collection{OwnerID: bid, Kind: store.KindCalendar, Slug: "work"})

	sh, err := st.SetShare(cal, bid, store.AccessRead, false)
	if err != nil || sh.Slug != "alice-work" || sh.Access != store.AccessRead || !sh.Transparent {
		t.Fatalf("share: %+v %v", sh, err)
	}
	if sh2, err := st.SetShare(cal, bid, store.AccessReadWrite, false); err != nil || sh2.ID != sh.ID || sh2.Access != store.AccessReadWrite {
		t.Fatalf("upgrade: %+v %v", sh2, err)
	}
	if _, err := st.SetShare(cal, bid, store.AccessReadWrite, false); err != nil { // unchanged: still fine
		t.Fatal(err)
	}
	if _, err := st.SetShare(cal, aid, store.AccessRead, false); err == nil {
		t.Fatal("shared with owner")
	}
	if _, err := st.SetShare(cal, bid, "admin", false); err == nil {
		t.Fatal("bad access accepted")
	}
	inbox, _ := st.Inbox(aid)
	if _, err := st.SetShare(inbox, bid, store.AccessRead, false); err == nil {
		t.Fatal("inbox was shareable")
	}

	// Resolution: bob's own "work" wins by name; the mount is reachable by its slug.
	own, err := st.ResolveCollection(bid, store.KindCalendar, "work")
	if err != nil || own.Access != "" || own.OwnerID != bid {
		t.Fatalf("own: %+v %v", own, err)
	}
	m, err := st.ResolveCollection(bid, store.KindCalendar, "alice-work")
	if err != nil || m.ID != cal.ID || m.Access != store.AccessReadWrite || m.OwnerName != "alice" || m.DisplayName != "Work" || m.Color != "#111111" || !m.Transparent {
		t.Fatalf("mount: %+v %v", m, err)
	}
	if _, err := st.ResolveCollection(bid, store.KindAddressBook, "alice-work"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("wrong kind resolved: %v", err)
	}
	// The sharee's presentation overrides apply to the view only.
	if err := st.UpdateShareProps(sh.ID, "Alice's work", "Alice's description", "#222222", 5, false); err != nil {
		t.Fatal(err)
	}
	m, _ = st.ResolveCollection(bid, store.KindCalendar, "alice-work")
	if m.DisplayName != "Alice's work" || m.Description != "Alice's description" || m.Color != "#222222" || m.SortOrder != 5 {
		t.Fatalf("overrides: %+v", m)
	}
	if orig, _ := st.GetCollectionByID(cal.ID); orig.DisplayName != "Work" || orig.Color != "#111111" {
		t.Fatalf("owner's collection changed: %+v", orig)
	}
	// Names taken by mounts block new collections, reserved ones too.
	for _, slug := range []string{"alice-work", "work", "inbox", "outbox"} {
		if taken, _ := st.SlugTaken(bid, store.KindCalendar, slug); !taken {
			t.Errorf("%q should be taken", slug)
		}
	}
	if taken, _ := st.SlugTaken(bid, store.KindAddressBook, "work"); taken {
		t.Error("kinds have separate namespaces")
	}

	st.SetShare(book, bid, store.AccessRead, false)
	if mounts, _ := st.ListMounts(bid, store.KindCalendar); len(mounts) != 1 {
		t.Fatalf("calendar mounts: %+v", mounts)
	}
	if sharees, _ := st.Sharees(cal.ID); len(sharees) != 1 || sharees[0].Username != "bob" {
		t.Fatalf("sharees: %+v", sharees)
	}

	// Leaving, owner deletion and user deletion all clean up.
	if err := st.DeleteShare(cal.ID, bid); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteShare(cal.ID, bid); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second leave: %v", err)
	}
	st.SetShare(cal, bid, store.AccessRead, false)
	st.DeleteCollection(cal.ID)
	if mounts, _ := st.ListMounts(bid, store.KindCalendar); len(mounts) != 0 {
		t.Fatal("mount survived the owner deleting the collection")
	}
	st.DeleteUser(bid)
	if sharees, _ := st.Sharees(book.ID); len(sharees) != 0 {
		t.Fatal("share survived the sharee's deletion")
	}
}

func TestPruneInbox(t *testing.T) {
	st := storetest.New(t)
	regular := newCollection(t, st, "alice")
	inbox, err := st.Inbox(regular.OwnerID)
	if err != nil {
		t.Fatal(err)
	}
	put := func(coll int64, uri, uid string) {
		if _, err := st.PutObject(store.Object{CollectionID: coll, URI: uri, UID: uid, ETag: uid, Data: []byte("x"), Component: "VEVENT"}, store.PutCond{}); err != nil {
			t.Fatal(err)
		}
	}
	put(inbox.ID, "old.ics", "old")
	put(inbox.ID, "new.ics", "new")
	put(regular.ID, "keep.ics", "keep") // ordinary calendars are never pruned
	for _, uri := range []string{"old.ics"} {
		if _, err := st.DB.Exec(`UPDATE objects SET updated_at = NOW() - INTERVAL 100 DAY WHERE uri = ?`, uri); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.DB.Exec(`UPDATE objects SET updated_at = NOW() - INTERVAL 100 DAY WHERE uri = 'keep.ics'`); err != nil {
		t.Fatal(err)
	}
	seq, _ := st.SyncSeq(inbox.ID)
	n, err := st.PruneInbox(90)
	if err != nil || n != 1 {
		t.Fatalf("pruned %d: %v", n, err)
	}
	if _, err := st.GetObject(inbox.ID, "old.ics"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("old item survived: %v", err)
	}
	for _, c := range []struct {
		coll int64
		uri  string
	}{{inbox.ID, "new.ics"}, {regular.ID, "keep.ics"}} {
		if _, err := st.GetObject(c.coll, c.uri); err != nil {
			t.Fatalf("%s: %v", c.uri, err)
		}
	}
	// Syncing clients learn about the removal.
	after, _ := st.SyncSeq(inbox.ID)
	changed, _ := st.ChangedURIs(inbox.ID, seq, after)
	if len(changed) != 1 || changed[0] != "old.ics" {
		t.Fatalf("changes: %v", changed)
	}
}

func TestEmailUnique(t *testing.T) {
	st := storetest.New(t)
	a, err := st.CreateUser(store.User{Username: "a", Email: "Same@Example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if u, err := st.UserByEmail("same@example.com"); err != nil || u.ID != a {
		t.Fatalf("lookup by normalized address: %v %v", u, err)
	}
	// The same address again, however spelled, is refused.
	if _, err := st.CreateUser(store.User{Username: "b", Email: "same@example.com"}); !errors.Is(err, store.ErrExists) {
		t.Fatalf("duplicate email: %v", err)
	}
	if _, err := st.CreateUser(store.User{Username: "b", Email: "SAME@example.com"}); !errors.Is(err, store.ErrExists) {
		t.Fatalf("duplicate email, other case: %v", err)
	}
	// Any number of users without an address is fine.
	if _, err := st.CreateUser(store.User{Username: "b"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateUser(store.User{Username: "c"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UserByEmail(""); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("empty address matched: %v", err)
	}
	b, _ := st.UserByName("b")
	b.Email = "same@example.com"
	if err := st.UpdateUser(b); !errors.Is(err, store.ErrExists) {
		t.Fatalf("update to duplicate email: %v", err)
	}
	b.Email = ""
	if err := st.UpdateUser(b); err != nil {
		t.Fatalf("clearing email: %v", err)
	}
	if u, err := st.UserByName("b"); err != nil || u.Email != "" {
		t.Fatalf("cleared email: %v %v", u, err)
	}
}

// TestEmailUniqueUpgrade simulates an installation from before the unique
// index (duplicated and empty addresses stored as ”) and re-runs the
// migration, which must deduplicate and then enforce uniqueness.
func TestEmailUniqueUpgrade(t *testing.T) {
	dsn := storetest.DSN(t)
	st, err := store.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`ALTER TABLE users MODIFY email VARCHAR(255) NOT NULL DEFAULT ''`,
		`ALTER TABLE users DROP INDEX users_email, ADD INDEX users_email (email)`,
		`DELETE FROM schema_migrations WHERE name = '0019_email_unique.sql'`,
		`INSERT INTO users (username, email) VALUES ('old', 'dup@example.com')`,
		`INSERT INTO users (username, email) VALUES ('new', 'dup@example.com')`,
		`INSERT INTO users (username, email) VALUES ('none', '')`,
		`INSERT INTO users (username, email) VALUES ('nonetoo', '')`,
	} {
		if _, err := st.DB.Exec(q); err != nil {
			st.Close()
			t.Fatalf("%s: %v", q, err)
		}
	}
	st.Close()
	st, err = store.Open(dsn) // the migration runs here
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	// The oldest account keeps the address; the other loses it.
	u, err := st.UserByEmail("dup@example.com")
	if err != nil || u.Username != "old" {
		t.Fatalf("kept address: %v %v", u, err)
	}
	v, err := st.UserByName("new")
	if err != nil || v.Email != "" {
		t.Fatalf("loser's address: %v %v", v, err)
	}
	// Users without an address are untouched and still possible.
	for _, n := range []string{"none", "nonetoo"} {
		if _, err := st.UserByName(n); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.CreateUser(store.User{Username: "e"}); err != nil {
		t.Fatal(err)
	}
	// New duplicates are refused at the database level.
	if _, err := st.CreateUser(store.User{Username: "f", Email: "dup@example.com"}); !errors.Is(err, store.ErrExists) {
		t.Fatalf("duplicate email after upgrade: %v", err)
	}
	if _, err := st.CreateUser(store.User{Username: "f"}); err != nil {
		t.Fatal(err)
	}
	f, _ := st.UserByName("f")
	f.Email = "dup@example.com"
	if err := st.UpdateUser(f); !errors.Is(err, store.ErrExists) {
		t.Fatalf("update to duplicate after upgrade: %v", err)
	}
}

// TestConcurrentPutDelete hammers one collection with concurrent PUTs and
// DELETEs of the same URIs. Before the deadlock fix, the DELETE's FK shared
// lock on the collections row could deadlock against a PUT's exclusive lock
// on it, surfacing as a raw 1213 error (HTTP 500). Now the lock order is
// consistent and any residual deadlock is retried, so no error may escape.
func TestConcurrentPutDelete(t *testing.T) {
	st := storetest.New(t)
	c := newCollection(t, st, "alice")
	const n = 8
	for i := 0; i < n; i++ {
		uri := string(rune('a'+i)) + ".ics"
		o := store.Object{CollectionID: c.ID, URI: uri, UID: "u-" + uri, ETag: "e0", Data: []byte("x"), Component: "VEVENT"}
		if _, err := st.PutObject(o, store.PutCond{}); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	errs := make(chan error, 4*n*5)
	for i := 0; i < 4*n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			uri := string(rune('a'+i%n)) + ".ics"
			for j := 0; j < 5; j++ {
				o := store.Object{CollectionID: c.ID, URI: uri, UID: "u-" + uri, ETag: fmt.Sprintf("e%d", j), Data: []byte("x"), Component: "VEVENT"}
				if _, err := st.PutObject(o, store.PutCond{}); err != nil {
					errs <- fmt.Errorf("put %s: %w", uri, err)
				}
				if err := st.DeleteObject(c.ID, uri, nil); err != nil && !errors.Is(err, store.ErrNotFound) {
					errs <- fmt.Errorf("delete %s: %w", uri, err)
				}
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}
