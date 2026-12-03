package store_test

import (
	"bytes"
	"errors"
	"testing"

	"github.com/Top-Ranger/whitegopher/internal/store"
	"github.com/Top-Ranger/whitegopher/internal/storetest"
)

func TestPublicCache(t *testing.T) {
	st := storetest.New(t)
	c := newCollection(t, st, "alice")

	key := store.PublicCacheKey(c.Slug, c.DisplayName, c.Color, 1)
	if _, err := st.CachedPublicFeed(c.ID, key); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	if err := st.StorePublicFeed(c.ID, key, []byte("feed-v1")); err != nil {
		t.Fatal(err)
	}
	got, err := st.CachedPublicFeed(c.ID, key)
	if err != nil || string(got) != "feed-v1" {
		t.Fatalf("got %q, %v", got, err)
	}

	// A changed key (e.g. after an object change bumped the seq) misses;
	// storing it replaces the collection's single row.
	key2 := store.PublicCacheKey(c.Slug, c.DisplayName, c.Color, 2)
	if _, err := st.CachedPublicFeed(c.ID, key2); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	if err := st.StorePublicFeed(c.ID, key2, []byte("feed-v2")); err != nil {
		t.Fatal(err)
	}
	got, err = st.CachedPublicFeed(c.ID, key2)
	if err != nil || string(got) != "feed-v2" {
		t.Fatalf("got %q, %v", got, err)
	}
	var rows int
	if err := st.DB.QueryRow(`SELECT count(*) FROM public_cache WHERE collection_id = ?`, c.ID).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 1 {
		t.Fatalf("cache rows = %d, want 1", rows)
	}

	// An oversized feed is not cached and drops the previous entry.
	big := bytes.Repeat([]byte("x"), store.PublicCacheMaxEntryBytes+1)
	if err := st.StorePublicFeed(c.ID, key2, big); err != nil {
		t.Fatal(err)
	}
	if err := st.DB.QueryRow(`SELECT count(*) FROM public_cache WHERE collection_id = ?`, c.ID).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 0 {
		t.Fatal("oversized feed was cached")
	}

	// Turning the public link off drops the cached feed.
	if err := st.StorePublicFeed(c.ID, key2, []byte("feed-v2")); err != nil {
		t.Fatal(err)
	}
	if _, err := st.NewPublicLink(c.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.DeletePublicLink(c.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.DB.QueryRow(`SELECT count(*) FROM public_cache WHERE collection_id = ?`, c.ID).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 0 {
		t.Fatal("cache row survived DeletePublicLink")
	}
}
