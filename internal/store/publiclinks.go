package store

import (
	"database/sql"
	"errors"
	"time"
)

// PublicLink returns the token of the collection's public link, or ErrNotFound.
func (s *Store) PublicLink(collectionID int64) (string, error) {
	var tok string
	err := s.DB.QueryRow(`SELECT token FROM public_links WHERE collection_id = ?`, collectionID).Scan(&tok)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return tok, err
}

// NewPublicLink creates a public link for the collection, replacing any
// earlier one (so the old address stops working).
func (s *Store) NewPublicLink(collectionID int64) (string, error) {
	tok, err := GetSecureString()
	if err != nil {
		return "", err
	}
	_, err = s.DB.Exec(`INSERT INTO public_links (collection_id, token) VALUES (?, ?)
		ON DUPLICATE KEY UPDATE token = VALUES(token), created_at = CURRENT_TIMESTAMP`, collectionID, tok)
	return tok, err
}

// DeletePublicLink removes the collection's public link and its cached feed.
func (s *Store) DeletePublicLink(collectionID int64) error {
	if _, err := s.DB.Exec(`DELETE FROM public_links WHERE collection_id = ?`, collectionID); err != nil {
		return err
	}
	return s.DeletePublicCache(collectionID)
}

// PublicLinkInfo describes one collection's public link.
type PublicLinkInfo struct {
	CollectionID int64
	Kind         string
	Slug         string
	Token        string
	CreatedAt    time.Time
}

// ListPublicLinks returns the public links of all collections owned by
// ownerID, ordered by collection id.
func (s *Store) ListPublicLinks(ownerID int64) ([]PublicLinkInfo, error) {
	rows, err := s.DB.Query(`SELECT p.collection_id, c.kind, c.slug, p.token, UNIX_TIMESTAMP(p.created_at)
		FROM public_links p JOIN collections c ON c.id = p.collection_id
		WHERE c.owner_id = ? ORDER BY p.collection_id`, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PublicLinkInfo
	for rows.Next() {
		var p PublicLinkInfo
		var created int64
		if err := rows.Scan(&p.CollectionID, &p.Kind, &p.Slug, &p.Token, &created); err != nil {
			return nil, err
		}
		p.CreatedAt = time.Unix(created, 0)
		out = append(out, p)
	}
	return out, rows.Err()
}

// RestorePublicLink inserts a public link with its original token and
// creation time, so the published address keeps working after a transfer.
func (s *Store) RestorePublicLink(collectionID int64, token string, createdAt time.Time) error {
	_, err := s.DB.Exec(`INSERT INTO public_links (collection_id, token, created_at) VALUES (?, ?, ?)
		ON DUPLICATE KEY UPDATE token = VALUES(token), created_at = VALUES(created_at)`, collectionID, token, createdAt.UTC())
	return err
}

// CollectionByPublicToken finds the collection a public link points at.
func (s *Store) CollectionByPublicToken(token string) (Collection, error) {
	c, err := scanCollection(s.DB.QueryRow(`SELECT `+collCols+` FROM collections WHERE id = (SELECT collection_id FROM public_links WHERE token = ?)`, token))
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	return c, err
}
