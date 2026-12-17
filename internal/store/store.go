// Package store is the persistence layer, backed by MySQL/MariaDB (pure Go,
// no cgo).
//
// # Lock ordering (deadlock avoidance)
//
// Write transactions that touch objects must take row locks in one global
// order: collections -> objects -> changes. Concretely: lock the
// collections row first (SELECT ... FOR UPDATE), then the objects row, and
// only then write objects/changes. Every INSERT into objects or changes
// takes the FK shared lock on the collections row, so a transaction that
// locks an objects row first can deadlock against another that holds the
// collections row exclusively (error 1213, seen as HTTP 500). Keeping one
// order removes the cycle; retryDeadlock additionally retries the rare
// residual deadlock a bounded number of times. When adding a new write path,
// follow the same order and prefer locking the parent row first.
package store

import (
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"sort"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

var ErrNotFound = errors.New("store: not found")

// forUpdate is appended to SELECTs inside write transactions to lock rows.
// Take locks in the order collections -> objects -> changes (see the package
// doc); the collections row must be locked first.
const forUpdate = " FOR UPDATE"

func isUnique(err error) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && me.Number == 1062
}

// deadlockRetries bounds how often a transaction is retried after an InnoDB
// deadlock or lock wait timeout; one that persists beyond this many retries
// is returned as an error instead of looping forever.
const deadlockRetries = 5

// isDeadlock reports whether err is an InnoDB deadlock (1213) or lock wait
// timeout (1205). Both roll the transaction back, so retrying is safe.
func isDeadlock(err error) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && (me.Number == 1213 || me.Number == 1205)
}

// retryDeadlock runs fn, retrying with a short jittered backoff while it fails
// with a deadlock or lock wait timeout, and giving up after deadlockRetries
// attempts.
func retryDeadlock(fn func() error) error {
	for attempt := 0; ; attempt++ {
		err := fn()
		if err == nil || !isDeadlock(err) {
			return err
		}
		if attempt >= deadlockRetries {
			return err
		}
		time.Sleep(time.Duration(10*(attempt+1))*time.Millisecond + time.Duration(rand.IntN(10))*time.Millisecond)
	}
}

type Store struct {
	DB *sql.DB
}

// Open opens (and migrates) the database named by a go-sql-driver DSN such
// as "user:pass@tcp(127.0.0.1:3306)/whitegopher". The database must exist.
func Open(dsn string) (*Store, error) {
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		return nil, fmt.Errorf("mysql dsn: %w", err)
	}
	// Case-sensitive comparisons for usernames, slugs and URIs.
	cfg.Collation = "utf8mb4_bin"
	cfg.MultiStatements = false
	cfg.ParseTime = false
	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		return nil, err
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(20)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("mysql: %w", err)
	}
	s := &Store{DB: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.DB.Close() }

func (s *Store) migrate() error {
	if _, err := s.DB.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (name VARCHAR(255) NOT NULL PRIMARY KEY)`); err != nil {
		return err
	}
	const dir = "migrations"
	entries, err := fs.ReadDir(migrationFS, dir)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	for _, name := range names {
		var done int
		if err := s.DB.QueryRow(`SELECT count(*) FROM schema_migrations WHERE name = ?`, name).Scan(&done); err != nil {
			return err
		}
		if done > 0 {
			continue
		}
		body, err := migrationFS.ReadFile(dir + "/" + name)
		if err != nil {
			return err
		}
		// MySQL commits DDL implicitly, so a transaction gives no atomicity
		// there; the migration is recorded only after all statements ran.
		tx, err := s.DB.Begin()
		if err != nil {
			return err
		}
		for _, stmt := range splitStatements(string(body)) {
			if _, err := tx.Exec(stmt); err != nil {
				tx.Rollback()
				return fmt.Errorf("migration %s: %w", name, err)
			}
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations (name) VALUES (?)`, name); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// splitStatements splits a migration file into statements. Statements end
// with ";" at the end of a line; "--" comment lines are dropped.
func splitStatements(src string) []string {
	var out []string
	var cur strings.Builder
	for _, line := range strings.Split(src, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "--") {
			continue
		}
		cur.WriteString(line + "\n")
		if strings.HasSuffix(strings.TrimSpace(line), ";") {
			out = append(out, strings.TrimSpace(cur.String()))
			cur.Reset()
		}
	}
	if rest := strings.TrimSpace(cur.String()); rest != "" {
		out = append(out, rest)
	}
	return out
}
