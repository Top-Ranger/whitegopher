package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"strconv"
)

const (
	// PublicCacheMaxEntryBytes skips caching a single feed larger than this.
	PublicCacheMaxEntryBytes = 8 << 20
	// PublicCacheMaxTotalBytes bounds the whole cache; after a store the
	// least-recently-used entries are evicted until it fits again.
	PublicCacheMaxTotalBytes = 256 << 20
)

// PublicCacheKey hashes everything the rendered public feed depends on besides
// the object data: slug, display name, color and the collection's sync
// sequence (which changes on every object add/update/delete).
func PublicCacheKey(slug, displayName, color string, seq int64) string {
	sum := sha256.Sum256([]byte(slug + "|" + displayName + "|" + color + "|" + strconv.FormatInt(seq, 10)))
	return hex.EncodeToString(sum[:])
}

// CachedPublicFeed returns the cached feed bytes for key, or ErrNotFound on a
// miss. A hit refreshes the row's last-used time for LRU eviction.
func (s *Store) CachedPublicFeed(collectionID int64, key string) ([]byte, error) {
	var data []byte
	err := s.DB.QueryRow(`SELECT data FROM public_cache WHERE collection_id = ? AND key_hash = ?`,
		collectionID, key).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	s.DB.Exec(`UPDATE public_cache SET last_used_at = CURRENT_TIMESTAMP WHERE collection_id = ?`, collectionID)
	return data, nil
}

// StorePublicFeed caches data under key, replacing the collection's previous
// rendering. A feed larger than PublicCacheMaxEntryBytes is not cached (and
// any previous entry is dropped). Afterwards the least-recently-used entries
// are evicted until the whole cache is within PublicCacheMaxTotalBytes.
func (s *Store) StorePublicFeed(collectionID int64, key string, data []byte) error {
	if len(data) > PublicCacheMaxEntryBytes {
		_, err := s.DB.Exec(`DELETE FROM public_cache WHERE collection_id = ?`, collectionID)
		return err
	}
	if _, err := s.DB.Exec(`INSERT INTO public_cache (collection_id, key_hash, data) VALUES (?, ?, ?)
		ON DUPLICATE KEY UPDATE key_hash = VALUES(key_hash), data = VALUES(data),
		cached_at = CURRENT_TIMESTAMP, last_used_at = CURRENT_TIMESTAMP`,
		collectionID, key, data); err != nil {
		return err
	}
	return s.evictPublicCache()
}

// evictPublicCache deletes least-recently-used rows until the total cached
// bytes are within PublicCacheMaxTotalBytes.
func (s *Store) evictPublicCache() error {
	var total sql.NullInt64
	if err := s.DB.QueryRow(`SELECT SUM(LENGTH(data)) FROM public_cache`).Scan(&total); err != nil {
		return err
	}
	if !total.Valid || total.Int64 <= PublicCacheMaxTotalBytes {
		return nil
	}
	rows, err := s.DB.Query(`SELECT collection_id, LENGTH(data) FROM public_cache ORDER BY last_used_at, collection_id`)
	if err != nil {
		return err
	}
	type entry struct {
		id int64
		n  int64
	}
	var entries []entry
	for rows.Next() {
		var e entry
		if err := rows.Scan(&e.id, &e.n); err != nil {
			rows.Close()
			return err
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	remaining := total.Int64
	for _, e := range entries {
		if remaining <= PublicCacheMaxTotalBytes {
			break
		}
		if _, err := s.DB.Exec(`DELETE FROM public_cache WHERE collection_id = ?`, e.id); err != nil {
			return err
		}
		remaining -= e.n
	}
	return nil
}

// DeletePublicCache drops a collection's cached feed, e.g. when its public
// link is turned off and the derived copy should not linger.
func (s *Store) DeletePublicCache(collectionID int64) error {
	_, err := s.DB.Exec(`DELETE FROM public_cache WHERE collection_id = ?`, collectionID)
	return err
}
