package syncer

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/babarot/gh-site/internal/github"
	"github.com/babarot/gh-site/internal/logging"
	"github.com/babarot/gh-site/internal/store"
)

// Home is the cards of the home page, in the order of the favorites.
type Home struct {
	Cards []store.Card
	// Refreshing is true while old cards are read again in the
	// background; a home event tells when they were.
	Refreshing bool
}

// Home returns a card for each favorite repository, with its n issues and
// pull requests updated last. Cards not held, or held with fewer items,
// are read now with ctx's priority, all in one query; cards older than
// ListTTL are read again in the background, also in one.
func (s *Syncer) Home(ctx context.Context, favorites []string, n int) (Home, error) {
	held, err := s.store.Cards(favorites)
	if err != nil {
		return Home{}, err
	}
	var missing, stale []string
	for _, f := range favorites {
		c, ok := held[f]
		switch {
		case !ok || c.Asked < n:
			missing = append(missing, f)
		case s.now().Sub(c.FetchedAt) >= ListTTL:
			stale = append(stale, f)
		}
	}
	if len(missing) > 0 {
		err := s.once(ctx, "cards "+strings.Join(missing, " "), func() error {
			_, err := s.readCards(ctx, missing, n)
			return err
		})
		if err != nil {
			return Home{}, err
		}
		if held, err = s.store.Cards(favorites); err != nil {
			return Home{}, err
		}
	}
	h := Home{Refreshing: len(stale) > 0}
	if len(stale) > 0 {
		s.background("cards", "home cards", func(ctx context.Context) error {
			if _, err := s.readCards(ctx, stale, n); err != nil {
				return err
			}
			s.pub.Publish(ChangedHome, "")
			return nil
		})
	}
	for _, f := range favorites {
		c, ok := held[f]
		if !ok {
			c = store.Card{Repo: f}
		}
		c.Repo = f
		if len(c.Items) > n {
			c.Items = c.Items[:n]
		}
		h.Cards = append(h.Cards, c)
	}
	return h, nil
}

// readCards reads the cards of repos, MaxCards to a query, and keeps them.
func (s *Syncer) readCards(ctx context.Context, repos []string, n int) (changed bool, err error) {
	for chunk := range slices.Chunk(repos, github.MaxCards) {
		start := time.Now()
		cards, cost, err := s.gh.Cards(ctx, chunk, n)
		if err != nil {
			return changed, err
		}
		at := s.now()
		for _, c := range cards {
			ch, err := s.store.PutCard(store.Card{Repo: c.Repo, Found: c.Found, Issues: c.Issues, PRs: c.PRs, Items: c.Items, Asked: n, FetchedAt: at})
			if err != nil {
				return changed, err
			}
			changed = changed || ch
		}
		s.log.Info("home cards read", "cards", len(chunk), logging.KeyCost, cost, logging.KeyDurationMS, time.Since(start).Milliseconds())
	}
	return changed, nil
}
