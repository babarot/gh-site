package store

import (
	"time"

	"github.com/babarot/gh-site/internal/model"
)

// inboxKey names the inbox in details: no issue's key, which has a #.
const inboxKey = "inbox"

// Inbox is the inbox kept, and when it was read; ok is false when none is.
func (s *Store) Inbox() (in model.Inbox, at time.Time, ok bool, err error) {
	at, ok, err = s.detail(inboxKey, &in)
	return in, at, ok, err
}

// PutInbox keeps the inbox read at at.
func (s *Store) PutInbox(in model.Inbox, at time.Time) error {
	return s.putDetail(inboxKey, at, at, in)
}

// Outdate marks the issue or pull request key, when kept, as old if it was
// updated before updated: it is read again when it is next asked for. It
// says whether one was.
func (s *Store) Outdate(key string, updated time.Time) (bool, error) {
	r, err := s.db.Exec(`UPDATE details SET fetched_at = 0 WHERE key = ? AND updated_at < ?`, key, updated.Unix())
	if err != nil {
		return false, err
	}
	n, err := r.RowsAffected()
	return n > 0, err
}
