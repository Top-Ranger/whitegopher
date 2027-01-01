package store

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/Top-Ranger/whitegopher/internal/icaltime"
	"github.com/Top-Ranger/whitegopher/internal/index"
)

const (
	timeIndexReindexBatchSize    = 50
	timeIndexReindexBatchDelay   = 25 * time.Millisecond
	timeIndexReindexPassInterval = time.Minute
)

type timeIndexReindexRow struct {
	id         int64
	data       []byte
	version    int
	kind       string
	special    string
	components string
}

func (s *Store) ReindexTimeIndexBatch(ctx context.Context, afterID int64, limit int) (lastID int64, processed int, err error) {
	if limit <= 0 {
		return afterID, 0, fmt.Errorf("store: invalid time-index reindex batch size %d", limit)
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT o.id, o.data, o.time_index_version, c.kind, c.special, c.components
		FROM objects o JOIN collections c ON c.id = o.collection_id
		WHERE o.time_index_version < ? AND o.id > ?
		ORDER BY o.id LIMIT ?`, icaltime.CurrentIndexVersion, afterID, limit)
	if err != nil {
		return afterID, 0, err
	}
	var batch []timeIndexReindexRow
	for rows.Next() {
		var row timeIndexReindexRow
		if err := rows.Scan(&row.id, &row.data, &row.version, &row.kind, &row.special, &row.components); err != nil {
			rows.Close()
			return afterID, 0, err
		}
		batch = append(batch, row)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return afterID, 0, err
	}
	if err := rows.Close(); err != nil {
		return afterID, 0, err
	}

	lastID = afterID
	for _, row := range batch {
		if err := ctx.Err(); err != nil {
			return lastID, processed, err
		}
		first, last, ok := timeIndexReindexMetadata(row)
		if ok {
			_, err = s.DB.ExecContext(ctx, `UPDATE objects
				SET first_occ = ?, last_occ = ?, time_index_version = ?
				WHERE id = ? AND time_index_version = ?`,
				first, last, icaltime.CurrentIndexVersion, row.id, row.version)
			if err != nil {
				return lastID, processed, err
			}
		}
		lastID = row.id
		processed++
	}
	return lastID, processed, nil
}

func (s *Store) RunTimeIndexReindexer(ctx context.Context) {
	for {
		if err := s.reindexTimeIndexPass(ctx); err != nil && ctx.Err() == nil {
			slog.Error("reindex occurrence indexes", "err", err)
		}
		if err := waitTimeIndexReindex(ctx, timeIndexReindexPassInterval); err != nil {
			return
		}
	}
}

func (s *Store) reindexTimeIndexPass(ctx context.Context) error {
	var afterID int64
	for {
		lastID, processed, err := s.ReindexTimeIndexBatch(ctx, afterID, timeIndexReindexBatchSize)
		if err != nil {
			return err
		}
		if processed < timeIndexReindexBatchSize {
			return nil
		}
		afterID = lastID
		if err := waitTimeIndexReindex(ctx, timeIndexReindexBatchDelay); err != nil {
			return err
		}
	}
}

func waitTimeIndexReindex(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func timeIndexReindexMetadata(row timeIndexReindexRow) (first, last sql.NullInt64, ok bool) {
	if row.kind != KindCalendar || row.special == SpecialNotification {
		return first, last, true
	}
	parsed, bad := index.Calendar(row.data, strings.Split(row.components, ","))
	if bad != "" {
		return first, last, false
	}
	return parsed.First, parsed.Last, true
}
