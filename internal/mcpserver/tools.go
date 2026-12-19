package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/net/html"

	"github.com/babarot/gh-site/internal/model"
	"github.com/babarot/gh-site/internal/sched"
)

// The ops a proposal may make: the bulk changes made to issues and pull
// requests (internal/bulk's, which a test keeps the same).
var (
	proposalOps = []string{"approveMerge", "approve", "merge", "addLabel", "removeLabel", "assign", "unassign",
		"comment", "close", "reopen", "setField"}
	pinnedOps = []string{"approveMerge", "approve", "merge"}
)

var (
	repoName = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})/[A-Za-z0-9._-]{1,100}$`)
	oid      = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// Limits of what a tool answers.
const (
	maxItems = 100
	// maxProposed is the most items one proposal may hold: more are to be
	// proposed in parts, which the user can check one at a time.
	maxProposed = 50
	maxEvents   = 20
	maxText     = 8000
	maxPatch    = 3000 // lines
)

// Read is when data was read from GitHub, and how long ago.
type Read struct {
	FetchedAt string `json:"fetched_at,omitempty" jsonschema:"when gh-site read it from GitHub"`
	Age       string `json:"age,omitempty" jsonschema:"how long ago that was"`
}

func (s *Server) read(at time.Time) Read {
	if at.IsZero() {
		return Read{}
	}
	return Read{FetchedAt: at.UTC().Format(time.RFC3339), Age: s.now().Sub(at).Round(time.Second).String()}
}

// Item is an issue or a pull request in a list.
type Item struct {
	Repo      string   `json:"repo"`
	Number    int      `json:"number"`
	PR        bool     `json:"pr"`
	State     string   `json:"state"`
	Draft     bool     `json:"draft,omitempty"`
	Title     string   `json:"title"`
	Author    string   `json:"author"`
	Labels    []string `json:"labels,omitempty"`
	Assignees []string `json:"assignees,omitempty"`
	Comments  int      `json:"comments"`
	UpdatedAt string   `json:"updated_at"`
}

func itemOf(it model.Item) Item {
	o := Item{Repo: it.Repo, Number: it.Number, PR: it.PR, State: it.State, Draft: it.Draft, Title: it.Title, Author: it.Author,
		Assignees: it.Assignees, Comments: it.Comments, UpdatedAt: it.UpdatedAt.UTC().Format(time.RFC3339)}
	for _, l := range it.Labels {
		o.Labels = append(o.Labels, l.Name)
	}
	return o
}

type searchIn struct {
	Query string `json:"query" jsonschema:"a GitHub search query, as on github.com/issues: is:open is:pr review-requested:@me, repo:owner/name label:bug, ..."`
	Limit int    `json:"limit,omitempty" jsonschema:"the most items to return, up to 100; 30 when not given"`
}

type searchOut struct {
	Query string `json:"query"`
	Total int    `json:"total" jsonschema:"how many GitHub says match, also those not returned"`
	Items []Item `json:"items"`
	Read
}

type getIn struct {
	Repo   string `json:"repo" jsonschema:"owner/name"`
	Number int    `json:"number"`
}

// Event is one thing that happened to an issue or pull request.
type Event struct {
	Kind  string `json:"kind"`
	Actor string `json:"actor,omitempty"`
	At    string `json:"at"`
	Text  string `json:"text,omitempty"`
}

// Checks are a pull request's checks.
type Checks struct {
	State   string   `json:"state" jsonschema:"SUCCESS, FAILURE, PENDING, ERROR, EXPECTED, or empty for none"`
	Total   int      `json:"total"`
	Failing []string `json:"failing,omitempty"`
	Running []string `json:"running,omitempty"`
}

type getOut struct {
	Item
	URL         string   `json:"url"`
	StateReason string   `json:"state_reason,omitempty"`
	Milestone   string   `json:"milestone,omitempty"`
	Body        string   `json:"body"`
	CreatedAt   string   `json:"created_at"`
	Events      []Event  `json:"events" jsonschema:"the latest events and comments, oldest first"`
	EventsTotal int      `json:"events_total"`
	Projects    []string `json:"projects,omitempty"`
	// of a pull request
	BaseRef        string   `json:"base_ref,omitempty"`
	HeadRef        string   `json:"head_ref,omitempty"`
	HeadRefOid     string   `json:"head_ref_oid,omitempty" jsonschema:"the commit the pull request's head is at: pass it to propose_actions"`
	Merged         bool     `json:"merged,omitempty"`
	Mergeable      string   `json:"mergeable,omitempty"`
	MergeState     string   `json:"merge_state,omitempty"`
	ReviewDecision string   `json:"review_decision,omitempty"`
	ViewerReview   string   `json:"viewer_review,omitempty"`
	Reviewers      []string `json:"reviewers,omitempty"`
	Checks         *Checks  `json:"checks,omitempty"`
	Additions      int      `json:"additions,omitempty"`
	Deletions      int      `json:"deletions,omitempty"`
	ChangedFiles   int      `json:"changed_files,omitempty"`
	Mine           bool     `json:"mine,omitempty" jsonschema:"the viewer's own pull request, which they cannot approve"`
	Read
}

type diffIn struct {
	Repo   string `json:"repo" jsonschema:"owner/name"`
	Number int    `json:"number"`
	Path   string `json:"path,omitempty" jsonschema:"a file's path, to return its patch; the list of files when not given"`
}

// File is a changed file of a pull request.
type File struct {
	Path      string `json:"path"`
	OldPath   string `json:"old_path,omitempty"`
	Status    string `json:"status"`
	Binary    bool   `json:"binary,omitempty"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
}

type diffOut struct {
	Head  string `json:"head" jsonschema:"the head commit the diff is of"`
	Base  string `json:"base"`
	Files []File `json:"files"`
	Path  string `json:"path,omitempty"`
	Patch string `json:"patch,omitempty" jsonschema:"the file's unified diff"`
	Cut   bool   `json:"cut,omitempty" jsonschema:"the patch was too long and was cut"`
}

type reposIn struct {
	Query string `json:"query,omitempty" jsonschema:"words in the owner/name"`
	Limit int    `json:"limit,omitempty" jsonschema:"the most to return, up to 100; 30 when not given"`
}

// Repo is a repository the user can read.
type Repo struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Private     bool   `json:"private,omitempty"`
	Archived    bool   `json:"archived,omitempty"`
	Favorite    bool   `json:"favorite,omitempty"`
	Recent      bool   `json:"recent,omitempty" jsonschema:"opened lately in gh-site"`
	PushedAt    string `json:"pushed_at,omitempty"`
}

type reposOut struct {
	Repos []Repo `json:"repos"`
	Total int    `json:"total"`
}

type inboxIn struct {
	All bool `json:"all,omitempty" jsonschema:"also the notifications already read"`
}

// Notification is one of the user's GitHub notifications.
type Notification struct {
	Repo      string `json:"repo"`
	Kind      string `json:"kind"`
	Number    int    `json:"number,omitempty"`
	Title     string `json:"title"`
	State     string `json:"state,omitempty"`
	Reason    string `json:"reason"`
	Unread    bool   `json:"unread"`
	UpdatedAt string `json:"updated_at"`
}

type inboxOut struct {
	Notifications []Notification `json:"notifications"`
	Read
}

type viewerOut struct {
	Login string   `json:"login"`
	Name  string   `json:"name,omitempty"`
	Orgs  []string `json:"orgs,omitempty"`
}

type proposedIn struct {
	Repo       string `json:"repo" jsonschema:"owner/name"`
	Number     int    `json:"number"`
	HeadRefOid string `json:"head_ref_oid,omitempty" jsonschema:"for approve and merge: the head_ref_oid get_item gave"`
}

type proposeIn struct {
	Op      string       `json:"op" jsonschema:"approveMerge, approve, merge, addLabel, removeLabel, assign (the viewer), unassign, comment, close, reopen or setField (issues only)"`
	Items   []proposedIn `json:"items" jsonschema:"the issues or pull requests, up to 50"`
	Label   string       `json:"label,omitempty" jsonschema:"for addLabel and removeLabel: the label's name"`
	Body    string       `json:"body,omitempty" jsonschema:"for comment: the comment, in Markdown"`
	Project string       `json:"project,omitempty" jsonschema:"for setField: the Project's node ID"`
	Field   string       `json:"field,omitempty" jsonschema:"for setField: the single select field's node ID"`
	Option  string       `json:"option,omitempty" jsonschema:"for setField: the option's ID"`
	Summary string       `json:"summary,omitempty" jsonschema:"one line for the user: why"`
}

// ProposeResult is what propose_actions answers. A conversation's page
// reads it from the tool's result to show the proposal.
type ProposeResult struct {
	ID    string `json:"id"`
	Items int    `json:"items"`
	Note  string `json:"note"`
	// Proposal is what was kept, as gh-site read it: what a conversation's
	// page shows, not what the AI says of it.
	Proposal ProposalResult `json:"proposal"`
}

// ProposalResult is a proposal as gh-site kept it.
type ProposalResult struct {
	Op      string               `json:"op"`
	Label   string               `json:"label,omitempty"`
	Body    string               `json:"body,omitempty"`
	Project string               `json:"project,omitempty"`
	Field   string               `json:"field,omitempty"`
	Option  string               `json:"option,omitempty"`
	Summary string               `json:"summary,omitempty"`
	Items   []ProposedItemResult `json:"items"`
}

// ProposedItemResult is an item of a proposal.
type ProposedItemResult struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	ID     string `json:"id"`
	PR     bool   `json:"pr"`
	Title  string `json:"title"`
	Head   string `json:"head_ref_oid,omitempty"`
}

type approveIn struct {
	ToolName  string         `json:"tool_name"`
	Input     map[string]any `json:"input,omitempty"`
	ToolUseID string         `json:"tool_use_id,omitempty"`
}

// ErrExternal is the answer of approve_tool_use to an AI gh-site did not
// start.
var ErrExternal = errors.New("approve_tool_use answers only a CLI gh-site started in a conversation")

func (s *Server) addTools(srv *mcp.Server, c caller) {
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	add(s, srv, c, &mcp.Tool{Name: "search_items", Annotations: ro,
		Description: "Find issues and pull requests with a GitHub search query. Answers from gh-site's cache when it is fresh."}, s.search)
	add(s, srv, c, &mcp.Tool{Name: "get_item", Annotations: ro,
		Description: "Read one issue or pull request: its body, latest events and comments, and for a pull request its checks, reviews, mergeability and head_ref_oid."}, s.get)
	add(s, srv, c, &mcp.Tool{Name: "get_diff", Annotations: ro,
		Description: "List the files a pull request changes, or with path, read one file's patch."}, s.diff)
	add(s, srv, c, &mcp.Tool{Name: "list_repos", Annotations: ro,
		Description: "List the repositories the user can read, favorites and those opened lately first."}, s.repos)
	add(s, srv, c, &mcp.Tool{Name: "list_inbox", Annotations: ro,
		Description: "List the user's unread GitHub notifications, or with all, every one held."}, s.inbox)
	add(s, srv, c, &mcp.Tool{Name: "viewer", Annotations: ro,
		Description: "The user gh-site is logged in as, and their organizations."}, s.viewer)
	add(s, srv, c, &mcp.Tool{Name: "propose_actions",
		Description: "Propose a change to issues or pull requests. Nothing is changed: the user sees the proposal in gh-site, reviews it and runs it there. Pass each pull request's head_ref_oid from get_item for approve and merge."},
		func(ctx context.Context, c caller, in proposeIn) (ProposeResult, error) {
			return s.proposeTool(ctx, c, in)
		})
	approve := &mcp.Tool{Name: "approve_tool_use",
		Description: "Asks the user whether a tool may be used. Only for a CLI gh-site started; it answers others with an error."}
	// Claude Code takes the answer of its permission prompt tool only as a
	// single text block holding the JSON: no structured content
	mcp.AddTool(srv, approve, func(ctx context.Context, _ *mcp.CallToolRequest, in approveIn) (*mcp.CallToolResult, any, error) {
		start := time.Now()
		out, err := s.approve(ctx, c, in)
		s.logCall(approve.Name, c, start, err)
		if err != nil {
			return nil, nil, err
		}
		b, err := json.Marshal(out)
		if err != nil {
			return nil, nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(b)}}}, nil, nil
	})
}

// add adds a tool whose handler is given its caller, with the reads
// marked as for what the user is looking at, and its calls logged.
func add[In, Out any](s *Server, srv *mcp.Server, c caller, t *mcp.Tool, f func(context.Context, caller, In) (Out, error)) {
	mcp.AddTool(srv, t, func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		start := time.Now()
		out, err := f(sched.WithPriority(ctx, sched.Visible), c, in)
		s.logCall(t.Name, c, start, err)
		return nil, out, err
	})
}

func limitOf(n int) int {
	switch {
	case n <= 0:
		return 30
	case n > maxItems:
		return maxItems
	}
	return n
}

func (s *Server) search(ctx context.Context, _ caller, in searchIn) (searchOut, error) {
	q := strings.TrimSpace(in.Query)
	if q == "" {
		return searchOut{}, errors.New("no query")
	}
	l, err := s.b.List(ctx, q, limitOf(in.Limit), 1)
	if err != nil {
		return searchOut{}, err
	}
	out := searchOut{Query: q, Total: l.Total, Items: []Item{}, Read: s.read(l.FetchedAt)}
	for i, r := range l.Rows {
		if i == limitOf(in.Limit) {
			break
		}
		out.Items = append(out.Items, itemOf(r.Item))
	}
	return out, nil
}

func checkItem(repo string, number int) error {
	if !repoName.MatchString(repo) || number < 1 {
		return fmt.Errorf("%q #%d is not an owner/name and a number", repo, number)
	}
	return nil
}

func (s *Server) get(ctx context.Context, _ caller, in getIn) (getOut, error) {
	if err := checkItem(in.Repo, in.Number); err != nil {
		return getOut{}, err
	}
	v, err := s.b.Issue(ctx, in.Repo, in.Number)
	if err != nil {
		return getOut{}, err
	}
	if !v.Issue.PR {
		is := v.Issue
		out := s.common(is.Item, is.BodyHTML, is.Timeline, v.FetchedAt)
		out.StateReason, out.Milestone = is.StateReason, is.Milestone
		for _, p := range is.Projects {
			out.Projects = append(out.Projects, p.Project)
		}
		return out, nil
	}
	pv, err := s.b.Pull(ctx, in.Repo, in.Number)
	if err != nil {
		return getOut{}, err
	}
	p := pv.Pull
	out := s.common(p.Item, p.BodyHTML, p.Timeline, pv.FetchedAt)
	out.Milestone, out.BaseRef, out.HeadRef, out.HeadRefOid = p.Milestone, p.BaseRef, p.HeadRef, p.HeadOID
	out.Merged, out.Mergeable, out.MergeState, out.ReviewDecision = p.Merged, p.Mergeable, p.MergeState, p.ReviewDecision
	out.ViewerReview, out.Additions, out.Deletions, out.ChangedFiles, out.Mine = p.ViewerReview, p.Additions, p.Deletions, p.ChangedFiles, p.Mine
	for _, r := range p.Reviewers {
		out.Reviewers = append(out.Reviewers, r.Login+": "+r.State)
	}
	ch := &Checks{State: p.Checks.State, Total: p.Checks.Total}
	for _, r := range p.Checks.Runs {
		switch {
		case r.Conclusion == "FAILURE" || r.Conclusion == "ERROR" || r.Conclusion == "TIMED_OUT" || r.Conclusion == "CANCELLED": //nolint:misspell // GitHub's spelling
			ch.Failing = append(ch.Failing, r.Name)
		case r.Status != "" && r.Status != "COMPLETED":
			ch.Running = append(ch.Running, r.Name)
		}
	}
	out.Checks = ch
	return out, nil
}

func (s *Server) common(it model.Item, body string, tl model.Timeline, at time.Time) getOut {
	kind := "issues"
	if it.PR {
		kind = "pull"
	}
	out := getOut{Item: itemOf(it), URL: fmt.Sprintf("https://github.com/%s/%s/%d", it.Repo, kind, it.Number),
		Body: text(body), CreatedAt: it.CreatedAt.UTC().Format(time.RFC3339), Events: []Event{}, EventsTotal: tl.Total, Read: s.read(at)}
	evs := tl.Events
	if len(evs) > maxEvents {
		evs = evs[len(evs)-maxEvents:]
	}
	for _, e := range evs {
		out.Events = append(out.Events, Event{Kind: e.Kind, Actor: e.Actor, At: e.At.UTC().Format(time.RFC3339), Text: eventText(e)})
	}
	return out
}

// eventText is what an event says, in a few words, or a comment's text.
func eventText(e model.Event) string {
	switch {
	case e.BodyHTML != "":
		return text(e.BodyHTML)
	case e.Label != nil:
		return e.Label.Name
	case e.From != "" || e.To != "":
		return e.From + " → " + e.To
	}
	return e.Subject
}

// text is GitHub's HTML of a body as plain text, cut when long.
func text(h string) string {
	z := html.NewTokenizer(strings.NewReader(h))
	var b strings.Builder
	for b.Len() < maxText {
		switch z.Next() {
		case html.ErrorToken:
			return strings.TrimSpace(b.String())
		case html.TextToken:
			b.Write(z.Text())
		case html.StartTagToken, html.EndTagToken, html.SelfClosingTagToken:
			name, _ := z.TagName()
			switch string(name) {
			case "p", "br", "li", "div", "pre", "tr", "h1", "h2", "h3", "h4", "h5", "h6", "blockquote":
				b.WriteByte('\n')
			}
		}
	}
	return strings.TrimSpace(b.String()[:maxText]) + " …(cut)"
}

func (s *Server) diff(ctx context.Context, _ caller, in diffIn) (diffOut, error) {
	if err := checkItem(in.Repo, in.Number); err != nil {
		return diffOut{}, err
	}
	pv, err := s.b.Pull(ctx, in.Repo, in.Number)
	if err != nil {
		return diffOut{}, err
	}
	d, err := s.b.Diff(ctx, in.Repo, in.Number, pv.Pull.HeadOID)
	if err != nil {
		return diffOut{}, err
	}
	out := diffOut{Head: d.Head, Base: d.Base, Files: []File{}}
	at := -1
	for i, f := range d.Files {
		out.Files = append(out.Files, File{Path: f.Path, OldPath: f.OldPath, Status: f.Status, Binary: f.Binary, Additions: f.Additions, Deletions: f.Deletions})
		if in.Path != "" && f.Path == in.Path {
			at = i
		}
	}
	if in.Path == "" {
		return out, nil
	}
	if at < 0 {
		return diffOut{}, fmt.Errorf("%s#%d changes no file %s", in.Repo, in.Number, in.Path)
	}
	f, err := s.b.DiffFile(ctx, in.Repo, in.Number, d.Base, d.Head, at)
	if err != nil {
		return diffOut{}, err
	}
	out.Path = f.Path
	var b strings.Builder
	lines := 0
	for _, h := range f.Hunks {
		fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@ %s\n", h.OldStart, h.OldLines, h.NewStart, h.NewLines, h.Section)
		for _, l := range h.Lines {
			if lines++; lines > maxPatch {
				out.Cut = true
				break
			}
			b.WriteByte(l.Kind)
			b.WriteString(l.Text)
			b.WriteByte('\n')
		}
		if out.Cut {
			break
		}
	}
	out.Patch = b.String()
	return out, nil
}

func (s *Server) repos(_ context.Context, _ caller, in reposIn) (reposOut, error) {
	all, err := s.b.Repos()
	if err != nil {
		return reposOut{}, err
	}
	favs, _ := s.local.Favorites()
	recent, _ := s.local.Recent("repo", 50)
	rank := func(name string) int {
		if i := slices.IndexFunc(favs, func(f string) bool { return strings.EqualFold(f, name) }); i >= 0 {
			return i
		}
		if i := slices.IndexFunc(recent, func(f string) bool { return strings.EqualFold(f, name) }); i >= 0 {
			return 1000 + i
		}
		return 1 << 30
	}
	words := strings.Fields(strings.ToLower(in.Query))
	var out []Repo
	for _, r := range all.Repos {
		name := strings.ToLower(r.Name)
		if !all2(words, func(w string) bool { return strings.Contains(name, w) }) {
			continue
		}
		o := Repo{Name: r.Name, Description: r.Description, Private: r.Private, Archived: r.Archived}
		if !r.PushedAt.IsZero() {
			o.PushedAt = r.PushedAt.UTC().Format(time.RFC3339)
		}
		k := rank(r.Name)
		o.Favorite, o.Recent = k < 1000, k >= 1000 && k < 1<<30
		out = append(out, o)
	}
	slices.SortStableFunc(out, func(a, b Repo) int {
		if ra, rb := rank(a.Name), rank(b.Name); ra != rb {
			return ra - rb
		}
		return strings.Compare(b.PushedAt, a.PushedAt)
	})
	total := len(out)
	if n := limitOf(in.Limit); len(out) > n {
		out = out[:n]
	}
	if out == nil {
		out = []Repo{}
	}
	return reposOut{Repos: out, Total: total}, nil
}

func all2(words []string, f func(string) bool) bool {
	for _, w := range words {
		if !f(w) {
			return false
		}
	}
	return true
}

func (s *Server) inbox(_ context.Context, _ caller, in inboxIn) (inboxOut, error) {
	v, err := s.in.Get()
	if err != nil {
		return inboxOut{}, err
	}
	out := inboxOut{Notifications: []Notification{}, Read: s.read(v.FetchedAt)}
	for _, n := range v.Notifications {
		if !in.All && !n.Unread {
			continue
		}
		out.Notifications = append(out.Notifications, Notification{Repo: n.Repo, Kind: n.Kind, Number: n.Number, Title: n.Title,
			State: n.State, Reason: n.Reason, Unread: n.Unread, UpdatedAt: n.UpdatedAt.UTC().Format(time.RFC3339)})
	}
	return out, nil
}

func (s *Server) viewer(ctx context.Context, _ caller, _ struct{}) (viewerOut, error) {
	v, err := s.b.Viewer(ctx)
	if err != nil {
		return viewerOut{}, err
	}
	return viewerOut{Login: v.Login, Name: v.Name, Orgs: v.Orgs}, nil
}

func (s *Server) proposeTool(ctx context.Context, c caller, in proposeIn) (ProposeResult, error) {
	switch {
	case !slices.Contains(proposalOps, in.Op):
		return ProposeResult{}, fmt.Errorf("no such op %q: it is one of %s", in.Op, strings.Join(proposalOps, ", "))
	case len(in.Items) == 0 || len(in.Items) > maxProposed:
		return ProposeResult{}, fmt.Errorf("propose 1 to %d items; propose more in parts", maxProposed)
	case (in.Op == "addLabel" || in.Op == "removeLabel") && strings.TrimSpace(in.Label) == "":
		return ProposeResult{}, errors.New("give the label")
	case in.Op == "comment" && strings.TrimSpace(in.Body) == "":
		return ProposeResult{}, errors.New("give the comment's body")
	case in.Op == "setField" && (in.Project == "" || in.Field == "" || in.Option == ""):
		return ProposeResult{}, errors.New("give the project, field and option")
	}
	pinned := slices.Contains(pinnedOps, in.Op)
	p := Proposal{Conversation: c.conversation, Op: in.Op, Label: strings.TrimSpace(in.Label), Body: in.Body,
		Project: in.Project, Field: in.Field, Option: in.Option, Summary: in.Summary}
	for _, it := range in.Items {
		if err := checkItem(it.Repo, it.Number); err != nil {
			return ProposeResult{}, err
		}
		if pinned && !oid.MatchString(it.HeadRefOid) {
			return ProposeResult{}, fmt.Errorf("%s#%d: give the head_ref_oid get_item gave, so what runs is what you read", it.Repo, it.Number)
		}
		v, err := s.b.Issue(ctx, it.Repo, it.Number)
		if err != nil {
			return ProposeResult{}, fmt.Errorf("%s#%d: %w", it.Repo, it.Number, err)
		}
		is := v.Issue
		if pinned && !is.PR {
			return ProposeResult{}, fmt.Errorf("%s#%d is an issue: %s is of pull requests", it.Repo, it.Number, in.Op)
		}
		if in.Op == "setField" && is.PR {
			return ProposeResult{}, fmt.Errorf("%s#%d is a pull request: setField is of issues", it.Repo, it.Number)
		}
		pi := ProposedItem{Repo: is.Repo, Number: is.Number, ID: is.ID, PR: is.PR, Title: is.Title}
		if pinned {
			pi.Head = it.HeadRefOid
		}
		p.Items = append(p.Items, pi)
	}
	p = s.propose(p)
	where := "in this conversation"
	if c.external {
		where = "in gh-site's Proposals"
	}
	out := ProposalResult{Op: p.Op, Label: p.Label, Body: p.Body, Project: p.Project, Field: p.Field, Option: p.Option, Summary: p.Summary}
	for _, it := range p.Items {
		out.Items = append(out.Items, ProposedItemResult(it))
	}
	return ProposeResult{ID: p.ID, Items: len(p.Items), Note: "Shown to the user " + where + ". Nothing was changed: the user reviews it, and runs it or not.", Proposal: out}, nil
}

// approve is the --permission-prompt-tool of a Claude Code gh-site
// started: it answers allow or deny, as JSON text.
func (s *Server) approve(ctx context.Context, c caller, in approveIn) (map[string]any, error) {
	if c.external {
		return nil, ErrExternal
	}
	deny := func(why string) (map[string]any, error) {
		return map[string]any{"behavior": "deny", "message": why}, nil
	}
	a := s.approverOf()
	if a == nil {
		return deny("No one is there to approve it.")
	}
	ok, why, err := a.Approve(ctx, c.conversation, ToolUse{Tool: in.ToolName, Input: in.Input})
	if err != nil {
		return deny("It could not be asked: " + err.Error())
	}
	if !ok {
		if why == "" {
			why = "The user denied it."
		}
		return deny(why)
	}
	return map[string]any{"behavior": "allow", "updatedInput": in.Input}, nil
}
