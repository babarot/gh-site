// Package state keeps what only this machine knows, in state.db: the
// favorite repositories, what was opened lately, and the conversations
// with an AI. Unlike cache.db it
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
	`CREATE TABLE conversations (
	  id         TEXT PRIMARY KEY,
	  agent      TEXT NOT NULL,
	  session    TEXT NOT NULL DEFAULT '',
	  repo       TEXT NOT NULL DEFAULT '',
	  title      TEXT NOT NULL,
	  created_at INTEGER NOT NULL,
	  updated_at INTEGER NOT NULL
	);
	CREATE INDEX conversations_updated ON conversations (updated_at);
	CREATE TABLE turns (
	  conversation TEXT NOT NULL REFERENCES conversations (id) ON DELETE CASCADE,
	  seq          INTEGER NOT NULL,
	  body         TEXT NOT NULL,
	  PRIMARY KEY (conversation, seq)
	);`,
	`ALTER TABLE conversations ADD COLUMN level TEXT NOT NULL DEFAULT 'restricted';
	CREATE TABLE trusted_repos (
	  repo       TEXT PRIMARY KEY COLLATE NOCASE,
	  level      TEXT NOT NULL,
	  created_at INTEGER NOT NULL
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

// Conversation is a conversation with an AI, without its turns.
type Conversation struct {
	ID, Agent string
	// Session is the CLI's session it goes on in.
	Session string
	// Repo is the repository it is about; empty for one about everything.
	Repo  string
	Title string
	// Level is how much the CLI may do: restricted, read or terminal.
	Level            string
	Created, Updated time.Time
}

// PutConversation keeps c, in place of the one of its ID.
func (s *State) PutConversation(c Conversation) error {
	level := c.Level
	if level == "" {
		level = "restricted"
	}
	// a conversation's level is what it was started with, and stays
	_, err := s.db.Exec(`INSERT INTO conversations (id, agent, session, repo, title, level, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET agent = excluded.agent, session = excluded.session, repo = excluded.repo,
		  title = excluded.title, updated_at = excluded.updated_at`,
		c.ID, c.Agent, c.Session, c.Repo, c.Title, level, c.Created.UnixMilli(), c.Updated.UnixMilli())
	return err
}

// ErrNoConversation is returned for a conversation that is not kept.
var ErrNoConversation = errors.New("no such conversation")

// GetConversation is the conversation id.
func (s *State) GetConversation(id string) (Conversation, error) {
	cs, err := s.conversations(`WHERE id = ?`, id)
	if err != nil {
		return Conversation{}, err
	}
	if len(cs) == 0 {
		return Conversation{}, ErrNoConversation
	}
	return cs[0], nil
}

// Conversations are the latest n conversations, the last talked in first.
func (s *State) Conversations(n int) ([]Conversation, error) {
	return s.conversations(`ORDER BY updated_at DESC LIMIT ?`, n)
}

func (s *State) conversations(where string, args ...any) ([]Conversation, error) {
	rows, err := s.db.Query(`SELECT id, agent, session, repo, title, level, created_at, updated_at FROM conversations `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Conversation{}
	for rows.Next() {
		var c Conversation
		var created, updated int64
		if err := rows.Scan(&c.ID, &c.Agent, &c.Session, &c.Repo, &c.Title, &c.Level, &created, &updated); err != nil {
			return nil, err
		}
		c.Created, c.Updated = time.UnixMilli(created), time.UnixMilli(updated)
		out = append(out, c)
	}
	return out, rows.Err()
}

// Trust is a repository the user trusts an AI's CLI with, up to a level.
type Trust struct {
	Repo    string
	Level   string
	Created time.Time
}

// PutTrust trusts repo up to level, in place of what it was trusted with.
func (s *State) PutTrust(t Trust) error {
	_, err := s.db.Exec(`INSERT INTO trusted_repos (repo, level, created_at) VALUES (?, ?, ?)
		ON CONFLICT (repo) DO UPDATE SET level = excluded.level, created_at = excluded.created_at`, t.Repo, t.Level, t.Created.UnixMilli())
	return err
}

// DeleteTrust stops trusting repo.
func (s *State) DeleteTrust(repo string) error {
	_, err := s.db.Exec(`DELETE FROM trusted_repos WHERE repo = ?`, repo)
	return err
}

// Trusted are the repositories trusted, by name.
func (s *State) Trusted() ([]Trust, error) {
	rows, err := s.db.Query(`SELECT repo, level, created_at FROM trusted_repos ORDER BY repo`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Trust{}
	for rows.Next() {
		var t Trust
		var created int64
		if err := rows.Scan(&t.Repo, &t.Level, &created); err != nil {
			return nil, err
		}
		t.Created = time.UnixMilli(created)
		out = append(out, t)
	}
	return out, rows.Err()
}

// TrustOf is what repo is trusted with; empty Level when it is not.
func (s *State) TrustOf(repo string) (Trust, error) {
	var t Trust
	var created int64
	err := s.db.QueryRow(`SELECT repo, level, created_at FROM trusted_repos WHERE repo = ?`, repo).Scan(&t.Repo, &t.Level, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return Trust{Repo: repo}, nil
	}
	t.Created = time.UnixMilli(created)
	return t, err
}

// DeleteConversation forgets the conversation id and its turns.
func (s *State) DeleteConversation(id string) error {
	_, err := s.db.Exec(`DELETE FROM conversations WHERE id = ?`, id)
	return err
}

// PutTurn keeps the turn seq of the conversation, body as its caller made
// it, in place of the one there.
func (s *State) PutTurn(conversation string, seq int, body []byte) error {
	_, err := s.db.Exec(`INSERT INTO turns (conversation, seq, body) VALUES (?, ?, ?)
		ON CONFLICT (conversation, seq) DO UPDATE SET body = excluded.body`, conversation, seq, string(body))
	return err
}

// Turns are the bodies of the conversation's turns, in order.
func (s *State) Turns(conversation string) ([][]byte, error) {
	rows, err := s.db.Query(`SELECT body FROM turns WHERE conversation = ? ORDER BY seq`, conversation)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out [][]byte
	for rows.Next() {
		var b string
		if err := rows.Scan(&b); err != nil {
			return nil, err
		}
		out = append(out, []byte(b))
	}
	return out, rows.Err()
}
