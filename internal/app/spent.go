package app

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/babarot/gh-site/internal/logging"
	"github.com/babarot/gh-site/internal/sched"
)

// spentEvery is how often what gh-site spent of GitHub's limits is logged.
const spentEvery = 10 * time.Minute

// spentLog logs, now and then, the points and requests gh-site spent since
// the last line, by priority, so what it costs can be told apart from what
// other clients of the same account spend.
type spentLog struct {
	sc  *sched.Scheduler
	log *slog.Logger

	mu    sync.Mutex
	last  sched.Usage
	since time.Time
	// remaining and reset are the GraphQL points left, and when they come
	// back, as known at the last line
	remaining int
	reset     time.Time
}

func newSpentLog(sc *sched.Scheduler, log *slog.Logger) *spentLog {
	l := &spentLog{sc: sc, log: log, since: time.Now()}
	l.remaining, l.reset = l.graphQL()
	return l
}

func (l *spentLog) graphQL() (int, time.Time) {
	st := l.sc.Status().GraphQL
	if !st.Known {
		return -1, time.Time{}
	}
	return st.Remaining, st.Reset
}

// run logs every spentEvery until ctx is done.
func (l *spentLog) run(ctx context.Context) {
	t := time.NewTicker(spentEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			l.flush()
		}
	}
}

// flush logs what was spent since the last line, if anything was asked.
func (l *spentLog) flush() {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.sc.Usage()
	remaining, reset := l.graphQL()
	var gql, rest [3]int
	var gqlN, restN int
	for p := range 3 {
		gql[p] = now.Points[sched.GraphQL][p] - l.last.Points[sched.GraphQL][p]
		rest[p] = now.Requests[sched.REST][p] - l.last.Requests[sched.REST][p]
		gqlN += now.Requests[sched.GraphQL][p] - l.last.Requests[sched.GraphQL][p]
		restN += rest[p]
	}
	if gqlN+restN > 0 {
		attrs := []any{
			slog.Group(logging.KeyGraphQL, "requests", gqlN, sched.User.String(), gql[sched.User],
				sched.Visible.String(), gql[sched.Visible], sched.Background.String(), gql[sched.Background]),
			slog.Group(logging.KeyREST, "requests", restN),
			"minutes", int(time.Since(l.since).Round(time.Minute) / time.Minute),
		}
		if remaining >= 0 {
			attrs = append(attrs, logging.KeyRemaining, remaining)
			// within one hour of the limit, the points that went and were
			// not gh-site's went to someone else. Near enough: the points
			// left are as the last answer said, and answers to requests
			// sent side by side may come in out of order
			if l.remaining >= 0 && reset.Equal(l.reset) {
				attrs = append(attrs, logging.KeyOthers, l.remaining-remaining-(gql[0]+gql[1]+gql[2]))
			}
		}
		l.log.Info("github points spent", attrs...)
	}
	l.last, l.since, l.remaining, l.reset = now, time.Now(), remaining, reset
}
