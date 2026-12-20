package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/babarot/gh-site/internal/model"
)

// ListPage is what is known of one page of a list: how it was read and
// when.
type ListPage struct {
	// Page counts from 1.
	Page int
	// After is the cursor the page was read after; empty for the first.
	After string
	// Next is the cursor of the page after it; empty on the last page.
	Next  string
	Total int
	// FetchedAt is when the page was read.
	FetchedAt time.Time
}

// Member is one row of a list: its position, counted from 0, and the item.
type Member struct {
	Pos  int
	Item model.Item
}

// Status is a pull request's status and when it was read.
type Status struct {
	model.PRStatus
	FetchedAt time.Time
}

func jsonText(v any) string {
	b, err := json.Marshal(v)
	if err != nil || string(b) == "null" {
		return "[]"
	}
	return string(b)
}

// ListPages are the pages of list read so far, in order.
func (s *Store) ListPages(list string) ([]ListPage, error) {
	rows, err := s.db.Query(`SELECT page, after, next, total, fetched_at FROM list_pages WHERE list = ? ORDER BY page`, list)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ListPage
	for rows.Next() {
		var p ListPage
		var ts int64
		if err := rows.Scan(&p.Page, &p.After, &p.Next, &p.Total, &ts); err != nil {
			return nil, err
		}
		p.FetchedAt = time.Unix(ts, 0)
		out = append(out, p)
	}
	return out, rows.Err()
}

const itemColumns = `items.id, repo, number, pr, state, draft, title, author, author_avatar, labels, assignees, comments, created_at, updated_at`

func scanItem(sc interface{ Scan(...any) error }, extra ...any) (model.Item, error) {
	var it model.Item
	var labels, assignees string
	var created, updated int64
	dest := append([]any{&it.ID, &it.Repo, &it.Number, &it.PR, &it.State, &it.Draft, &it.Title, &it.Author, &it.AuthorAvatarURL,
		&labels, &assignees, &it.Comments, &created, &updated}, extra...)
	if err := sc.Scan(dest...); err != nil {
		return model.Item{}, err
	}
	if err := json.Unmarshal([]byte(labels), &it.Labels); err != nil {
		return model.Item{}, err
	}
	if err := json.Unmarshal([]byte(assignees), &it.Assignees); err != nil {
		return model.Item{}, err
	}
	it.CreatedAt, it.UpdatedAt = time.Unix(created, 0).UTC(), time.Unix(updated, 0).UTC()
	return it, nil
}

// ListMembers are the rows of list, in order.
func (s *Store) ListMembers(list string) ([]Member, error) {
	rows, err := s.db.Query(`SELECT `+itemColumns+`, list_members.pos FROM list_members
		JOIN items ON items.id = list_members.id WHERE list = ? ORDER BY pos`, list)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Member
	for rows.Next() {
		var m Member
		it, err := scanItem(rows, &m.Pos)
		if err != nil {
			return nil, err
		}
		m.Item = it
		out = append(out, m)
	}
	return out, rows.Err()
}

// PutListPage keeps a page of list that was read: its items, at the
// positions from start, in place of what the page held. On the last page
// (no Next), what the list held after it goes. It returns the IDs of the
// items that are new to cache.db or whose UpdatedAt moved; their pull
// request statuses are dropped, to be read again.
func (s *Store) PutListPage(list string, p ListPage, start int, items []model.Item) (changed []string, err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	at := p.FetchedAt.Unix()
	for _, it := range items {
		var was int64
		err := tx.QueryRow(`SELECT updated_at FROM items WHERE id = ?`, it.ID).Scan(&was)
		switch {
		case errors.Is(err, sql.ErrNoRows):
		case err != nil:
			return nil, err
		case was == it.UpdatedAt.Unix():
			// Unchanged: nothing of it is written again
			continue
		}
		changed = append(changed, it.ID)
		if _, err := tx.Exec(`INSERT INTO items (id, repo, number, pr, state, draft, title, author, author_avatar, labels, assignees, comments, created_at, updated_at, fetched_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (id) DO UPDATE SET repo = excluded.repo, number = excluded.number, pr = excluded.pr, state = excluded.state,
			draft = excluded.draft, title = excluded.title, author = excluded.author, author_avatar = excluded.author_avatar, labels = excluded.labels, assignees = excluded.assignees,
			comments = excluded.comments, created_at = excluded.created_at, updated_at = excluded.updated_at, fetched_at = excluded.fetched_at`,
			it.ID, it.Repo, it.Number, it.PR, it.State, it.Draft, it.Title, it.Author, it.AuthorAvatarURL, jsonText(it.Labels), jsonText(it.Assignees),
			it.Comments, it.CreatedAt.Unix(), it.UpdatedAt.Unix(), at); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`DELETE FROM pr_status WHERE id = ?`, it.ID); err != nil {
			return nil, err
		}
	}
	end := start + len(items)
	if p.Next == "" {
		if _, err := tx.Exec(`DELETE FROM list_members WHERE list = ? AND pos >= ?`, list, start); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`DELETE FROM list_pages WHERE list = ? AND page > ?`, list, p.Page); err != nil {
			return nil, err
		}
	} else if _, err := tx.Exec(`DELETE FROM list_members WHERE list = ? AND pos >= ? AND pos < ?`, list, start, end); err != nil {
		return nil, err
	}
	for i, it := range items {
		if _, err := tx.Exec(`INSERT INTO list_members (list, pos, id) VALUES (?, ?, ?)
			ON CONFLICT (list, pos) DO UPDATE SET id = excluded.id`, list, start+i, it.ID); err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(`INSERT INTO list_pages (list, page, after, next, total, fetched_at) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (list, page) DO UPDATE SET after = excluded.after, next = excluded.next, total = excluded.total, fetched_at = excluded.fetched_at`,
		list, p.Page, p.After, p.Next, p.Total, at); err != nil {
		return nil, err
	}
	return changed, tx.Commit()
}

// Statuses are the pull request statuses kept for ids, by ID.
func (s *Store) Statuses(ids []string) (map[string]Status, error) {
	out := map[string]Status{}
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := s.db.Query(fmt.Sprintf(`SELECT id, checks, review, mergeable, head_oid, additions, deletions, fetched_at FROM pr_status WHERE id IN (%s)`,
		strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var st Status
		var ts int64
		if err := rows.Scan(&st.ID, &st.Checks, &st.Review, &st.Mergeable, &st.HeadOID, &st.Additions, &st.Deletions, &ts); err != nil {
			return nil, err
		}
		st.FetchedAt = time.Unix(ts, 0)
		out[st.ID] = st
	}
	return out, rows.Err()
}

// PutStatuses keeps pull request statuses read at at.
func (s *Store) PutStatuses(sts []model.PRStatus, at time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	for _, st := range sts {
		if _, err := tx.Exec(`INSERT INTO pr_status (id, checks, review, mergeable, head_oid, additions, deletions, fetched_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (id) DO UPDATE SET checks = excluded.checks, review = excluded.review, mergeable = excluded.mergeable,
			head_oid = excluded.head_oid, additions = excluded.additions, deletions = excluded.deletions, fetched_at = excluded.fetched_at`,
			st.ID, st.Checks, st.Review, st.Mergeable, st.HeadOID, st.Additions, st.Deletions, at.Unix()); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}
