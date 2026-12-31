package store

import (
	"database/sql"
	"errors"
)

type UserObject struct {
	UserID int64
	ETag   string
	Data   []byte
}

func (s *Store) GetUserObject(collectionID int64, uri string, userID int64) (UserObject, error) {
	var o UserObject
	err := s.DB.QueryRow(`SELECT user_id, etag, data FROM object_user_data WHERE collection_id = ? AND uri = ? AND user_id = ?`, collectionID, uri, userID).Scan(&o.UserID, &o.ETag, &o.Data)
	if errors.Is(err, sql.ErrNoRows) {
		return o, ErrNotFound
	}
	return o, err
}

func (s *Store) ListUserObjects(collectionID int64, uri string) ([]UserObject, error) {
	rows, err := s.DB.Query(`SELECT user_id, etag, data FROM object_user_data WHERE collection_id = ? AND uri = ? ORDER BY user_id`, collectionID, uri)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UserObject
	for rows.Next() {
		var o UserObject
		if err := rows.Scan(&o.UserID, &o.ETag, &o.Data); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (s *Store) PutUserObject(collectionID int64, uri string, userID int64, etag string, data []byte) error {
	_, err := s.DB.Exec(`INSERT INTO object_user_data (collection_id, uri, user_id, etag, data) VALUES (?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE etag = VALUES(etag), data = VALUES(data)`, collectionID, uri, userID, etag, data)
	return err
}

func (s *Store) DeleteUserObjects(collectionID int64, uri string) error {
	_, err := s.DB.Exec(`DELETE FROM object_user_data WHERE collection_id = ? AND uri = ?`, collectionID, uri)
	return err
}

func (s *Store) NotifyChanges(collectionID, userID int64) (bool, bool, error) {
	var enabled bool
	err := s.DB.QueryRow(`SELECT enabled FROM collection_notify WHERE collection_id = ? AND user_id = ?`, collectionID, userID).Scan(&enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return false, true, nil
	}
	return err == nil, enabled, err
}

func (s *Store) SetNotifyChanges(collectionID, userID int64, enabled *bool) error {
	if enabled == nil {
		_, err := s.DB.Exec(`DELETE FROM collection_notify WHERE collection_id = ? AND user_id = ?`, collectionID, userID)
		return err
	}
	_, err := s.DB.Exec(`INSERT INTO collection_notify (collection_id, user_id, enabled) VALUES (?, ?, ?)
		ON DUPLICATE KEY UPDATE enabled = VALUES(enabled)`, collectionID, userID, *enabled)
	return err
}
