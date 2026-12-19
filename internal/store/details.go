package store

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/babarot/gh-site/internal/model"
)

// IssueKey names an issue in details: owner/name#number.
func IssueKey(repo string, number int) string {
	return fmt.Sprintf("%s#%d", repo, number)
}

// Issue is the issue kept for key, and when it was read; ok is false when
// none is.
func (s *Store) Issue(key string) (is model.Issue, at time.Time, ok bool, err error) {
	var body []byte
	var ts int64
	err = s.db.QueryRow(`SELECT body, fetched_at FROM details WHERE key = ?`, key).Scan(&body, &ts)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Issue{}, time.Time{}, false, nil
	}
	if err != nil {
		return model.Issue{}, time.Time{}, false, err
	}
	if err := json.Unmarshal(body, &is); err != nil {
		return model.Issue{}, time.Time{}, false, err
	}
	return is, time.Unix(ts, 0), true, nil
}

// PutIssue keeps an issue read at at, and says whether it differs from the
// one kept.
func (s *Store) PutIssue(is model.Issue, at time.Time) (changed bool, err error) {
	body, err := json.Marshal(is)
	if err != nil {
		return false, err
	}
	key := IssueKey(is.Repo, is.Number)
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	var was []byte
	err = tx.QueryRow(`SELECT body FROM details WHERE key = ?`, key).Scan(&was)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if _, err := tx.Exec(`INSERT INTO details (key, updated_at, fetched_at, body) VALUES (?, ?, ?, ?)
		ON CONFLICT (key) DO UPDATE SET updated_at = excluded.updated_at, fetched_at = excluded.fetched_at, body = excluded.body`,
		key, is.UpdatedAt.Unix(), at.Unix(), body); err != nil {
		return false, err
	}
	return !bytes.Equal(was, body), tx.Commit()
}

// PutItem keeps what a write answered of an item that lists hold, and
// returns the lists that hold it. An item no list holds is not kept.
func (s *Store) PutItem(it model.Item) (lists []string, err error) {
	res, err := s.db.Exec(`UPDATE items SET state = ?, draft = ?, title = ?, labels = ?, assignees = ?, comments = ?, updated_at = ?
		WHERE id = ? AND updated_at <= ?`,
		it.State, it.Draft, it.Title, jsonText(it.Labels), jsonText(it.Assignees), it.Comments, it.UpdatedAt.Unix(), it.ID, it.UpdatedAt.Unix())
	if err != nil {
		return nil, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT DISTINCT list FROM list_members WHERE id = ? ORDER BY list`, it.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var l string
		if err := rows.Scan(&l); err != nil {
			return nil, err
		}
		lists = append(lists, l)
	}
	return lists, rows.Err()
}
