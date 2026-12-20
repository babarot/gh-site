// Package store keeps what gh-site read from GitHub in cache.db, so a page
// opens with what was read before while it is read again.
//
// Everything in it can be read from GitHub again, so a schema of another
// version is not migrated: the file is made anew.
package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite" // the database/sql driver

	"github.com/babarot/gh-site/internal/model"
)

// schemaVersion is the version of schema. A file of another version is
// removed and made anew.
const schemaVersion = 8

const schema = `
CREATE TABLE IF NOT EXISTS etags (
  url        TEXT PRIMARY KEY,
  etag       TEXT NOT NULL,
  body       BLOB NOT NULL,
  fetched_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS viewer (
  id         INTEGER PRIMARY KEY CHECK (id = 1),
  login      TEXT NOT NULL,
  name       TEXT NOT NULL,
  avatar_url TEXT NOT NULL,
  orgs       TEXT NOT NULL,
  fetched_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS items (
  id         TEXT PRIMARY KEY,
  repo       TEXT NOT NULL,
  number     INTEGER NOT NULL,
  pr         INTEGER NOT NULL,
  state      TEXT NOT NULL,
  draft      INTEGER NOT NULL,
  title      TEXT NOT NULL,
  author     TEXT NOT NULL,
  author_avatar TEXT NOT NULL,
  labels     TEXT NOT NULL,
  assignees  TEXT NOT NULL,
  comments   INTEGER NOT NULL,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  fetched_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS pr_status (
  id         TEXT PRIMARY KEY,
  checks     TEXT NOT NULL,
  review     TEXT NOT NULL,
  mergeable  TEXT NOT NULL,
  head_oid   TEXT NOT NULL,
  additions  INTEGER NOT NULL,
  deletions  INTEGER NOT NULL,
  fetched_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS list_pages (
  list       TEXT NOT NULL,
  page       INTEGER NOT NULL,
  after      TEXT NOT NULL,
  next       TEXT NOT NULL,
  total      INTEGER NOT NULL,
  fetched_at INTEGER NOT NULL,
  PRIMARY KEY (list, page)
);
CREATE TABLE IF NOT EXISTS repos (
  id          TEXT PRIMARY KEY,
  name        TEXT NOT NULL UNIQUE COLLATE NOCASE,
  description TEXT NOT NULL,
  private     INTEGER NOT NULL,
  archived    INTEGER NOT NULL,
  fork        INTEGER NOT NULL,
  pushed_at   INTEGER NOT NULL,
  gen         INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS repo_sync (
  id       INTEGER PRIMARY KEY CHECK (id = 1),
  gen      INTEGER NOT NULL,
  next     TEXT NOT NULL,
  done     INTEGER NOT NULL,
  total    INTEGER NOT NULL,
  started  INTEGER NOT NULL,
  finished INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS contributed (
  repo       TEXT PRIMARY KEY COLLATE NOCASE,
  fetched_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS cards (
  repo       TEXT PRIMARY KEY COLLATE NOCASE,
  found      INTEGER NOT NULL,
  issues     INTEGER NOT NULL,
  prs        INTEGER NOT NULL,
  items      INTEGER NOT NULL,
  fetched_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS details (
  key        TEXT PRIMARY KEY COLLATE NOCASE,
  updated_at INTEGER NOT NULL,
  fetched_at INTEGER NOT NULL,
  body       BLOB NOT NULL
);
CREATE TABLE IF NOT EXISTS diffs (
  pr         TEXT NOT NULL COLLATE NOCASE,
  base       TEXT NOT NULL,
  head       TEXT NOT NULL,
  files      BLOB NOT NULL,
  fetched_at INTEGER NOT NULL,
  PRIMARY KEY (pr, base, head)
);
CREATE TABLE IF NOT EXISTS diff_files (
  pr    TEXT NOT NULL COLLATE NOCASE,
  base  TEXT NOT NULL,
  head  TEXT NOT NULL,
  idx   INTEGER NOT NULL,
  patch BLOB NOT NULL,
  PRIMARY KEY (pr, base, head, idx)
);
CREATE TABLE IF NOT EXISTS list_members (
  list TEXT NOT NULL,
  pos  INTEGER NOT NULL,
  id   TEXT NOT NULL,
  PRIMARY KEY (list, pos)
);
`

// Store is cache.db.
type Store struct {
	db *sql.DB
}

// Open opens the cache at path, making it, or making it anew when its
// schema is of another version.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	s, version, err := open(path)
	if err != nil {
		return nil, err
	}
	if version != 0 && version != schemaVersion {
		s.db.Close()
		for _, p := range []string{path, path + "-wal", path + "-shm"} {
			if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, err
			}
		}
		if s, _, err = open(path); err != nil {
			return nil, err
		}
	}
	if _, err := s.db.Exec(schema); err != nil {
		s.db.Close()
		return nil, fmt.Errorf("apply the schema of %s: %w", path, err)
	}
	if _, err := s.db.Exec(fmt.Sprintf("PRAGMA user_version = %d", schemaVersion)); err != nil {
		s.db.Close()
		return nil, err
	}
	return s, nil
}

func open(path string) (*Store, int, error) {
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "journal_size_limit(67108864)")
	q.Set("_txlock", "immediate")
	db, err := sql.Open("sqlite", "file:"+path+"?"+q.Encode())
	if err != nil {
		return nil, 0, fmt.Errorf("open %s: %w", path, err)
	}
	// One connection: every query is short, and the server is the only
	// process that uses the file
	db.SetMaxOpenConns(1)
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		db.Close()
		return nil, 0, fmt.Errorf("open %s: %w", path, err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		db.Close()
		return nil, 0, err
	}
	return &Store{db: db}, version, nil
}

// Close closes the file.
func (s *Store) Close() error { return s.db.Close() }

// ETag is the response kept for url, by its ETag.
func (s *Store) ETag(url string) (etag string, body []byte, ok bool) {
	err := s.db.QueryRow(`SELECT etag, body FROM etags WHERE url = ?`, url).Scan(&etag, &body)
	return etag, body, err == nil
}

// PutETag keeps the response for url, with its ETag.
func (s *Store) PutETag(url, etag string, body []byte) error {
	_, err := s.db.Exec(`INSERT INTO etags (url, etag, body, fetched_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (url) DO UPDATE SET etag = excluded.etag, body = excluded.body, fetched_at = excluded.fetched_at`,
		url, etag, body, time.Now().Unix())
	return err
}

// Viewer is the viewer last read and when; ok is false when there is none.
func (s *Store) Viewer() (v model.Viewer, at time.Time, ok bool, err error) {
	var ts int64
	var orgs string
	err = s.db.QueryRow(`SELECT login, name, avatar_url, orgs, fetched_at FROM viewer WHERE id = 1`).Scan(&v.Login, &v.Name, &v.AvatarURL, &orgs, &ts)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Viewer{}, time.Time{}, false, nil
	}
	if err != nil {
		return model.Viewer{}, time.Time{}, false, err
	}
	if err := json.Unmarshal([]byte(orgs), &v.Orgs); err != nil {
		return model.Viewer{}, time.Time{}, false, err
	}
	return v, time.Unix(ts, 0), true, nil
}

// PutViewer keeps the viewer read at at.
func (s *Store) PutViewer(v model.Viewer, at time.Time) error {
	_, err := s.db.Exec(`INSERT INTO viewer (id, login, name, avatar_url, orgs, fetched_at) VALUES (1, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET login = excluded.login, name = excluded.name, avatar_url = excluded.avatar_url,
		orgs = excluded.orgs, fetched_at = excluded.fetched_at`,
		v.Login, v.Name, v.AvatarURL, jsonText(v.Orgs), at.Unix())
	return err
}
