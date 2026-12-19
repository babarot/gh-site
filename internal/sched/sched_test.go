package sched

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func wait(t *testing.T, s *Scheduler, r Request) func(Result) {
	t.Helper()
	done, err := s.Wait(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	return done
}

func TestReadsRunAFewAtOnce(t *testing.T) {
	s := New(Options{Reads: 2})
	a := wait(t, s, Request{API: GraphQL, Priority: Visible})
	b := wait(t, s, Request{API: REST, Priority: Visible})
	got := make(chan struct{})
	go func() {
		wait(t, s, Request{API: GraphQL, Priority: Visible})(Result{})
		close(got)
	}()
	select {
	case <-got:
		t.Fatal("a third read went while two ran")
	case <-time.After(50 * time.Millisecond):
	}
	a(Result{})
	select {
	case <-got:
	case <-time.After(time.Second):
		t.Fatal("the third read did not go once one ended")
	}
	b(Result{})
	if st := s.Status(); st.Running != 0 || st.Waiting != 0 || st.Sent != 3 {
		t.Errorf("status %+v", st)
	}
}

func TestMoreUrgentGoesFirst(t *testing.T) {
	s := New(Options{Reads: 1})
	first := wait(t, s, Request{API: GraphQL, Priority: Visible})
	var mu sync.Mutex
	var order []Priority
	var wg sync.WaitGroup
	for _, p := range []Priority{Background, Visible, User} {
		wg.Go(func() {
			done := wait(t, s, Request{API: GraphQL, Priority: p})
			mu.Lock()
			order = append(order, p)
			mu.Unlock()
			done(Result{})
		})
	}
	for s.Status().Waiting < 3 {
		time.Sleep(time.Millisecond)
	}
	first(Result{})
	wg.Wait()
	if len(order) != 3 || order[0] != User || order[1] != Visible || order[2] != Background {
		t.Errorf("order %v, want user, visible, background", order)
	}
}

func TestWritesOneAtATimeWithAGap(t *testing.T) {
	gap := 80 * time.Millisecond
	s := New(Options{WriteGap: gap})
	w := Request{API: GraphQL, Priority: User, Write: true}
	done := wait(t, s, w)
	// a read is not held up by a write
	wait(t, s, Request{API: GraphQL, Priority: Visible})(Result{})
	start := make(chan time.Time, 1)
	go func() {
		d := wait(t, s, w)
		start <- time.Now()
		d(Result{})
	}()
	time.Sleep(30 * time.Millisecond)
	ended := time.Now()
	done(Result{})
	if got := (<-start).Sub(ended); got < gap-5*time.Millisecond {
		t.Errorf("the next write went %v after the last ended, want at least %v", got, gap)
	}
}

func TestSecondaryLimitHoldsTheAPI(t *testing.T) {
	s := New(Options{})
	r := Request{API: GraphQL, Priority: Visible}
	wait(t, s, r)(Result{Secondary: true, RetryAfter: 150 * time.Millisecond, Limit: 5000, Remaining: 4000, Reset: time.Now().Add(time.Hour)})
	st := s.Status()
	if st.GraphQL.PausedUntil.IsZero() || !st.REST.PausedUntil.IsZero() {
		t.Fatalf("status %+v", st)
	}
	// the other API goes
	wait(t, s, Request{API: REST, Priority: Visible})(Result{})
	start := time.Now()
	wait(t, s, r)(Result{})
	if got := time.Since(start); got < 140*time.Millisecond {
		t.Errorf("went after %v, want after Retry-After", got)
	}
}

func TestSecondaryLimitBacksOff(t *testing.T) {
	s := New(Options{Backoff: 40 * time.Millisecond, MaxBackoff: time.Second})
	r := Request{API: REST, Priority: User}
	now := time.Now()
	wait(t, s, r)(Result{Secondary: true})
	first := s.Status().REST.PausedUntil.Sub(now)
	wait(t, s, r)(Result{Secondary: true})
	second := time.Until(s.Status().REST.PausedUntil)
	if first < 30*time.Millisecond || first > 60*time.Millisecond || second < 70*time.Millisecond {
		t.Errorf("waits %v then %v, want about 40ms then 80ms", first, second)
	}
	// a success ends the backoff
	wait(t, s, r)(Result{})
	wait(t, s, r)(Result{Secondary: true})
	if got := time.Until(s.Status().REST.PausedUntil); got > 60*time.Millisecond {
		t.Errorf("after a success the wait is %v, want the first again", got)
	}
}

func TestNoPointsLeftHoldsUntilReset(t *testing.T) {
	s := New(Options{})
	reset := time.Now().Add(100 * time.Millisecond)
	wait(t, s, Request{API: GraphQL, Priority: User})(Result{Limit: 5000, Remaining: 0, Reset: reset})
	wait(t, s, Request{API: GraphQL, Priority: User})(Result{})
	if time.Now().Before(reset) {
		t.Error("a request went before the points came back")
	}
}

func TestBackgroundHeldWhenFewPointsLeft(t *testing.T) {
	s := New(Options{LowRemaining: 500})
	wait(t, s, Request{API: GraphQL, Priority: Visible})(Result{Limit: 5000, Remaining: 499, Reset: time.Now().Add(time.Hour)})
	if _, err := s.Wait(context.Background(), Request{API: GraphQL, Priority: Background}); !errors.Is(err, ErrHeld) {
		t.Errorf("background: %v, want ErrHeld", err)
	}
	if s.Status().GraphQL.Held == "" {
		t.Error("status does not say the background is held")
	}
	// what the user does and what a page shows still go, and REST is not held
	wait(t, s, Request{API: GraphQL, Priority: User})(Result{})
	wait(t, s, Request{API: GraphQL, Priority: Visible})(Result{})
	wait(t, s, Request{API: REST, Priority: Background})(Result{})
}

func TestBackgroundHeldPastTheHourBudget(t *testing.T) {
	s := New(Options{HourBudget: 10})
	bg := Request{API: GraphQL, Priority: Background}
	wait(t, s, bg)(Result{Cost: 6})
	// what a page shows is not counted against the budget
	wait(t, s, Request{API: GraphQL, Priority: Visible})(Result{Cost: 100})
	wait(t, s, bg)(Result{Cost: 4})
	if _, err := s.Wait(context.Background(), bg); !errors.Is(err, ErrHeld) {
		t.Errorf("past the budget: %v, want ErrHeld", err)
	}
	if st := s.Status(); st.Spent != 10 || st.Budget != 10 {
		t.Errorf("spent %d of %d", st.Spent, st.Budget)
	}
}

func TestBudgetIsAnHour(t *testing.T) {
	now := time.Now()
	s := New(Options{HourBudget: 10, Now: func() time.Time { return now }})
	wait(t, s, Request{API: GraphQL, Priority: Background})(Result{Cost: 10})
	now = now.Add(time.Hour + time.Second)
	if _, err := s.Wait(context.Background(), Request{API: GraphQL, Priority: Background}); err != nil {
		t.Errorf("an hour later: %v", err)
	}
}

func TestCanceledWhileWaiting(t *testing.T) {
	s := New(Options{Reads: 1})
	done := wait(t, s, Request{API: GraphQL, Priority: Visible})
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() {
		_, err := s.Wait(ctx, Request{API: GraphQL, Priority: Visible})
		errc <- err
	}()
	for s.Status().Waiting == 0 {
		time.Sleep(time.Millisecond)
	}
	cancel()
	if err := <-errc; !errors.Is(err, context.Canceled) {
		t.Errorf("err %v", err)
	}
	done(Result{})
	if st := s.Status(); st.Waiting != 0 || st.Running != 0 {
		t.Errorf("status %+v", st)
	}
}

func TestOnChange(t *testing.T) {
	s := New(Options{})
	got := make(chan Status, 1)
	s.OnChange(func(st Status) { got <- st })
	wait(t, s, Request{API: GraphQL, Priority: Visible})(Result{Limit: 5000, Remaining: 4321, Reset: time.Now().Add(time.Hour)})
	if st := <-got; !st.GraphQL.Known || st.GraphQL.Remaining != 4321 {
		t.Errorf("status %+v", st)
	}
}

func TestPriorityOf(t *testing.T) {
	if p := PriorityOf(context.Background()); p != Background {
		t.Errorf("unmarked: %v", p)
	}
	if p := PriorityOf(WithPriority(context.Background(), User)); p != User {
		t.Errorf("marked: %v", p)
	}
}

func TestQueuedBackgroundIsHeldWhenPointsRunLow(t *testing.T) {
	s := New(Options{Reads: 1, LowRemaining: 500})
	running := wait(t, s, Request{API: GraphQL, Priority: Visible})
	errc := make(chan error, 1)
	go func() {
		done, err := s.Wait(context.Background(), Request{API: GraphQL, Priority: Background})
		if done != nil {
			done(Result{})
		}
		errc <- err
	}()
	for s.Status().Waiting == 0 {
		time.Sleep(time.Millisecond)
	}
	running(Result{Limit: 5000, Remaining: 499, Reset: time.Now().Add(time.Hour)})
	if err := <-errc; !errors.Is(err, ErrHeld) {
		t.Errorf("the queued background request: %v, want ErrHeld", err)
	}
	if st := s.Status(); st.Running != 0 || st.Waiting != 0 || st.Sent != 1 {
		t.Errorf("status %+v", st)
	}
}

func TestShorterWaitDoesNotCutALongerOne(t *testing.T) {
	s := New(Options{})
	r := Request{API: GraphQL, Priority: Visible}
	a, b := wait(t, s, r), wait(t, s, r)
	a(Result{Secondary: true, RetryAfter: 2 * time.Minute})
	long := s.Status().GraphQL.PausedUntil
	b(Result{Secondary: true, RetryAfter: time.Second})
	if got := s.Status().GraphQL.PausedUntil; !got.Equal(long) {
		t.Errorf("paused until %v, want %v", got, long)
	}
}

func TestFilesGoBesideTheReads(t *testing.T) {
	s := New(Options{Reads: 1, Files: 1})
	read := wait(t, s, Request{API: GraphQL, Priority: Visible})
	// the reads are all taken, and a file still goes
	file := wait(t, s, Request{API: Files, Priority: Visible})
	got := make(chan struct{})
	go func() {
		wait(t, s, Request{API: Files, Priority: Visible})(Result{})
		close(got)
	}()
	select {
	case <-got:
		t.Fatal("a second file went while one ran")
	case <-time.After(50 * time.Millisecond):
	}
	file(Result{})
	select {
	case <-got:
	case <-time.After(time.Second):
		t.Fatal("the second file did not go")
	}
	read(Result{})
	if st := s.Status(); st.Running != 0 || st.Sent != 3 {
		t.Errorf("status %+v", st)
	}
}

func TestUsageCountsPointsByAPIAndPriority(t *testing.T) {
	s := New(Options{})
	for _, r := range []struct {
		req  Request
		cost int
	}{
		{Request{API: GraphQL, Priority: User}, 2},
		{Request{API: GraphQL, Priority: Background}, 1},
		{Request{API: GraphQL, Priority: Background}, 3},
		{Request{API: REST, Priority: Visible}, 1},
	} {
		wait(t, s, r.req)(Result{Cost: r.cost})
	}
	u := s.Usage()
	if u.Points[GraphQL][User] != 2 || u.Points[GraphQL][Background] != 4 || u.Requests[GraphQL][Background] != 2 ||
		u.Requests[REST][Visible] != 1 || u.Points[GraphQL][Visible] != 0 {
		t.Errorf("%+v", u)
	}
}
