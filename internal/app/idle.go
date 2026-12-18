package app

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"time"
)

// idleStop is how long the server started in the background runs with no
// page open before it stops itself: long enough to keep the inbox and the
// home page fresh through a day of opening and closing the page on a phone,
// short enough not to read GitHub through days it is not used. gh site
// starts it again.
const idleStop = 12 * time.Hour

// idler is the server, as far as how long it has had no page open.
type idler interface {
	Idle() (since time.Time, ok bool)
}

// stopWhenIdle calls stop once s has had no page open for after, checking
// every so often, until ctx is done.
func stopWhenIdle(ctx context.Context, s idler, after, every time.Duration, stop func(), log *slog.Logger) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if since, ok := s.Idle(); ok && time.Since(since) >= after {
				log.Info("stopping: no page open", "since", since.Format(time.RFC3339))
				stop()
				return
			}
		}
	}
}

// cacheDir is where gh-site keeps what it can read from GitHub again:
// $XDG_CACHE_HOME/gh-site, or ~/.cache/gh-site.
func cacheDir() string {
	dir := os.Getenv("XDG_CACHE_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			home = "."
		}
		dir = filepath.Join(home, ".cache")
	}
	return filepath.Join(dir, "gh-site")
}
