// Package bulk runs one change on many issues and pull requests: a job,
// with the steps of each item, run in the background so it goes on when
// the page that started it is closed. Pull requests are approved and
// merged only at the head they were chosen at, deciding each next step on
// what the pull request is after the last.
package bulk

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/babarot/gh-site/internal/github"
	"github.com/babarot/gh-site/internal/logging"
	"github.com/babarot/gh-site/internal/model"
	"github.com/babarot/gh-site/internal/sched"
	"github.com/babarot/gh-site/internal/syncer"
)

// Syncer reads and writes issues and pull requests.
type Syncer interface {
	Viewer(ctx context.Context) (model.Viewer, error)
	Issue(ctx context.Context, repo string, number int) (syncer.IssueView, error)
	ReadPull(ctx context.Context, repo string, number int) (syncer.PullView, error)
	Write(ctx context.Context, repo string, number int, w model.Write) (syncer.IssueView, error)
	WritePull(ctx context.Context, repo string, number int, w model.Write) (syncer.PullView, error)
	Options(ctx context.Context, repo, kind, q string) ([]model.Option, error)
}

// Inbox marks notification threads read or done.
type Inbox interface {
	Read(ctx context.Context, ids []string) error
	Done(ctx context.Context, ids []string) error
}

// Publisher tells the open pages what changed.
type Publisher interface {
	Publish(kind, key string)
}

// Changed is the event of a job that moved on, keyed by its ID.
const Changed = "bulk"

// The states of a job, an item and a step.
const (
	Pending  = "pending"
	Running  = "running"
	Waiting  = "waiting"
	Done     = "done"
	Skipped  = "skipped"
	Failed   = "failed"
	Canceled = "canceled"
)

// MaxItems is the most items a job takes.
const MaxItems = 100

// Item is an issue, a pull request or a notification thread of a job.
type Item struct {
	Repo   string
	Number int
	// ID is the issue's or pull request's node ID.
	ID string
	PR bool
	// Head is the commit a pull request was chosen at: it is approved and
	// merged only while its head is still that one.
	Head string
	// Thread is a notification thread's ID, for OpRead and OpDone.
	Thread string
	// Method is how a pull request is merged.
	Method string
	Steps  []Step
	State  string
	// Result says why an item was skipped or failed.
	Result string
}

// Step is one write, or the wait for checks, of an item.
type Step struct {
	Name, State string
}

// Args are what an op is made with: the label's name, the comment's body,
// the Project field's option.
type Args struct {
	Label, Body            string
	Project, Field, Option string
}

// Job is one op on its items.
type Job struct {
	ID      string
	Op      string
	Args    Args
	Items   []Item
	State   string
	Started time.Time
	Ended   time.Time
	// Seen is whether the job was looked at after it ended.
	Seen bool
}

// Defaults of a Runner.
const (
	// DefaultPoll is how often a pull request waited on is read again.
	DefaultPoll = 30 * time.Second
	// DefaultWaitLimit is how long checks are waited for.
	DefaultWaitLimit = 30 * time.Minute
	// keepJobs is how long a finished job is kept to be looked at again.
	keepJobs = 24 * time.Hour
)

// Runner runs the jobs, each in the background of the server's context.
type Runner struct {
	ctx context.Context
	sy  Syncer
	in  Inbox
	pub Publisher
	log *slog.Logger
	now func() time.Time
	// Poll and WaitLimit are DefaultPoll and DefaultWaitLimit unless set
	// before the first job.
	Poll, WaitLimit time.Duration

	mu   sync.Mutex
	seq  int
	jobs map[string]*job
}

type job struct {
	Job
	cancel context.CancelFunc
	// seq orders the jobs as they were started
	seq int
}

// New makes a Runner whose jobs stop when ctx ends.
func New(ctx context.Context, sy Syncer, in Inbox, pub Publisher, log *slog.Logger) *Runner {
	return &Runner{ctx: ctx, sy: sy, in: in, pub: pub, log: log, now: time.Now,
		Poll: DefaultPoll, WaitLimit: DefaultWaitLimit, jobs: map[string]*job{}}
}

// ErrNoJob is returned for a job that is not, or no longer, kept.
var ErrNoJob = errors.New("no such job")

// check says what is wrong with an op on items, before anything is read.
func check(op string, items []Item, args Args) error {
	switch {
	case !slices.Contains(Ops, op):
		return fmt.Errorf("no such op: %q", op)
	case len(items) == 0 || len(items) > MaxItems:
		return fmt.Errorf("a job takes 1 to %d items", MaxItems)
	case (op == OpAddLabel || op == OpRemoveLabel) && args.Label == "":
		return errors.New("no label")
	case op == OpComment && strings.TrimSpace(args.Body) == "":
		return errors.New("no comment")
	case op == OpSetField && (args.Project == "" || args.Field == ""):
		return errors.New("no Project field")
	}
	for _, it := range items {
		thread := op == OpRead || op == OpDone
		switch {
		case thread && it.Thread == "":
			return errors.New("a notification needs its thread")
		case !thread && (it.Repo == "" || it.Number < 1 || it.ID == ""):
			return errors.New("an item needs its repository, number and ID")
		case slices.Contains(PullOps, op) && (!it.PR || it.Head == ""):
			return fmt.Errorf("%s#%d: %s takes pull requests at a head", it.Repo, it.Number, op)
		case op == OpSetField && it.PR:
			return fmt.Errorf("%s#%d: a Project field is set on issues only", it.Repo, it.Number)
		}
	}
	return nil
}

// Plan says what op would do to each item as it is now: the steps, or why
// it is skipped. Pull requests are read again from GitHub for it.
func (r *Runner) Plan(ctx context.Context, op string, items []Item, args Args) ([]Item, error) {
	if err := check(op, items, args); err != nil {
		return nil, err
	}
	out := make([]Item, len(items))
	for i, it := range items {
		it.Steps, it.State, it.Result = nil, Pending, ""
		if !slices.Contains(PullOps, op) {
			it.Steps = []Step{{Name: op, State: Pending}}
			out[i] = it
			continue
		}
		v, err := r.sy.ReadPull(ctx, it.Repo, it.Number)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			it.State, it.Result = Skipped, "Could not be read: "+err.Error()
			out[i] = it
			continue
		}
		steps, skip := planPull(op, v.Pull, it.Head)
		switch {
		case skip == SkipMoved:
			// what was chosen, or what an AI read and proposed, is no
			// longer what is there: a failure, not a step left out
			it.State, it.Result = Failed, skip
		case skip != "":
			it.State, it.Result = Skipped, skip
		}
		for _, s := range steps {
			it.Steps = append(it.Steps, Step{Name: s, State: Pending})
		}
		if slices.Contains(steps, StepMerge) {
			it.Method = method(v.Pull.DefaultMethod, v.Pull.MergeMethods)
		}
		out[i] = it
	}
	return out, nil
}

// Start begins op on the items as the user confirmed them: their steps
// are the most each is written to. Items with no steps are skipped.
func (r *Runner) Start(op string, items []Item, args Args) (Job, error) {
	if err := check(op, items, args); err != nil {
		return Job{}, err
	}
	ctx, cancel := context.WithCancel(sched.WithPriority(r.ctx, sched.User))
	r.mu.Lock()
	r.seq++
	j := &job{Job: Job{ID: strconv.FormatInt(r.now().UnixMilli(), 36) + "-" + strconv.Itoa(r.seq), Op: op, Args: args,
		State: Running, Started: r.now()}, cancel: cancel, seq: r.seq}
	for _, it := range items {
		it.State, it.Result = Pending, ""
		if !slices.Contains(PullOps, op) {
			it.Steps = []Step{{Name: op}}
		}
		if len(it.Steps) == 0 {
			it.State, it.Result = Skipped, "Nothing to do"
		}
		steps := make([]Step, len(it.Steps))
		for i, s := range it.Steps {
			steps[i] = Step{Name: s.Name, State: Pending}
		}
		it.Steps = steps
		j.Items = append(j.Items, it)
	}
	for id, old := range r.jobs {
		if old.State != Running && r.now().Sub(old.Ended) > keepJobs {
			delete(r.jobs, id)
		}
	}
	r.jobs[j.ID] = j
	snap := r.copy(j)
	r.mu.Unlock()
	r.log.Info("bulk job started", "job", j.ID, "op", op, "items", len(items))
	go r.run(ctx, j)
	return snap, nil
}

// Job is the job id as it is now.
func (r *Runner) Job(id string) (Job, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	j, ok := r.jobs[id]
	if !ok {
		return Job{}, ErrNoJob
	}
	return r.copy(j), nil
}

// Jobs are the jobs kept, the newest first.
func (r *Runner) Jobs() []Job {
	r.mu.Lock()
	defer r.mu.Unlock()
	kept := make([]*job, 0, len(r.jobs))
	for _, j := range r.jobs {
		kept = append(kept, j)
	}
	slices.SortFunc(kept, func(a, b *job) int { return b.seq - a.seq })
	out := make([]Job, len(kept))
	for i, j := range kept {
		out[i] = r.copy(j)
	}
	return out
}

// See marks the jobs that ended as looked at, so they are no longer
// counted as new, and tells the pages.
func (r *Runner) See() {
	r.mu.Lock()
	n := 0
	for _, j := range r.jobs {
		if j.State != Running && !j.Seen {
			j.Seen = true
			n++
		}
	}
	r.mu.Unlock()
	if n > 0 {
		r.pub.Publish(Changed, "")
	}
}

// Cancel stops the job id: the items not begun are canceled; what was
// written stays.
func (r *Runner) Cancel(id string) (Job, error) {
	r.mu.Lock()
	j, ok := r.jobs[id]
	r.mu.Unlock()
	if !ok {
		return Job{}, ErrNoJob
	}
	j.cancel()
	return r.Job(id)
}

func (r *Runner) copy(j *job) Job {
	c := j.Job
	c.Items = make([]Item, len(j.Items))
	for i, it := range j.Items {
		it.Steps = slices.Clone(it.Steps)
		c.Items[i] = it
	}
	return c
}

// set changes the job under the lock, and tells the pages.
func (r *Runner) set(j *job, f func()) {
	r.mu.Lock()
	f()
	r.mu.Unlock()
	r.pub.Publish(Changed, j.ID)
}

// run runs the items of each repository one after another, and the
// repositories side by side: a merge moves its base branch on, which
// changes whether the next pull request of the repository may be merged.
// The writes themselves still go one at a time, with a gap between them.
func (r *Runner) run(ctx context.Context, j *job) {
	defer j.cancel()
	groups := map[string][]int{}
	var order []string
	for i, it := range j.Items {
		key := strings.ToLower(it.Repo)
		if _, ok := groups[key]; !ok {
			order = append(order, key)
		}
		groups[key] = append(groups[key], i)
	}
	ids := &resolved{}
	var wg sync.WaitGroup
	for _, key := range order {
		wg.Go(func() {
			for _, i := range groups[key] {
				r.item(ctx, j, i, ids)
			}
		})
	}
	wg.Wait()
	counts := map[string]int{}
	r.set(j, func() {
		j.State, j.Ended = Done, r.now()
		if ctx.Err() != nil && r.ctx.Err() == nil {
			j.State = Canceled
		}
		for _, it := range j.Items {
			counts[it.State]++
		}
	})
	r.log.Info("bulk job ended", "job", j.ID, "state", j.State, "done", counts[Done], "failed", counts[Failed],
		"skipped", counts[Skipped], "canceled", counts[Canceled])
}

// item runs the steps of the item i.
func (r *Runner) item(ctx context.Context, j *job, i int, ids *resolved) {
	var it Item
	r.set(j, func() {
		it = j.Items[i]
		if it.State == Pending {
			if ctx.Err() != nil {
				j.Items[i].State = Canceled
			} else {
				j.Items[i].State = Running
			}
		}
	})
	if it.State != Pending || ctx.Err() != nil {
		return
	}
	var err error
	if slices.Contains(PullOps, j.Op) {
		err = r.pull(ctx, j, i)
	} else {
		err = r.once(ctx, j, i, ids)
	}
	name := it.Repo + "#" + strconv.Itoa(it.Number)
	if it.Thread != "" {
		name = "thread " + it.Thread
	}
	r.set(j, func() {
		item := &j.Items[i]
		switch {
		case err == nil:
			item.State = Done
		case ctx.Err() != nil && errors.Is(err, ctx.Err()):
			item.State, item.Result = Canceled, "Canceled"
		default:
			item.State, item.Result = Failed, why(err)
		}
		for k := range item.Steps {
			if item.Steps[k].State == Running {
				item.Steps[k].State = item.State
			}
			if item.Steps[k].State == Pending && item.State != Done {
				item.Steps[k].State = Canceled
			}
		}
	})
	if err != nil {
		r.log.Info("bulk item not made", "job", j.ID, logging.KeyItem, name, logging.KeyErr, err.Error())
	}
}

// why is what the page says of a failed item.
func why(err error) string {
	if s, ok := errors.AsType[stop](err); ok {
		return string(s)
	}
	if errors.Is(err, syncer.ErrHeadMoved) {
		return SkipMoved
	}
	return err.Error()
}

// stop is the reason a pull request is no longer written to.
type stop string

func (s stop) Error() string { return string(s) }

// step marks the item's step name as state.
func (r *Runner) step(j *job, i int, name, state string) {
	r.set(j, func() {
		for k, s := range j.Items[i].Steps {
			if s.Name == name && s.State != Done {
				j.Items[i].Steps[k].State = state
				break
			}
		}
	})
}

// pull approves, waits for and merges the pull request i, deciding each
// step again on what it is after the last.
func (r *Runner) pull(ctx context.Context, j *job, i int) error {
	r.mu.Lock()
	it := j.Items[i]
	r.mu.Unlock()
	allowed := map[string]bool{}
	for _, s := range it.Steps {
		allowed[s.Name] = true
	}
	v, err := r.sy.ReadPull(ctx, it.Repo, it.Number)
	if err != nil {
		return err
	}
	p := v.Pull
	var waitSince time.Time
	for {
		step, skip, done := next(j.Op, p, it.Head)
		switch {
		case done:
			return nil
		case skip != "":
			return stop(skip)
		case !allowed[step]:
			return stop("Now needs to " + step + ", which was not confirmed")
		}
		if step != StepWait && !waitSince.IsZero() {
			r.step(j, i, StepWait, Done)
			r.set(j, func() { j.Items[i].State = Running })
			waitSince = time.Time{}
		}
		switch step {
		case StepApprove:
			r.step(j, i, step, Running)
			v, err = r.sy.WritePull(ctx, it.Repo, it.Number, model.Write{Op: model.OpReview, ID: p.ID, Head: it.Head, Event: "APPROVE"})
			if err != nil {
				return err
			}
			r.step(j, i, step, Done)
			allowed[StepApprove] = false
			p = v.Pull
		case StepMerge:
			r.step(j, i, step, Running)
			v, err = r.sy.WritePull(ctx, it.Repo, it.Number, model.Write{Op: model.OpMerge, ID: p.ID, Head: it.Head, Method: it.Method})
			if err != nil {
				return err
			}
			r.step(j, i, step, Done)
			return nil
		case StepWait:
			if waitSince.IsZero() {
				waitSince = r.now()
				r.step(j, i, step, Running)
				r.set(j, func() { j.Items[i].State = Waiting })
			}
			if r.now().Sub(waitSince) >= r.WaitLimit {
				return stop("Checks did not finish in " + r.WaitLimit.String())
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(r.Poll):
			}
			v, err = r.sy.ReadPull(sched.WithPriority(ctx, sched.Visible), it.Repo, it.Number)
			if err != nil {
				return err
			}
			p = v.Pull
			r.set(j, func() { j.Items[i].State = Waiting })
		}
	}
}

// resolved are the label and assignee IDs of the repositories, looked up
// once for a job.
type resolved struct {
	mu  sync.Mutex
	ids map[string]string
}

func (s *resolved) get(ctx context.Context, key string, f func(ctx context.Context) (string, error)) (string, error) {
	s.mu.Lock()
	id, ok := s.ids[key]
	s.mu.Unlock()
	if ok {
		return id, nil
	}
	id, err := f(ctx)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	if s.ids == nil {
		s.ids = map[string]string{}
	}
	s.ids[key] = id
	s.mu.Unlock()
	return id, nil
}

// option finds the ID of the label or assignable user name in repo.
func (r *Runner) option(ctx context.Context, ids *resolved, repo, kind, name string) (string, error) {
	return ids.get(ctx, strings.ToLower(repo+" "+kind+" "+name), func(ctx context.Context) (string, error) {
		opts, err := r.sy.Options(ctx, repo, kind, name)
		if err != nil {
			return "", err
		}
		for _, o := range opts {
			if strings.EqualFold(o.Name, name) {
				return o.ID, nil
			}
		}
		what := "label"
		if kind == github.OptAssignees {
			what = "assignable user"
		}
		return "", stop(fmt.Sprintf("No %s %s in %s", what, name, repo))
	})
}

// once makes the one write of an op that is the same on every item.
func (r *Runner) once(ctx context.Context, j *job, i int, ids *resolved) error {
	r.mu.Lock()
	it := j.Items[i]
	r.mu.Unlock()
	r.step(j, i, j.Op, Running)
	if j.Op == OpRead || j.Op == OpDone {
		if j.Op == OpRead {
			return r.in.Read(ctx, []string{it.Thread})
		}
		return r.in.Done(ctx, []string{it.Thread})
	}
	w := model.Write{ID: it.ID}
	switch j.Op {
	case OpAddLabel, OpRemoveLabel:
		id, err := r.option(ctx, ids, it.Repo, github.OptLabels, j.Args.Label)
		if err != nil {
			return err
		}
		w.Op = model.OpLabels
		if j.Op == OpAddLabel {
			w.Add = []string{id}
		} else {
			w.Remove = []string{id}
		}
	case OpAssign, OpUnassign:
		me, err := r.sy.Viewer(ctx)
		if err != nil {
			return err
		}
		id, err := r.option(ctx, ids, it.Repo, github.OptAssignees, me.Login)
		if err != nil {
			return err
		}
		w.Op = model.OpAssignees
		if j.Op == OpAssign {
			w.Add = []string{id}
		} else {
			w.Remove = []string{id}
		}
	case OpComment:
		w.Op, w.Body = model.OpComment, j.Args.Body
	case OpClose:
		w.Op = model.OpClose
	case OpReopen:
		w.Op = model.OpReopen
	case OpSetField:
		v, err := r.sy.Issue(ctx, it.Repo, it.Number)
		if err != nil {
			return err
		}
		item := ""
		for _, p := range v.Issue.Projects {
			if p.ProjectID == j.Args.Project {
				item = p.ItemID
			}
		}
		if item == "" {
			return stop("Not in the Project")
		}
		w.Op, w.Target, w.Item, w.Field, w.Option = model.OpSetField, j.Args.Project, item, j.Args.Field, j.Args.Option
	}
	var err error
	if it.PR {
		_, err = r.sy.WritePull(ctx, it.Repo, it.Number, w)
	} else {
		_, err = r.sy.Write(ctx, it.Repo, it.Number, w)
	}
	if err == nil {
		r.step(j, i, j.Op, Done)
	}
	return err
}
