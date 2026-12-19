// Package sched decides when each request to GitHub may go. Every request
// goes through one Scheduler, which
//
//   - lets the user's own actions go before what a page shows, and that
//     before reading ahead and refreshing in the background;
//   - runs a few reads at once, and writes one at a time with a gap between
//     them, as GitHub asks of clients;
//   - keeps what GitHub says of its rate limits: the points left this hour,
//     shared with gh and every other tool using the same token, and a
//     secondary limit, which holds every request of that API until GitHub
//     says it may go again;
//   - holds the background when few points are left, or when gh-site has
//     spent its own share of the hour.
//
// It does not send anything itself: the GitHub client asks it before each
// request and reports what came back.
package sched

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"
)

// Priority orders the requests waiting to go. A lower one goes first.
type Priority int

const (
	// User is an action the user took: a write, or a refresh asked for.
	User Priority = iota
	// Visible is what a page the user has open shows.
	Visible
	// Background is reading ahead and refreshing on a timer. It is held
	// when few points are left.
	Background
)

func (p Priority) String() string {
	switch p {
	case User:
		return "user"
	case Visible:
		return "visible"
	}
	return "background"
}

// API is one of GitHub's APIs, each with its own limits.
type API int

const (
	GraphQL API = iota
	REST
	// Files are images and attachments from GitHub's hosts: they spend no
	// points, and go beside the API reads, Files at once, so a page of
	// pictures does not hold up the lists.
	Files
)

func (a API) String() string {
	switch a {
	case GraphQL:
		return "graphql"
	case Files:
		return "files"
	}
	return "rest"
}

// Request is what the Scheduler is told of a request before it goes.
type Request struct {
	API      API
	Priority Priority
	// Write is a request that changes something on GitHub.
	Write bool
}

// Result is what came back from GitHub, as far as its limits go.
type Result struct {
	// Limit, Remaining and Reset are the primary limit of the API's
	// resource as the response's headers tell it; Limit is 0 when they do
	// not.
	Limit, Remaining int
	Reset            time.Time
	// Secondary is set when GitHub turned the request away for its
	// secondary limit; RetryAfter is how long it asked to wait, 0 when it
	// did not say.
	Secondary  bool
	RetryAfter time.Duration
	// Cost is the points the request spent: a GraphQL query's rateLimit
	// cost, 1 for a REST request, 0 for one GitHub answered from its cache
	// (304) or turned away.
	Cost int
}

// ErrHeld is returned for a background request while the background is
// held. It is not retried: the next refresh asks again.
var ErrHeld = errors.New("held: few GitHub points are left")

// Options are the Scheduler's limits. A zero field takes its default.
type Options struct {
	// Reads is how many reads may run at once: well under GitHub's 100,
	// leaving room for gh and the other tools on the same token.
	Reads int
	// Files is how many downloads of files may run at once.
	Files int
	// WriteGap is the least time between the end of one write and the start
	// of the next.
	WriteGap time.Duration
	// LowRemaining holds the background when an API's points left this
	// hour fall below it.
	LowRemaining int
	// HourBudget is the points gh-site spends on the background in an hour
	// before it holds it: its own share of the limit it shares.
	HourBudget int
	// Backoff is the first wait after a secondary limit GitHub gave no
	// time for; each one after doubles it, up to MaxBackoff.
	Backoff, MaxBackoff time.Duration
	// Now is the clock; time.Now when nil. Tests set it.
	Now func() time.Time
}

// Defaults.
const (
	DefaultReads        = 4
	DefaultFiles        = 6
	DefaultWriteGap     = time.Second
	DefaultLowRemaining = 500
	DefaultHourBudget   = 1000
	DefaultBackoff      = time.Minute
	DefaultMaxBackoff   = 15 * time.Minute
)

func (o *Options) fill() {
	if o.Reads <= 0 {
		o.Reads = DefaultReads
	}
	if o.Files <= 0 {
		o.Files = DefaultFiles
	}
	if o.WriteGap <= 0 {
		o.WriteGap = DefaultWriteGap
	}
	if o.LowRemaining <= 0 {
		o.LowRemaining = DefaultLowRemaining
	}
	if o.HourBudget <= 0 {
		o.HourBudget = DefaultHourBudget
	}
	if o.Backoff <= 0 {
		o.Backoff = DefaultBackoff
	}
	if o.MaxBackoff <= 0 {
		o.MaxBackoff = DefaultMaxBackoff
	}
	if o.Now == nil {
		o.Now = time.Now
	}
}

// Scheduler hands out turns to requests. Its zero value is not usable; make
// one with New.
type Scheduler struct {
	o Options

	mu      sync.Mutex
	waiting []*waiter
	seq     uint64
	reads   int
	files   int
	writing bool
	// lastWrite is when the last write ended.
	lastWrite time.Time
	apis      [3]apiState
	spent     []spend
	// timer wakes dispatch when a pause ends or a write gap passes.
	timer    *time.Timer
	onChange func(Status)
	sent     int
	used     Usage
}

// Usage is what the requests given a turn spent since the start, by API
// and then by Priority: the points GitHub counted, and how many there were.
type Usage struct {
	Points, Requests [3][3]int
}

// Usage returns what the requests spent since the start.
func (s *Scheduler) Usage() Usage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.used
}

type apiState struct {
	limit, remaining int
	reset            time.Time
	// pausedUntil holds every request of the API after a secondary limit.
	pausedUntil time.Time
	// strikes are the secondary limits in a row, for the backoff.
	strikes int
}

// pause holds the API until until, unless it is held longer already: a
// shorter wait that came back beside a longer one does not cut it.
func (st *apiState) pause(until time.Time) {
	if until.After(st.pausedUntil) {
		st.pausedUntil = until
	}
}

type spend struct {
	at   time.Time
	cost int
}

type waiter struct {
	req  Request
	seq  uint64
	turn chan struct{}
	// err is set, before turn is closed, when the request may not go: a
	// background one held while it waited.
	err error
}

// New returns a Scheduler with the limits in o.
func New(o Options) *Scheduler {
	o.fill()
	return &Scheduler{o: o}
}

// OnChange sets f to be called, outside the Scheduler's lock, after what
// Status says has changed.
func (s *Scheduler) OnChange(f func(Status)) {
	s.mu.Lock()
	s.onChange = f
	s.mu.Unlock()
}

// Wait blocks until r may go, and returns the function to call with what
// came back once it has. A background request while the background is held
// gets ErrHeld at once. The turn is given back when ctx is done first.
func (s *Scheduler) Wait(ctx context.Context, r Request) (done func(Result), err error) {
	s.mu.Lock()
	if r.Priority == Background && !r.Write {
		if why := s.heldLocked(r.API); why != "" {
			s.mu.Unlock()
			return nil, fmt.Errorf("%w (%s)", ErrHeld, why)
		}
	}
	s.seq++
	w := &waiter{req: r, seq: s.seq, turn: make(chan struct{})}
	s.waiting = append(s.waiting, w)
	s.dispatchLocked()
	s.mu.Unlock()

	select {
	case <-w.turn:
		if w.err != nil {
			return nil, w.err
		}
	case <-ctx.Done():
		s.mu.Lock()
		if i := slices.Index(s.waiting, w); i >= 0 {
			s.waiting = slices.Delete(s.waiting, i, i+1)
			s.mu.Unlock()
			return nil, ctx.Err()
		}
		if w.err != nil {
			s.mu.Unlock()
			return nil, w.err
		}
		// The turn came as ctx ended: give it back
		s.releaseLocked(r, Result{})
		s.mu.Unlock()
		return nil, ctx.Err()
	}
	var once sync.Once
	return func(res Result) {
		once.Do(func() {
			s.mu.Lock()
			s.releaseLocked(r, res)
			st, f := s.statusLocked(), s.onChange
			s.mu.Unlock()
			if f != nil {
				f(st)
			}
		})
	}, nil
}

// dispatchLocked gives turns to the waiters that may go now, the most
// urgent first, and sets the timer for the next moment one may.
func (s *Scheduler) dispatchLocked() {
	now := s.o.Now()
	slices.SortStableFunc(s.waiting, func(a, b *waiter) int {
		if a.req.Priority != b.req.Priority {
			return int(a.req.Priority - b.req.Priority)
		}
		return int(a.seq - b.seq)
	})
	var wake time.Time
	later := func(t time.Time) {
		if wake.IsZero() || t.Before(wake) {
			wake = t
		}
	}
	kept := s.waiting[:0]
	for _, w := range s.waiting {
		st := &s.apis[w.req.API]
		// What came back while it waited may have held the background
		if w.req.Priority == Background && !w.req.Write {
			if why := s.heldLocked(w.req.API); why != "" {
				w.err = fmt.Errorf("%w (%s)", ErrHeld, why)
				close(w.turn)
				continue
			}
		}
		switch {
		case now.Before(st.pausedUntil):
			later(st.pausedUntil)
		case w.req.Write && s.writing:
		case w.req.Write && now.Before(s.lastWrite.Add(s.o.WriteGap)):
			later(s.lastWrite.Add(s.o.WriteGap))
		case w.req.API == Files && s.files >= s.o.Files:
		case w.req.API != Files && !w.req.Write && s.reads >= s.o.Reads:
		default:
			switch {
			case w.req.API == Files:
				s.files++
			case w.req.Write:
				s.writing = true
			default:
				s.reads++
			}
			s.sent++
			close(w.turn)
			continue
		}
		kept = append(kept, w)
	}
	s.waiting = kept
	if !wake.IsZero() {
		d := wake.Sub(now)
		if s.timer == nil {
			s.timer = time.AfterFunc(d, s.wake)
		} else {
			s.timer.Reset(d)
		}
	}
}

func (s *Scheduler) wake() {
	s.mu.Lock()
	s.dispatchLocked()
	s.mu.Unlock()
}

// releaseLocked ends a request's turn and takes in what came back.
func (s *Scheduler) releaseLocked(r Request, res Result) {
	now := s.o.Now()
	switch {
	case r.API == Files:
		s.files--
	case r.Write:
		s.writing = false
		s.lastWrite = now
	default:
		s.reads--
	}
	st := &s.apis[r.API]
	if res.Limit > 0 {
		st.limit, st.remaining, st.reset = res.Limit, res.Remaining, res.Reset
	}
	if r.API >= 0 && int(r.API) < len(s.used.Points) && r.Priority >= 0 && int(r.Priority) < len(s.used.Points[0]) {
		s.used.Requests[r.API][r.Priority]++
		s.used.Points[r.API][r.Priority] += res.Cost
	}
	switch {
	case res.Secondary:
		st.strikes++
		wait := res.RetryAfter
		if wait <= 0 {
			wait = s.o.Backoff << (st.strikes - 1)
			if wait > s.o.MaxBackoff || wait <= 0 {
				wait = s.o.MaxBackoff
			}
		}
		st.pause(now.Add(wait))
	case res.Limit > 0 && res.Remaining == 0 && res.Reset.After(now):
		// Out of points: nothing of this API goes until they come back
		st.pause(res.Reset)
	default:
		st.strikes = 0
	}
	if res.Cost > 0 && r.Priority == Background {
		s.spent = append(s.spent, spend{at: now, cost: res.Cost})
	}
	s.dispatchLocked()
}

// Observe takes in an API's primary limit read apart from a request's
// response, such as from GET /rate_limit.
func (s *Scheduler) Observe(a API, limit, remaining int, reset time.Time) {
	s.mu.Lock()
	st := &s.apis[a]
	st.limit, st.remaining, st.reset = limit, remaining, reset
	out, f := s.statusLocked(), s.onChange
	s.dispatchLocked()
	s.mu.Unlock()
	if f != nil {
		f(out)
	}
}

// heldLocked says why the background of the API is held, or "" when it
// is not.
func (s *Scheduler) heldLocked(a API) string {
	st := s.apis[a]
	now := s.o.Now()
	if st.limit > 0 && st.remaining < s.o.LowRemaining && now.Before(st.reset) {
		return fmt.Sprintf("%d %s points left until %s", st.remaining, a, st.reset.Format(time.Kitchen))
	}
	if spent := s.spentLocked(now); spent >= s.o.HourBudget {
		return fmt.Sprintf("gh-site spent %d points on the background in the last hour", spent)
	}
	return ""
}

// spentLocked is the points spent on the background in the hour up to now.
func (s *Scheduler) spentLocked(now time.Time) int {
	since := now.Add(-time.Hour)
	i := 0
	for i < len(s.spent) && !s.spent[i].at.After(since) {
		i++
	}
	s.spent = s.spent[i:]
	n := 0
	for _, sp := range s.spent {
		n += sp.cost
	}
	return n
}

// APIStatus is what is known of one API's limits.
type APIStatus struct {
	// Known is false until a response has told the limit.
	Known     bool
	Limit     int
	Remaining int
	Reset     time.Time
	// PausedUntil is when requests of the API may go again after GitHub
	// turned them away; zero when they may go now.
	PausedUntil time.Time
	// Held says why the background is held, "" when it is not.
	Held string
}

// Status is a snapshot of the Scheduler's view of GitHub's limits.
type Status struct {
	GraphQL, REST APIStatus
	// Spent is the points the background spent in the last hour, and
	// Budget how many it may.
	Spent, Budget int
	// Waiting and Running are the requests waiting for a turn and those
	// that have one; Sent is every request given a turn since the start.
	Waiting, Running, Sent int
}

// Status returns what the Scheduler knows now.
func (s *Scheduler) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.statusLocked()
}

func (s *Scheduler) statusLocked() Status {
	now := s.o.Now()
	api := func(a API) APIStatus {
		st := s.apis[a]
		out := APIStatus{Known: st.limit > 0, Limit: st.limit, Remaining: st.remaining, Reset: st.reset, Held: s.heldLocked(a)}
		if now.Before(st.pausedUntil) {
			out.PausedUntil = st.pausedUntil
		}
		return out
	}
	running := s.reads + s.files
	if s.writing {
		running++
	}
	return Status{GraphQL: api(GraphQL), REST: api(REST), Spent: s.spentLocked(now), Budget: s.o.HourBudget,
		Waiting: len(s.waiting), Running: running, Sent: s.sent}
}

type priorityKey struct{}

// WithPriority returns ctx whose requests to GitHub go with priority p.
func WithPriority(ctx context.Context, p Priority) context.Context {
	return context.WithValue(ctx, priorityKey{}, p)
}

// PriorityOf is the priority ctx's requests go with: Background unless
// WithPriority says otherwise, so a request no one marked never jumps the
// user's.
func PriorityOf(ctx context.Context) Priority {
	if p, ok := ctx.Value(priorityKey{}).(Priority); ok {
		return p
	}
	return Background
}
