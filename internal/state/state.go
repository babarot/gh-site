// Package state keeps what only this machine knows, in state.db: the
// favorite repositories and what was opened lately. Unlike cache.db it
// cannot be read from GitHub again, so its schema is migrated, never made
// anew.
package state

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite" // the database/sql driver
)

// migrations take the schema from version i to i+1. Add to the end; never
// change one that was released.
var migrations = []string{
	`CREATE TABLE favorites (
	  repo     TEXT PRIMARY KEY COLLATE NOCASE,
	  pos      INTEGER NOT NULL,
	  added_at INTEGER NOT NULL
	);
	CREATE TABLE recent (
	  kind      TEXT NOT NULL,
	  key       TEXT NOT NULL COLLATE NOCASE,
	  opened_at INTEGER NOT NULL,
	  PRIMARY KEY (kind, key)
	);`,
}

// ErrNewer is returned by Open for a state.db of a newer gh-site, which
// this one must not touch.
var ErrNewer = errors.New("state.db was written by a newer gh-site")

// keepRecent is how many of each kind of recently opened thing are kept.
const keepRecent = 50

// State is state.db.
type State struct {
	db *sql.DB
}

// Open opens state.db at path, making it or migrating it to this version.
func Open(path string) (*State, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "foreign_keys(1)")
	q.Set("_txlock", "immediate")
	db, err := sql.Open("sqlite", "file:"+path+"?"+q.Encode())
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	db.SetMaxOpenConns(1)
	s := &State{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// migrate runs the migrations the file has not had, each with the version
// it reaches, in one transaction.
func (s *State) migrate() error {
	var version int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version > len(migrations) {
		return fmt.Errorf("%w (schema %d; this one knows up to %d)", ErrNewer, version, len(migrations))
	}
	for i := version; i < len(migrations); i++ {
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(migrations[i]); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("migrate to schema %d: %w", i+1, err)
		}
		if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", i+1)); err != nil {
			_ = tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// Close closes the file.
func (s *State) Close() error { return s.db.Close() }

// Favorites are the favorite repositories, owner/name, in the user's order.
func (s *State) Favorites() ([]string, error) {
	rows, err := s.db.Query(`SELECT repo FROM favorites ORDER BY pos, added_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var r string
		if err := rows.Scan(&r); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// AddFavorite puts repo last among the favorites, unless it is one.
func (s *State) AddFavorite(repo string) error {
	_, err := s.db.Exec(`INSERT INTO favorites (repo, pos, added_at)
		VALUES (?, (SELECT COALESCE(MAX(pos), -1) + 1 FROM favorites), ?)
		ON CONFLICT (repo) DO NOTHING`, repo, time.Now().Unix())
	return err
}

// RemoveFavorite takes repo from the favorites.
func (s *State) RemoveFavorite(repo string) error {
	_, err := s.db.Exec(`DELETE FROM favorites WHERE repo = ?`, repo)
	return err
}

// OrderFavorites puts the favorites in order. A favorite order leaves out
// keeps its place after them, and a repository in order that is not a
// favorite is ignored: another page may have changed them meanwhile.
func (s *State) OrderFavorites(order []string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`UPDATE favorites SET pos = pos + ?`, len(order)); err != nil {
		return err
	}
	for i, r := range order {
		if _, err := tx.Exec(`UPDATE favorites SET pos = ? WHERE repo = ?`, i, r); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Kinds of things opened.
const (
	RecentRepo = "repo"
)

// Opened notes that key, of kind, was opened at at.
func (s *State) Opened(kind, key string, at time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`INSERT INTO recent (kind, key, opened_at) VALUES (?, ?, ?)
		ON CONFLICT (kind, key) DO UPDATE SET key = excluded.key, opened_at = excluded.opened_at`, kind, key, at.Unix()); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM recent WHERE kind = ? AND key NOT IN
		(SELECT key FROM recent WHERE kind = ? ORDER BY opened_at DESC LIMIT ?)`, kind, kind, keepRecent); err != nil {
		return err
	}
	return tx.Commit()
}

// Recent are the keys of kind opened lately, the latest first, at most n.
func (s *State) Recent(kind string, n int) ([]string, error) {
	rows, err := s.db.Query(`SELECT key FROM recent WHERE kind = ? ORDER BY opened_at DESC, rowid DESC LIMIT ?`, kind, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}
