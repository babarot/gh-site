package bulk

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/babarot/gh-site/internal/github"
	"github.com/babarot/gh-site/internal/logging"
	"github.com/babarot/gh-site/internal/model"
	"github.com/babarot/gh-site/internal/syncer"
)

// fakeSyncer is a made-up GitHub of pull requests and issues: each write
// is kept as "repo#n op", and changes the pull request as GitHub would.
type fakeSyncer struct {
	mu     sync.Mutex
	pulls  map[string]*model.Pull
	issues map[string]model.Issue
	labels map[string][]model.Option
	writes []string
	// onRead changes a pull request when it is read: checks finishing, a
	// push.
	onRead  func(p *model.Pull, reads int)
	reads   map[string]int
	options int
	// busy counts the writes of each repository being made at once.
	busy    map[string]int
	overlap bool
}

func newFake() *fakeSyncer {
	return &fakeSyncer{pulls: map[string]*model.Pull{}, issues: map[string]model.Issue{}, labels: map[string][]model.Option{},
		reads: map[string]int{}, busy: map[string]int{}}
}

func key(repo string, n int) string { return fmt.Sprintf("%s#%d", repo, n) }

func (f *fakeSyncer) pull(repo string, n int, edit func(p *model.Pull)) {
	p := &model.Pull{Item: model.Item{ID: "PR_" + key(repo, n), Repo: repo, Number: n, PR: true, State: "OPEN"},
		HeadOID: "h1", ReviewDecision: "REVIEW_REQUIRED", Mergeable: "MERGEABLE", Checks: model.Checks{State: "SUCCESS"},
		MergeMethods: []string{"MERGE", "SQUASH"}}
	if edit != nil {
		edit(p)
	}
	f.pulls[key(repo, n)] = p
}

func (f *fakeSyncer) Viewer(context.Context) (model.Viewer, error) {
	return model.Viewer{Login: "octocat"}, nil
}

func (f *fakeSyncer) Issue(_ context.Context, repo string, n int) (syncer.IssueView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return syncer.IssueView{Issue: f.issues[key(repo, n)]}, nil
}

func (f *fakeSyncer) ReadPull(ctx context.Context, repo string, n int) (syncer.PullView, error) {
	if err := ctx.Err(); err != nil {
		return syncer.PullView{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.pulls[key(repo, n)]
	if !ok {
		return syncer.PullView{}, errors.New("not found")
	}
	f.reads[key(repo, n)]++
	if f.onRead != nil {
		f.onRead(p, f.reads[key(repo, n)])
	}
	return syncer.PullView{Pull: *p}, nil
}

func (f *fakeSyncer) write(ctx context.Context, repo string, n int, w model.Write) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.mu.Lock()
	f.busy[repo]++
	if f.busy[repo] > 1 {
		f.overlap = true
	}
	f.mu.Unlock()
	time.Sleep(2 * time.Millisecond)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.busy[repo]--
	what := w.Op
	switch {
	case len(w.Add) > 0:
		what += " +" + strings.Join(w.Add, ",")
	case len(w.Remove) > 0:
		what += " -" + strings.Join(w.Remove, ",")
	case w.Event != "":
		what += " " + w.Event
	case w.Method != "":
		what += " " + w.Method
	case w.Option != "":
		what += " " + w.Item + "=" + w.Option
	}
	f.writes = append(f.writes, key(repo, n)+" "+what)
	if p, ok := f.pulls[key(repo, n)]; ok && w.Head != "" && p.HeadOID != w.Head {
		return syncer.ErrHeadMoved
	}
	return nil
}

func (f *fakeSyncer) Write(ctx context.Context, repo string, n int, w model.Write) (syncer.IssueView, error) {
	return syncer.IssueView{}, f.write(ctx, repo, n, w)
}

func (f *fakeSyncer) WritePull(ctx context.Context, repo string, n int, w model.Write) (syncer.PullView, error) {
	if err := f.write(ctx, repo, n, w); err != nil {
		return syncer.PullView{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.pulls[key(repo, n)]
	if !ok {
		return syncer.PullView{}, nil
	}
	switch w.Op {
	case model.OpReview:
		p.ViewerReview, p.ReviewDecision = "APPROVED", "APPROVED"
	case model.OpMerge:
		p.Merged, p.State = true, "MERGED"
	}
	return syncer.PullView{Pull: *p}, nil
}

func (f *fakeSyncer) Options(_ context.Context, repo, kind, q string) ([]model.Option, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.options++
	if kind == github.OptAssignees {
		return []model.Option{{ID: "U_octocat", Name: "octocat"}}, nil
	}
	return f.labels[repo], nil
}

func (f *fakeSyncer) written() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.writes)
}

type fakeInbox struct {
	mu   sync.Mutex
	made []string
}

func (b *fakeInbox) Read(_ context.Context, ids []string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.made = append(b.made, "read "+ids[0])
	return nil
}

func (b *fakeInbox) Done(_ context.Context, ids []string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.made = append(b.made, "done "+ids[0])
	return nil
}

type nopPub struct{}

func (nopPub) Publish(string, string) {}

func newRunner(t *testing.T, f *fakeSyncer) *Runner {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	r := New(ctx, f, &fakeInbox{}, nopPub{}, logging.Discard())
	r.Poll = time.Millisecond
	return r
}

// wait is the job once it has ended.
func wait(t *testing.T, r *Runner, id string) Job {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		j, err := r.Job(id)
		if err != nil {
			t.Fatal(err)
		}
		if j.State != Running {
			return j
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("the job did not end")
	return Job{}
}

func prItem(repo string, n int) Item {
	return Item{Repo: repo, Number: n, ID: "PR_" + key(repo, n), PR: true, Head: "h1"}
}

func steps(it Item) []string {
	var out []string
	for _, s := range it.Steps {
		out = append(out, s.Name)
	}
	return out
}

func TestPlanSaysTheStepsOrWhyNot(t *testing.T) {
	f := newFake()
	f.pull("octo-org/tool", 1, nil)
	f.pull("octo-org/tool", 2, func(p *model.Pull) { p.Checks.State = "PENDING" })
	f.pull("octo-org/tool", 3, func(p *model.Pull) { p.HeadOID = "h2" })
	f.pull("octo-org/tool", 4, func(p *model.Pull) { p.Draft = true })
	f.pull("octo-org/tool", 5, func(p *model.Pull) { p.Mine = true })
	f.pull("octo-org/tool", 6, func(p *model.Pull) { p.ViewerReview, p.ReviewDecision = "APPROVED", "APPROVED" })
	f.pull("octo-org/tool", 7, func(p *model.Pull) { p.Checks.State = "FAILURE" })
	f.pull("octo-org/tool", 8, func(p *model.Pull) { p.Merged, p.State = true, "MERGED" })
	r := newRunner(t, f)
	var items []Item
	for n := 1; n <= 8; n++ {
		items = append(items, prItem("octo-org/tool", n))
	}
	cases := map[string][]string{
		OpApproveMerge: {"approve merge", "approve wait merge", "fail " + SkipMoved, "skip " + SkipDraft,
			"skip " + SkipApproval, "merge", "skip " + SkipFailing, "skip " + SkipMerged},
		OpApprove: {"approve", "approve", "fail " + SkipMoved, "approve", "skip " + SkipOwn, "skip " + SkipApproved,
			"approve", "skip " + SkipMerged},
		OpMerge: {"skip " + SkipApproval, "skip " + SkipApproval, "fail " + SkipMoved, "skip " + SkipDraft,
			"skip " + SkipApproval, "merge", "skip " + SkipFailing, "skip " + SkipMerged},
	}
	for op, want := range cases {
		planned, err := r.Plan(context.Background(), op, items, Args{})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, it := range planned {
			switch it.State {
			case Skipped:
				got = append(got, "skip "+it.Result)
			case Failed:
				got = append(got, "fail "+it.Result)
			default:
				got = append(got, strings.Join(steps(it), " "))
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s:\n got %q\nwant %q", op, got, want)
		}
	}
	planned, _ := r.Plan(context.Background(), OpMerge, items[5:6], Args{})
	if planned[0].Method != "SQUASH" {
		t.Errorf("method = %q, want SQUASH, the first the repository allows of squash, merge, rebase", planned[0].Method)
	}
	if _, err := r.Plan(context.Background(), OpApprove, []Item{{Repo: "octo-org/tool", Number: 1, ID: "I_1"}}, Args{}); err == nil {
		t.Error("an approve of an issue was planned")
	}
}

func TestApproveWaitAndMergeAtTheHeadChosen(t *testing.T) {
	f := newFake()
	f.pull("octo-org/tool", 1, func(p *model.Pull) { p.Checks.State = "PENDING" })
	f.pull("octo-org/tool", 2, func(p *model.Pull) { p.Checks.State = "PENDING" })
	f.onRead = func(p *model.Pull, reads int) {
		if p.Number == 1 && reads >= 3 {
			p.Checks.State = "SUCCESS"
		}
		if p.Number == 2 && reads >= 3 {
			p.HeadOID = "h2" // pushed to while waiting
		}
	}
	r := newRunner(t, f)
	planned, err := r.Plan(context.Background(), OpApproveMerge, []Item{prItem("octo-org/tool", 1), prItem("octo-org/tool", 2)}, Args{})
	if err != nil {
		t.Fatal(err)
	}
	j, err := r.Start(OpApproveMerge, planned, Args{})
	if err != nil {
		t.Fatal(err)
	}
	j = wait(t, r, j.ID)
	want := []string{"octo-org/tool#1 review APPROVE", "octo-org/tool#1 merge SQUASH", "octo-org/tool#2 review APPROVE"}
	if got := f.written(); !slices.Equal(got, want) {
		t.Errorf("writes:\n got %q\nwant %q", got, want)
	}
	if it := j.Items[0]; it.State != Done || it.Steps[2].State != Done {
		t.Errorf("#1 = %+v, want done with every step", it)
	}
	if it := j.Items[1]; it.State != Failed || it.Result != SkipMoved || it.Steps[2].State != Canceled {
		t.Errorf("#2 = %+v, want failed as moved, its merge not made", it)
	}
	if j.State != Done {
		t.Errorf("job = %s, want done", j.State)
	}
}

func TestAStepNotConfirmedIsNotMade(t *testing.T) {
	f := newFake()
	f.pull("octo-org/tool", 1, func(p *model.Pull) { p.ViewerReview, p.ReviewDecision = "APPROVED", "APPROVED" })
	r := newRunner(t, f)
	planned, _ := r.Plan(context.Background(), OpApproveMerge, []Item{prItem("octo-org/tool", 1)}, Args{})
	// dismissed after the user confirmed only the merge
	f.mu.Lock()
	f.pulls["octo-org/tool#1"].ViewerReview, f.pulls["octo-org/tool#1"].ReviewDecision = "DISMISSED", "REVIEW_REQUIRED"
	f.mu.Unlock()
	j, _ := r.Start(OpApproveMerge, planned, Args{})
	j = wait(t, r, j.ID)
	if len(f.written()) != 0 || j.Items[0].State != Failed {
		t.Errorf("writes %q, item %+v: want nothing written and the item failed", f.written(), j.Items[0])
	}
}

func TestCancelStopsWhatIsLeft(t *testing.T) {
	f := newFake()
	f.pull("octo-org/tool", 1, func(p *model.Pull) { p.Checks.State = "PENDING" })
	f.pull("octo-org/tool", 2, nil)
	r := newRunner(t, f)
	r.Poll = time.Hour
	planned, _ := r.Plan(context.Background(), OpApproveMerge, []Item{prItem("octo-org/tool", 1), prItem("octo-org/tool", 2)}, Args{})
	j, _ := r.Start(OpApproveMerge, planned, Args{})
	for {
		now, _ := r.Job(j.ID)
		if now.Items[0].State == Waiting {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if _, err := r.Cancel(j.ID); err != nil {
		t.Fatal(err)
	}
	j = wait(t, r, j.ID)
	if j.State != Canceled || j.Items[0].State != Canceled || j.Items[1].State != Canceled {
		t.Errorf("job %s, items %s and %s: want all canceled", j.State, j.Items[0].State, j.Items[1].State)
	}
	if got := f.written(); !slices.Equal(got, []string{"octo-org/tool#1 review APPROVE"}) {
		t.Errorf("writes = %q, want only the approve made before", got)
	}
	if _, err := r.Cancel("nope"); !errors.Is(err, ErrNoJob) {
		t.Errorf("cancel of no job: %v", err)
	}
}

func TestChecksWaitedForUpToTheLimit(t *testing.T) {
	f := newFake()
	f.pull("octo-org/tool", 1, func(p *model.Pull) {
		p.Checks.State = "PENDING"
		p.ViewerReview = "APPROVED"
		p.ReviewDecision = "APPROVED"
	})
	r := newRunner(t, f)
	r.WaitLimit = 20 * time.Millisecond
	planned, _ := r.Plan(context.Background(), OpMerge, []Item{prItem("octo-org/tool", 1)}, Args{})
	j, _ := r.Start(OpMerge, planned, Args{})
	j = wait(t, r, j.ID)
	if it := j.Items[0]; it.State != Failed || !strings.HasPrefix(it.Result, "Checks did not finish") {
		t.Errorf("item = %+v, want failed for the checks", it)
	}
}

func TestOneWriteEachLooksUpIDsOnceAndKeepsARepositoryInOrder(t *testing.T) {
	f := newFake()
	f.labels["octo-org/tool"] = []model.Option{{ID: "L_bug_tool", Name: "bug"}, {ID: "L_bugs", Name: "bugs"}}
	f.labels["octocat/hello"] = []model.Option{{ID: "L_bug_hello", Name: "Bug"}}
	r := newRunner(t, f)
	items := []Item{
		{Repo: "octo-org/tool", Number: 1, ID: "I_1"},
		{Repo: "octocat/hello", Number: 2, ID: "I_2"},
		{Repo: "octo-org/tool", Number: 3, ID: "PR_3", PR: true},
		{Repo: "octo-org/empty", Number: 4, ID: "I_4"},
	}
	j, err := r.Start(OpAddLabel, items, Args{Label: "bug"})
	if err != nil {
		t.Fatal(err)
	}
	j = wait(t, r, j.ID)
	got := f.written()
	slices.Sort(got)
	want := []string{"octo-org/tool#1 labels +L_bug_tool", "octo-org/tool#3 labels +L_bug_tool", "octocat/hello#2 labels +L_bug_hello"}
	if !slices.Equal(got, want) {
		t.Errorf("writes:\n got %q\nwant %q", got, want)
	}
	if f.options != 3 {
		t.Errorf("labels looked up %d times, want once a repository", f.options)
	}
	if it := j.Items[3]; it.State != Failed || it.Result != "No label bug in octo-org/empty" {
		t.Errorf("item = %+v, want failed for the missing label", it)
	}
	if f.overlap {
		t.Error("two writes of one repository were made at once")
	}

	j, _ = r.Start(OpAssign, items[:1], Args{})
	wait(t, r, j.ID)
	if got := f.written(); got[len(got)-1] != "octo-org/tool#1 assignees +U_octocat" {
		t.Errorf("assign wrote %q", got[len(got)-1])
	}
}

func TestSetFieldOnlyOnTheProjectsItems(t *testing.T) {
	f := newFake()
	f.issues["octo-org/tool#1"] = model.Issue{Projects: []model.ProjectItem{{ItemID: "PVTI_1", ProjectID: "PVT_1"}}}
	f.issues["octo-org/tool#2"] = model.Issue{}
	r := newRunner(t, f)
	items := []Item{{Repo: "octo-org/tool", Number: 1, ID: "I_1"}, {Repo: "octo-org/tool", Number: 2, ID: "I_2"}}
	j, _ := r.Start(OpSetField, items, Args{Project: "PVT_1", Field: "F_1", Option: "O_1"})
	j = wait(t, r, j.ID)
	if got := f.written(); !slices.Equal(got, []string{"octo-org/tool#1 setField PVTI_1=O_1"}) {
		t.Errorf("writes = %q", got)
	}
	if j.Items[1].Result != "Not in the Project" {
		t.Errorf("#2 = %+v", j.Items[1])
	}
}

func TestNotificationsMarked(t *testing.T) {
	f := newFake()
	in := &fakeInbox{}
	r := New(context.Background(), f, in, nopPub{}, logging.Discard())
	j, err := r.Start(OpDone, []Item{{Thread: "1"}, {Thread: "2"}}, Args{})
	if err != nil {
		t.Fatal(err)
	}
	wait(t, r, j.ID)
	in.mu.Lock()
	defer in.mu.Unlock()
	if !slices.Equal(in.made, []string{"done 1", "done 2"}) {
		t.Errorf("marked %q", in.made)
	}
}

func TestJobsListedNewestFirstAndSeenOnceEnded(t *testing.T) {
	f := newFake()
	f.pull("octo-org/tool", 1, func(p *model.Pull) { p.Checks.State = "PENDING" })
	f.pull("octo-org/tool", 2, nil)
	r := newRunner(t, f)
	r.Poll = time.Hour
	planned, _ := r.Plan(context.Background(), OpMerge, []Item{prItem("octo-org/tool", 2)}, Args{})
	first, _ := r.Start(OpMerge, planned, Args{})
	wait(t, r, first.ID)
	planned, _ = r.Plan(context.Background(), OpApproveMerge, []Item{prItem("octo-org/tool", 1)}, Args{})
	second, _ := r.Start(OpApproveMerge, planned, Args{})
	jobs := r.Jobs()
	if len(jobs) != 2 || jobs[0].ID != second.ID || jobs[1].ID != first.ID {
		t.Fatalf("jobs = %v, want the second first", jobs)
	}
	r.See()
	for _, j := range r.Jobs() {
		if j.ID == first.ID && !j.Seen {
			t.Error("the ended job is not seen")
		}
		if j.ID == second.ID && j.Seen {
			t.Error("the running job was seen before it ended")
		}
	}
	_, _ = r.Cancel(second.ID)
	wait(t, r, second.ID)
}
