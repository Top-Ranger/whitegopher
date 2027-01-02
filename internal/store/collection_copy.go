package store

import (
	"database/sql"
	"errors"
	"sort"

	"github.com/Top-Ranger/whitegopher/internal/icaltime"
)

var ErrQuota = errors.New("store: quota exceeded")
var ErrInvalidCollection = errors.New("store: invalid collection copy/move")

type CollectionCopyMoveOptions struct {
	DestinationSlug string
	Move            bool
	Depth           string
	Overwrite       bool
	QuotaBytes      int64
	IfScheduleTag   func(string) bool
	NewScheduleTag  func() (string, error)
}

type collectionObjectState struct {
	uri         string
	scheduleTag string
	size        int64
}

func (s *Store) CopyMoveCollection(src Collection, opts CollectionCopyMoveOptions) (created bool, err error) {
	err = retryDeadlock(func() error {
		var e error
		created, e = s.copyMoveCollection(src, opts)
		return e
	})
	return created, err
}

func (s *Store) copyMoveCollection(src Collection, opts CollectionCopyMoveOptions) (bool, error) {
	if src.Special != "" || src.Slug == opts.DestinationSlug {
		return false, ErrInvalidCollection
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()

	slugs := []string{src.Slug, opts.DestinationSlug}
	sort.Strings(slugs)
	locked := make(map[string]Collection, 2)
	order := make([]Collection, 0, 2)
	for _, slug := range slugs {
		c, err := scanCollection(tx.QueryRow(`SELECT `+collCols+` FROM collections WHERE owner_id = ? AND kind = ? AND slug = ?`+forUpdate, src.OwnerID, src.Kind, slug))
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return false, err
		}
		locked[slug] = c
		order = append(order, c)
	}
	source, ok := locked[src.Slug]
	if !ok || source.ID != src.ID {
		return false, ErrNotFound
	}
	if source.Special != "" {
		return false, ErrInvalidCollection
	}
	destination, destinationExists := locked[opts.DestinationSlug]
	if destinationExists && destination.Special != "" {
		return false, ErrInvalidCollection
	}
	var shareID int64
	err = tx.QueryRow(`SELECT id FROM collection_shares WHERE user_id = ? AND kind = ? AND slug = ?`+forUpdate, src.OwnerID, src.Kind, opts.DestinationSlug).Scan(&shareID)
	if err == nil {
		return false, ErrExists
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if destinationExists && !opts.Overwrite {
		return false, ErrPrecondition
	}

	copyMembers := opts.Move || opts.Depth != "0"
	objects := make(map[int64][]collectionObjectState, len(order))
	for _, c := range order {
		if c.ID == source.ID && !copyMembers {
			continue
		}
		rows, err := tx.Query(`SELECT uri, schedule_tag, length(data) FROM objects WHERE collection_id = ? ORDER BY uri`+forUpdate, c.ID)
		if err != nil {
			return false, err
		}
		var states []collectionObjectState
		for rows.Next() {
			var state collectionObjectState
			if err := rows.Scan(&state.uri, &state.scheduleTag, &state.size); err != nil {
				rows.Close()
				return false, err
			}
			states = append(states, state)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return false, err
		}
		rows.Close()
		objects[c.ID] = states
	}
	sourceObjects := objects[source.ID]
	if opts.IfScheduleTag != nil {
		for _, object := range sourceObjects {
			if !opts.IfScheduleTag(object.scheduleTag) {
				return false, ErrPrecondition
			}
		}
	}

	var sourceSize, destinationSize int64
	for _, object := range sourceObjects {
		sourceSize += object.size
	}
	if destinationExists {
		for _, object := range objects[destination.ID] {
			destinationSize += object.size
		}
	}
	if !opts.Move && opts.QuotaBytes > 0 {
		var used int64
		if err := tx.QueryRow(`SELECT COALESCE(SUM(LENGTH(o.data)), 0) FROM objects o JOIN collections c ON c.id = o.collection_id WHERE c.owner_id = ?`, src.OwnerID).Scan(&used); err != nil {
			return false, err
		}
		if used+sourceSize-destinationSize > opts.QuotaBytes {
			return false, ErrQuota
		}
	}

	freshTag := func(old string) (string, error) {
		if old == "" {
			return "", nil
		}
		if opts.NewScheduleTag == nil {
			return "", errors.New("store: missing schedule tag generator")
		}
		return opts.NewScheduleTag()
	}
	if destinationExists {
		if _, err := tx.Exec(`DELETE FROM collections WHERE id = ?`, destination.ID); err != nil {
			return false, err
		}
	}

	if opts.Move {
		for _, object := range sourceObjects {
			tag, err := freshTag(object.scheduleTag)
			if err != nil {
				return false, err
			}
			if tag != "" {
				if _, err := tx.Exec(`UPDATE objects SET schedule_tag = ? WHERE collection_id = ? AND uri = ?`, tag, source.ID, object.uri); err != nil {
					return false, err
				}
			}
		}
		if _, err := tx.Exec(`UPDATE collections SET slug = ? WHERE id = ?`, opts.DestinationSlug, source.ID); isUnique(err) {
			return false, ErrExists
		} else if err != nil {
			return false, err
		}
		if source.Kind == KindCalendar {
			if _, err := tx.Exec(`UPDATE users SET default_calendar = ? WHERE id = ? AND default_calendar = ?`, opts.DestinationSlug, src.OwnerID, src.Slug); err != nil {
				return false, err
			}
		}
		if _, err := tx.Exec(`DELETE FROM public_cache WHERE collection_id = ?`, source.ID); err != nil {
			return false, err
		}
		return !destinationExists, tx.Commit()
	}

	res, err := tx.Exec(`INSERT INTO collections (owner_id, kind, slug, display_name, description, color, sort_order, components, timezone, special, transparent)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		source.OwnerID, source.Kind, opts.DestinationSlug, source.DisplayName, source.Description, source.Color, source.SortOrder, source.Components, source.Timezone, source.Special, source.Transparent)
	if isUnique(err) {
		return false, ErrExists
	}
	if err != nil {
		return false, err
	}
	newID, err := res.LastInsertId()
	if err != nil {
		return false, err
	}
	for _, object := range sourceObjects {
		tag, err := freshTag(object.scheduleTag)
		if err != nil {
			return false, err
		}
		if _, err := tx.Exec(`INSERT INTO objects (collection_id, uri, uid, etag, data, component, first_occ, last_occ, time_index_version, schedule_tag)
			SELECT ?, uri, uid, etag, data, component,
				IF(time_index_version = ?, first_occ, NULL), IF(time_index_version = ?, last_occ, NULL), ?, ?
			FROM objects WHERE collection_id = ? AND uri = ?`,
			newID, icaltime.CurrentIndexVersion, icaltime.CurrentIndexVersion, icaltime.CurrentIndexVersion, tag, source.ID, object.uri); err != nil {
			return false, err
		}
		if _, err := tx.Exec(`INSERT INTO changes (collection_id, uri, deleted) VALUES (?, ?, 0)`, newID, object.uri); err != nil {
			return false, err
		}
	}
	return !destinationExists, tx.Commit()
}
