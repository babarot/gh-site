package store

import (
	"database/sql"
	"errors"
	"time"

	"github.com/babarot/gh-site/internal/model"
)

// RepoSync is how far reading the repository list has gone. Each full read
// has its own generation: rows another one wrote are gone from GitHub once
// this one is done.
type RepoSync struct {
	Gen int
	// Next is the cursor of the next page to read; empty when done.
	Next string
	// Done is how many were read, of Total.
	Done, Total int
	// Started and Finished are when the read began and ended; Finished is
	// zero while it runs.
	Started, Finished time.Time
}

// RepoSync is the last read of the repository list; ok is false before
// any.
func (s *Store) RepoSync() (r RepoSync, ok bool, err error) {
	var started, finished int64
	err = s.db.QueryRow(`SELECT gen, next, done, total, started, finished FROM repo_sync WHERE id = 1`).
		Scan(&r.Gen, &r.Next, &r.Done, &r.Total, &started, &finished)
	if errors.Is(err, sql.ErrNoRows) {
		return RepoSync{}, false, nil
	}
	if err != nil {
		return RepoSync{}, false, err
	}
	r.Started = time.Unix(started, 0)
	if finished != 0 {
		r.Finished = time.Unix(finished, 0)
	}
	return r, true, nil
}

func unix(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

// PutRepos keeps a page of repositories read in r's generation, and how far
// the read has gone. When r is finished, the repositories no read of it
// found are removed.
func (s *Store) PutRepos(r RepoSync, repos []model.Repo) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, p := range repos {
		// A repository renamed keeps its ID; one deleted and made again
		// under the same name has another
		if _, err := tx.Exec(`DELETE FROM repos WHERE name = ? AND id <> ?`, p.Name, p.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO repos (id, name, description, private, archived, fork, pushed_at, gen) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (id) DO UPDATE SET name = excluded.name, description = excluded.description, private = excluded.private,
			archived = excluded.archived, fork = excluded.fork, pushed_at = excluded.pushed_at, gen = excluded.gen`,
			p.ID, p.Name, p.Description, p.Private, p.Archived, p.Fork, unix(p.PushedAt), r.Gen); err != nil {
			return err
		}
	}
	if !r.Finished.IsZero() {
		if _, err := tx.Exec(`DELETE FROM repos WHERE gen <> ?`, r.Gen); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`INSERT INTO repo_sync (id, gen, next, done, total, started, finished) VALUES (1, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET gen = excluded.gen, next = excluded.next, done = excluded.done, total = excluded.total,
		started = excluded.started, finished = excluded.finished`,
		r.Gen, r.Next, r.Done, r.Total, unix(r.Started), unix(r.Finished)); err != nil {
		return err
	}
	return tx.Commit()
}

// Repos are all the repositories kept, the latest pushed first.
func (s *Store) Repos() ([]model.Repo, error) {
	rows, err := s.db.Query(`SELECT id, name, description, private, archived, fork, pushed_at FROM repos ORDER BY pushed_at DESC, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Repo
	for rows.Next() {
		var r model.Repo
		var pushed int64
		if err := rows.Scan(&r.ID, &r.Name, &r.Description, &r.Private, &r.Archived, &r.Fork, &pushed); err != nil {
			return nil, err
		}
		if pushed != 0 {
			r.PushedAt = time.Unix(pushed, 0).UTC()
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ItemRepos are the repositories of the items kept, the latest updated
// first: those whose issues and pull requests the user's lists hold.
func (s *Store) ItemRepos() ([]string, error) {
	rows, err := s.db.Query(`SELECT repo FROM items GROUP BY repo ORDER BY MAX(updated_at) DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var r string
		if err := rows.Scan(&r); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Contributed are the repositories the user committed to in the last year,
// as last read, and when; ok is false before they were read.
func (s *Store) Contributed() (repos []string, at time.Time, ok bool, err error) {
	rows, err := s.db.Query(`SELECT repo, fetched_at FROM contributed ORDER BY rowid`)
	if err != nil {
		return nil, time.Time{}, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var r string
		var ts int64
		if err := rows.Scan(&r, &ts); err != nil {
			return nil, time.Time{}, false, err
		}
		at, ok = time.Unix(ts, 0), true
		if r != "" {
			repos = append(repos, r)
		}
	}
	return repos, at, ok, rows.Err()
}

// PutContributed keeps the repositories the user committed to, read at at.
func (s *Store) PutContributed(repos []string, at time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`DELETE FROM contributed`); err != nil {
		return err
	}
	for _, r := range repos {
		if _, err := tx.Exec(`INSERT INTO contributed (repo, fetched_at) VALUES (?, ?) ON CONFLICT (repo) DO NOTHING`, r, at.Unix()); err != nil {
			return err
		}
	}
	// An empty list is kept too, as having been read
	if len(repos) == 0 {
		if _, err := tx.Exec(`INSERT INTO contributed (repo, fetched_at) VALUES ('', ?)`, at.Unix()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Card is a home card as kept.
type Card struct {
	Repo        string
	Found       bool
	Issues, PRs int
	Items       []model.Item
	// Asked is how many items were asked for when it was read.
	Asked     int
	FetchedAt time.Time
}

func cardList(repo string) string { return "card " + repo }

// Cards are the cards kept for repos, by owner/name as asked.
func (s *Store) Cards(repos []string) (map[string]Card, error) {
	out := map[string]Card{}
	for _, r := range repos {
		var c Card
		var ts int64
		err := s.db.QueryRow(`SELECT repo, found, issues, prs, items, fetched_at FROM cards WHERE repo = ?`, r).
			Scan(&c.Repo, &c.Found, &c.Issues, &c.PRs, &c.Asked, &ts)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		c.Repo, c.FetchedAt = r, time.Unix(ts, 0)
		ms, err := s.ListMembers(cardList(r))
		if err != nil {
			return nil, err
		}
		for _, m := range ms {
			c.Items = append(c.Items, m.Item)
		}
		out[r] = c
	}
	return out, nil
}

// PutCard keeps a card read at c.FetchedAt. It returns whether its items
// are new or changed.
func (s *Store) PutCard(c Card) (changed bool, err error) {
	var was Card
	err = s.db.QueryRow(`SELECT found, issues, prs FROM cards WHERE repo = ?`, c.Repo).Scan(&was.Found, &was.Issues, &was.PRs)
	known := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	before, err := s.ListMembers(cardList(c.Repo))
	if err != nil {
		return false, err
	}
	updated, err := s.PutListPage(cardList(c.Repo), ListPage{Page: 1, Total: len(c.Items), FetchedAt: c.FetchedAt}, 0, c.Items)
	if err != nil {
		return false, err
	}
	if _, err := s.db.Exec(`INSERT INTO cards (repo, found, issues, prs, items, fetched_at) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (repo) DO UPDATE SET found = excluded.found, issues = excluded.issues, prs = excluded.prs,
		items = excluded.items, fetched_at = excluded.fetched_at`,
		c.Repo, c.Found, c.Issues, c.PRs, c.Asked, c.FetchedAt.Unix()); err != nil {
		return false, err
	}
	same := known && was.Found == c.Found && was.Issues == c.Issues && was.PRs == c.PRs && len(updated) == 0 && len(before) == len(c.Items)
	for i := 0; same && i < len(before); i++ {
		same = before[i].Item.ID == c.Items[i].ID
	}
	return !same, nil
}
