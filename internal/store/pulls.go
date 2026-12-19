package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/babarot/gh-site/internal/model"
)

// DiffTTL is how long a diff is kept, and DiffHeads how many heads of a
// pull request. One gone is read again from GitHub by its commits, the
// same.
const (
	DiffTTL   = 7 * 24 * time.Hour
	DiffHeads = 3
)

// threadsKey names the review threads of a pull request in details.
func threadsKey(key string) string { return key + "/threads" }

// detail reads what is kept for key in details into v.
func (s *Store) detail(key string, v any) (at time.Time, ok bool, err error) {
	var body []byte
	var ts int64
	err = s.db.QueryRow(`SELECT body, fetched_at FROM details WHERE key = ?`, key).Scan(&body, &ts)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	if err := json.Unmarshal(body, v); err != nil {
		return time.Time{}, false, err
	}
	return time.Unix(ts, 0), true, nil
}

func (s *Store) putDetail(key string, updated, at time.Time, v any) error {
	body, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO details (key, updated_at, fetched_at, body) VALUES (?, ?, ?, ?)
		ON CONFLICT (key) DO UPDATE SET updated_at = excluded.updated_at, fetched_at = excluded.fetched_at, body = excluded.body`,
		key, updated.Unix(), at.Unix(), body)
	return err
}

// Pull is the pull request kept for key (IssueKey), and when it was read.
func (s *Store) Pull(key string) (p model.Pull, at time.Time, ok bool, err error) {
	at, ok, err = s.detail(key, &p)
	return p, at, ok, err
}

// PutPull keeps a pull request read at at.
func (s *Store) PutPull(p model.Pull, at time.Time) error {
	return s.putDetail(IssueKey(p.Repo, p.Number), p.UpdatedAt, at, p)
}

type threads struct {
	Threads []model.Thread
	Total   int
}

// Threads are the review threads kept for the pull request key, and when
// they were read.
func (s *Store) Threads(key string) (ts []model.Thread, total int, at time.Time, ok bool, err error) {
	var t threads
	at, ok, err = s.detail(threadsKey(key), &t)
	return t.Threads, t.Total, at, ok, err
}

// PutThreads keeps the review threads of the pull request key, read at at.
func (s *Store) PutThreads(key string, ts []model.Thread, total int, at time.Time) error {
	return s.putDetail(threadsKey(key), at, at, threads{Threads: ts, Total: total})
}

// Diff is the diff kept of the pull request key between the commits base
// and head, without its hunks.
func (s *Store) Diff(key, base, head string) (d model.Diff, ok bool, err error) {
	var files []byte
	err = s.db.QueryRow(`SELECT files FROM diffs WHERE pr = ? AND base = ? AND head = ?`, key, base, head).Scan(&files)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Diff{}, false, nil
	}
	if err != nil {
		return model.Diff{}, false, err
	}
	d.Base, d.Head = base, head
	if err := json.Unmarshal(files, &d.Files); err != nil {
		return model.Diff{}, false, err
	}
	return d, true, nil
}

// DiffPatch is the part of the diff kept of the pull request key between
// base and head for its file i.
func (s *Store) DiffPatch(key, base, head string, i int) (patch []byte, ok bool, err error) {
	err = s.db.QueryRow(`SELECT patch FROM diff_files WHERE pr = ? AND base = ? AND head = ? AND idx = ?`, key, base, head, i).Scan(&patch)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	return patch, err == nil, err
}

// PutDiff keeps the diff of the pull request key between d.Base and
// d.Head, with each file's part, read at at. Of its other diffs, all but
// the latest DiffHeads-1 are let go, and so are diffs older than DiffTTL.
func (s *Store) PutDiff(key string, d model.Diff, patches [][]byte, at time.Time) error {
	files := d.Files
	if files == nil {
		files = []model.DiffFile{}
	}
	meta, err := json.Marshal(files)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	old := at.Add(-DiffTTL).Unix()
	this := `pr = ?1 AND base = ?5 AND head = ?3`
	gone := `SELECT pr, base, head FROM diffs WHERE fetched_at < ?2
		UNION ALL SELECT pr, base, head FROM (SELECT pr, base, head FROM diffs WHERE pr = ?1 AND NOT (` + this + `)
			ORDER BY fetched_at DESC, rowid DESC LIMIT -1 OFFSET ?4)
		UNION ALL SELECT pr, base, head FROM diffs WHERE ` + this
	for _, q := range []string{
		`DELETE FROM diff_files WHERE (pr, base, head) IN (` + gone + `)`,
		`DELETE FROM diffs WHERE (pr, base, head) IN (` + gone + `)`,
	} {
		if _, err := tx.Exec(q, key, old, d.Head, DiffHeads-1, d.Base); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`INSERT INTO diffs (pr, base, head, files, fetched_at) VALUES (?, ?, ?, ?, ?)`, key, d.Base, d.Head, meta, at.Unix()); err != nil {
		return err
	}
	for i, p := range patches {
		if _, err := tx.Exec(`INSERT INTO diff_files (pr, base, head, idx, patch) VALUES (?, ?, ?, ?, ?)`, key, d.Base, d.Head, i, p); err != nil {
			return err
		}
	}
	return tx.Commit()
}
