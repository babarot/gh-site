package server

// The types in this file are what the API answers with, and nothing else:
// tygo writes them into ui/src/gen for the UI (mise run types).

// Health is what GET /api/health answers, with no session: enough for gh
// site to tell that the program on the port is gh-site, which build it is,
// and which process to stop.
type Health struct {
	// App is always "gh-site".
	App     string `json:"app"`
	Version string `json:"version"`
	// Build tells one build of the binary from another, so gh site can
	// replace a server left running from an older one.
	Build string `json:"build"`
	PID   int    `json:"pid"`
	// Started is when the server started, in RFC 3339.
	Started string `json:"started"`
}

// AboutInfo is what GET /api/about answers: what the About pane shows.
type AboutInfo struct {
	Version string `json:"version"`
	// Started is when the server started, in RFC 3339.
	Started string `json:"started"`
	// Config is the config file as the server read it when it started.
	Config ConfigFile `json:"config"`
	// Log is the log file.
	Log string `json:"log"`
	// State is the directory of what only this machine keeps.
	State string `json:"state"`
	// Cache is the directory of what was read from GitHub.
	Cache string `json:"cache"`
}

// ConfigFile is the config file, which gh-site reads and never writes.
type ConfigFile struct {
	Path string `json:"path"`
	// Found is false when there is no file: the defaults are used.
	Found bool `json:"found"`
	// Text is the file as it was read; changes to it take effect when the
	// server starts again.
	Text string `json:"text"`
}

// Session is what GET /api/session answers to a page that has the session
// cookie. A page without it gets 401 and tells the user to open the URL gh
// site prints.
type Session struct {
	Version string `json:"version"`
}

// Error is the body of every error the API answers with.
type Error struct {
	Error string `json:"error"`
	// Unauthorized is true when the page has no session: the cookie is
	// missing or holds an old token.
	Unauthorized bool `json:"unauthorized,omitempty"`
	// HeadMoved is true for a review or merge not sent, because new
	// commits were pushed to the pull request after the page read it.
	HeadMoved bool `json:"headMoved,omitempty"`
}

// Viewer is the GitHub user gh is logged in as: GET /api/viewer.
type Viewer struct {
	Login string `json:"login"`
	Name  string `json:"name"`
	// Orgs are the organizations the user is a member of: the choices of
	// scope besides me and all.
	Orgs []string `json:"orgs"`
}

// APILimit is what is known of one of GitHub's APIs' limits.
type APILimit struct {
	// Known is false until GitHub has told the limit.
	Known     bool `json:"known"`
	Limit     int  `json:"limit"`
	Remaining int  `json:"remaining"`
	// ResetAt is when the points come back, in RFC 3339.
	ResetAt string `json:"resetAt,omitempty"`
	// PausedUntil is set while GitHub has turned requests of this API away:
	// when they may go again, in RFC 3339.
	PausedUntil string `json:"pausedUntil,omitempty"`
	// Held says why reading ahead and refreshing are held, when they are.
	Held string `json:"held,omitempty"`
}

// RateLimit is GitHub's limits as gh-site knows them: GET /api/ratelimit,
// and the ratelimit event.
type RateLimit struct {
	GraphQL APILimit `json:"graphql"`
	REST    APILimit `json:"rest"`
	// Spent is the points gh-site spent in the background in the last
	// hour, and Budget how many it may.
	Spent  int `json:"spent"`
	Budget int `json:"budget"`
}

// Event is one message of GET /api/events. Type says what changed:
// "connected" first, then "viewer"; "ratelimit", which carries RateLimit;
// "list", which carries the query of the list that changed; "home";
// "repos"; "favorites"; or "issue", which carries the issue.
type Event struct {
	Type      string     `json:"type"`
	RateLimit *RateLimit `json:"rateLimit,omitempty"`
	List      string     `json:"list,omitempty"`
	// Issue is the owner/name#number of an issue or pull request that
	// changed, or with "threads", whose review threads changed.
	Issue string `json:"issue,omitempty"`
	// Job is the ID of a bulk job that moved on, with "bulk".
	Job string `json:"job,omitempty"`
	// Conversation is the one whose proposals changed, with "proposals"
	// (empty for those of an AI outside gh-site), or that was made, talked
	// in or deleted, with "conversation".
	Conversation string `json:"conversation,omitempty"`
	// Repo is the repository whose trust changed, with "trust".
	Repo string `json:"repo,omitempty"`
}

// View is a list in the sidebar, defined by a GitHub search query.
type View struct {
	// ID names the view in the page's URL.
	ID string `json:"id"`
	// Section is pulls, issues or saved.
	Section string `json:"section"`
	Name    string `json:"name"`
	Query   string `json:"query"`
	// Limit is the most items the list holds.
	Limit int `json:"limit"`
	// Action is the bulk op the list offers first for what is chosen in
	// it; empty for none.
	Action string `json:"action,omitempty"`
}

// Views is GET /api/views: the lists in the sidebar, in order.
type Views struct {
	Views []View `json:"views"`
}

// Label is a label on an item. Color is six hex digits, without #.
type Label struct {
	Name  string `json:"name"`
	Color string `json:"color"`
}

// Item is an issue or pull request as a list shows it.
type Item struct {
	ID string `json:"id"`
	// Repo is owner/name.
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	PR     bool   `json:"pr"`
	// State is OPEN, CLOSED or MERGED.
	State  string `json:"state"`
	Draft  bool   `json:"draft"`
	Title  string `json:"title"`
	Author string `json:"author"`
	// AuthorAvatarURL is the author's picture when the author is a bot,
	// on GitHub's host for them; a person's is found by the login.
	AuthorAvatarURL string   `json:"authorAvatarUrl,omitempty"`
	Labels          []Label  `json:"labels"`
	Assignees       []string `json:"assignees"`
	Comments        int      `json:"comments"`
	// CreatedAt and UpdatedAt are in RFC 3339.
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

// Row is a row of a list.
type Row struct {
	Item Item `json:"item"`
	// Page is the page the row was read on, from 1.
	Page int `json:"page"`
	// Stale is true when the row's page was read before the first page
	// was last: reading that page again confirms it.
	Stale bool `json:"stale"`
}

// SearchResult is GET /api/search: a list, as gh-site holds it.
type SearchResult struct {
	// Query is what was searched: the query narrowed to the scope. The
	// list event names the list by it.
	Query string `json:"query"`
	// Scoped is false when the scope was not applied, because the query
	// names its own owner or repository.
	Scoped bool  `json:"scoped"`
	Rows   []Row `json:"rows"`
	// Total is how many items GitHub says match.
	Total int `json:"total"`
	// More is true when the next page can be read.
	More bool `json:"more"`
	// FetchedAt is when the first page was read, in RFC 3339; empty
	// before it was.
	FetchedAt string `json:"fetchedAt,omitempty"`
	// Refreshing is true while a page is read again in the background; a
	// list event tells when it changed.
	Refreshing bool `json:"refreshing"`
}

// PRStatus is what changes on a pull request without it being updated.
type PRStatus struct {
	// Checks is SUCCESS, FAILURE, PENDING, ERROR, EXPECTED or empty.
	Checks string `json:"checks"`
	// Review is APPROVED, CHANGES_REQUESTED, REVIEW_REQUIRED or empty.
	Review string `json:"review"`
	// Mergeable is MERGEABLE, CONFLICTING or UNKNOWN.
	Mergeable string `json:"mergeable"`
	HeadOID   string `json:"headOid"`
	// Additions and Deletions are the lines the pull request changes.
	Additions int `json:"additions"`
	Deletions int `json:"deletions"`
}

// Statuses is GET /api/statuses: pull request statuses by node ID.
type Statuses struct {
	Statuses map[string]PRStatus `json:"statuses"`
}

// Counts is GET /api/counts: how many items each view of the sidebar has
// in the scope, by the view's ID.
type Counts struct {
	Counts map[string]int `json:"counts"`
	// Queries are how many items each query asked for with q has in the
	// scope, by the query as asked.
	Queries map[string]int `json:"queries,omitempty"`
}

// Card is a repository's card on the home page.
type Card struct {
	// Repo is owner/name.
	Repo string `json:"repo"`
	// Found is false when the repository is gone or not readable, or was
	// not read yet.
	Found bool `json:"found"`
	// Issues and PRs are how many are open.
	Issues int `json:"issues"`
	PRs    int `json:"prs"`
	// Items are the open issues and pull requests updated last.
	Items []Item `json:"items"`
	// FetchedAt is when the card was read, in RFC 3339; empty before.
	FetchedAt string `json:"fetchedAt,omitempty"`
}

// Home is GET /api/home: a card for each favorite repository, in order.
type Home struct {
	Cards []Card `json:"cards"`
	// Items is how many items a card shows before it is opened up.
	Items int `json:"items"`
	// Refreshing is true while old cards are read again; a home event
	// tells when they were.
	Refreshing bool `json:"refreshing"`
}

// Repo is a repository.
type Repo struct {
	// Name is owner/name.
	Name        string `json:"name"`
	Description string `json:"description"`
	Private     bool   `json:"private"`
	Archived    bool   `json:"archived"`
	// PushedAt is in RFC 3339; empty for an empty repository, or one not
	// in the list held.
	PushedAt string `json:"pushedAt,omitempty"`
}

// Repos is GET /api/repos?q=: the repositories to offer, in the order to
// show them.
type Repos struct {
	Favorites []Repo `json:"favorites"`
	Recent    []Repo `json:"recent"`
	// Active are those with the user's issues, pull requests or commits.
	Active []Repo `json:"active"`
	// Matches are those whose names match q, best first.
	Matches []Repo `json:"matches"`
	// Held is how many repositories are kept.
	Held int `json:"held"`
	// Reading is true while the list is read; Done of Total are read.
	Reading bool `json:"reading"`
	Done    int  `json:"done"`
	Total   int  `json:"total"`
	// Warning says why GitHub could not be searched, when it could not.
	Warning string `json:"warning,omitempty"`
}

// Favorites is the favorite repositories, owner/name, in order: what
// GET, POST, DELETE and PUT /api/favorites answer.
type Favorites struct {
	Favorites []string `json:"favorites"`
}

// RepoRequest is the body of POST /api/favorites, which makes a
// repository a favorite, and of POST /api/opened, which notes it opened.
type RepoRequest struct {
	Repo string `json:"repo"`
}

// OrderRequest is the body of PUT /api/favorites: the favorites in their
// new order.
type OrderRequest struct {
	Order []string `json:"order"`
}

// Following is whether the viewer gets an issue's or a pull request's
// notifications and may change that, who took part in it (some of them, and
// how many), and the pull requests that close the issue, or the issues the
// pull request closes.
type Following struct {
	// Subscription is SUBSCRIBED, UNSUBSCRIBED or IGNORED.
	Subscription string `json:"subscription"`
	CanSubscribe bool   `json:"canSubscribe"`
	// NoScope is true when the token may not change subscriptions.
	NoScope          bool       `json:"noScope"`
	Participants     []string   `json:"participants"`
	ParticipantCount int        `json:"participantCount"`
	Linked           []IssueRef `json:"linked"`
}

// IssueRef is an issue or pull request another one points to.
type IssueRef struct {
	// ID is GitHub's node ID, to name it in a write.
	ID     string `json:"id,omitempty"`
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	PR     bool   `json:"pr"`
	Title  string `json:"title"`
	// State is OPEN, CLOSED or MERGED.
	State string `json:"state"`
	Draft bool   `json:"draft"`
}

// IssueEvent is one thing that happened to an issue. Kind is GitHub's type
// name (IssueComment, LabeledEvent, ...); which other fields are set
// depends on it.
type IssueEvent struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Actor string `json:"actor"`
	// ActorAvatarURL is the actor's picture when the actor is a bot, on
	// GitHub's host for them; a person's is found by the login.
	ActorAvatarURL string `json:"actorAvatarUrl,omitempty"`
	// At is in RFC 3339.
	At string `json:"at"`
	// BodyHTML is a comment's body, made safe to show.
	BodyHTML string `json:"bodyHTML,omitempty"`
	Edited   bool   `json:"edited,omitempty"`
	// Association is the comment's author's to the repository: OWNER,
	// MEMBER, CONTRIBUTOR, NONE, ...
	Association string `json:"association,omitempty"`
	Label       *Label `json:"label,omitempty"`
	// Subject is who was assigned, the milestone, the issue type, the lock
	// reason or the repository transferred from.
	Subject string `json:"subject,omitempty"`
	// From and To are a renamed title, or a changed issue type.
	From string    `json:"from,omitempty"`
	To   string    `json:"to,omitempty"`
	Ref  *IssueRef `json:"ref,omitempty"`
	// Commit is a referring or closing commit's short ID, CommitTitle its
	// headline, and CommitURL its page on GitHub, which may be in another
	// repository.
	Commit      string `json:"commit,omitempty"`
	CommitTitle string `json:"commitTitle,omitempty"`
	CommitURL   string `json:"commitUrl,omitempty"`
	WillClose   bool   `json:"willClose,omitempty"`
	// Reason is a close's reason: COMPLETED, NOT_PLANNED or DUPLICATE.
	Reason string `json:"reason,omitempty"`
	// Reactions, CanEdit and CanDelete are a comment's: whether the viewer
	// may edit or delete it.
	Reactions []Reaction `json:"reactions,omitempty"`
	CanEdit   bool       `json:"canEdit,omitempty"`
	CanDelete bool       `json:"canDelete,omitempty"`
	// State is a review's: APPROVED, CHANGES_REQUESTED, COMMENTED or
	// DISMISSED; Threads counts its comments on lines.
	State   string `json:"state,omitempty"`
	Threads int    `json:"threads,omitempty"`
}

// Reaction is how many reacted to an issue or comment with Content
// (THUMBS_UP, THUMBS_DOWN, LAUGH, HOORAY, CONFUSED, HEART, ROCKET, EYES),
// and whether the viewer is one of them.
type Reaction struct {
	Content string `json:"content"`
	Count   int    `json:"count"`
	Mine    bool   `json:"mine"`
}

// IssueCan says what the viewer may change of an issue.
type IssueCan struct {
	Update    bool `json:"update"`
	Label     bool `json:"label"`
	Assign    bool `json:"assign"`
	Milestone bool `json:"milestone"`
	Type      bool `json:"type"`
	Close     bool `json:"close"`
	Reopen    bool `json:"reopen"`
	React     bool `json:"react"`
}

// Timeline is a page of an issue's events, oldest first: GET
// /api/timeline?repo=&number=&before= answers with the page before.
type Timeline struct {
	Events []IssueEvent `json:"events"`
	// Total counts every event, also those not read yet.
	Total int `json:"total"`
	// Before is the cursor of the events before these; empty when these
	// are the first.
	Before string `json:"before,omitempty"`
}

// ProjectField is the value of a field of a Project. Color is a single
// select option's color name (GREEN, ...).
type ProjectField struct {
	Field string `json:"field"`
	Value string `json:"value"`
	Color string `json:"color,omitempty"`
	// FieldID is the field's; OptionID the single select option's.
	FieldID  string `json:"fieldId,omitempty"`
	OptionID string `json:"optionId,omitempty"`
}

// ProjectItem is an issue's place in a Project.
type ProjectItem struct {
	// ItemID is the issue's item in the Project; ProjectID the Project's.
	ItemID    string         `json:"itemId,omitempty"`
	ProjectID string         `json:"projectId,omitempty"`
	Project   string         `json:"project"`
	Number    int            `json:"number"`
	URL       string         `json:"url"`
	Fields    []ProjectField `json:"fields"`
}

// Issue is GET /api/issue?repo=owner/name&number=: an issue as its page
// shows it. When the number is a pull request's, only Item is set, with pr.
type Issue struct {
	Item Item `json:"item"`
	// Following is who follows it and what it links to.
	Following Following `json:"following"`
	// StateReason is COMPLETED, NOT_PLANNED, DUPLICATE or REOPENED; empty
	// when GitHub gives none.
	StateReason string `json:"stateReason,omitempty"`
	// BodyHTML is the body, made safe to show.
	BodyHTML  string `json:"bodyHTML"`
	Milestone string `json:"milestone,omitempty"`
	// Type is the issue type; TypeColor its color name (RED, ...).
	Type      string     `json:"type,omitempty"`
	TypeColor string     `json:"typeColor,omitempty"`
	Parent    *IssueRef  `json:"parent,omitempty"`
	SubIssues []IssueRef `json:"subIssues"`
	// SubTotal and SubDone count every sub-issue.
	SubTotal int           `json:"subTotal"`
	SubDone  int           `json:"subDone"`
	Projects []ProjectItem `json:"projects"`
	// ProjectsUnread is true when the token may not read Projects: gh auth
	// refresh -s read:project lets it.
	ProjectsUnread bool `json:"projectsUnread"`
	// ProjectsReadOnly is true when the token may read Projects but not
	// change them: gh auth refresh -s project lets it.
	ProjectsReadOnly bool       `json:"projectsReadOnly"`
	Reactions        []Reaction `json:"reactions"`
	Can              IssueCan   `json:"can"`
	Timeline         Timeline   `json:"timeline"`
	// FetchedAt is when it was read from GitHub, in RFC 3339.
	FetchedAt string `json:"fetchedAt"`
	// Refreshing is true while it is read again; an issue event tells when
	// it was.
	Refreshing bool `json:"refreshing"`
	// Warning is set in the answer to a write of which only some was made:
	// what was not. The rest is not to be asked for again.
	Warning string `json:"warning,omitempty"`
	// Unmade names the parts of such a write not made: comment (a comment
	// sent with a close or reopen) or change (the rest).
	Unmade []string `json:"unmade,omitempty"`
}

// IssueWrite is POST /api/write: a change to the issue repo#number, or a
// new issue in repo. The server answers with the Issue as GitHub has it
// after. Op says which change, and which fields it reads:
//
//   - create: title, body, labels, assignees, milestone, type, parent (IDs);
//     number is not given
//   - title: title; body: body
//   - comment: body; editComment: target (the comment), body;
//     deleteComment: target
//   - labels, assignees: add and remove (IDs)
//   - milestone, type: target, or none to clear it
//   - close: reason (COMPLETED, NOT_PLANNED, DUPLICATE), duplicate (the
//     issue's ID), and body to comment first; reopen: body to comment first
//   - parent: target (the new parent), or remove holding the old one
//   - addSub, removeSub: target; moveSub: target and after or before
//   - addProject: target (the Project); setField: target (the Project),
//     item, field and option, or no option to clear it
//   - react: target (the issue or comment), content, undo to take it back
type IssueWrite struct {
	Repo      string   `json:"repo"`
	Number    int      `json:"number,omitempty"`
	Op        string   `json:"op"`
	ID        string   `json:"id,omitempty"`
	Title     string   `json:"title,omitempty"`
	Body      string   `json:"body,omitempty"`
	Add       []string `json:"add,omitempty"`
	Remove    []string `json:"remove,omitempty"`
	Target    string   `json:"target,omitempty"`
	After     string   `json:"after,omitempty"`
	Before    string   `json:"before,omitempty"`
	Reason    string   `json:"reason,omitempty"`
	Duplicate string   `json:"duplicate,omitempty"`
	Item      string   `json:"item,omitempty"`
	Field     string   `json:"field,omitempty"`
	Option    string   `json:"option,omitempty"`
	Content   string   `json:"content,omitempty"`
	Undo      bool     `json:"undo,omitempty"`
	Labels    []string `json:"labels,omitempty"`
	Assignees []string `json:"assignees,omitempty"`
	Milestone string   `json:"milestone,omitempty"`
	Type      string   `json:"type,omitempty"`
	Parent    string   `json:"parent,omitempty"`
}

// Option is one of what a field of an issue may be set to. For a Project's
// single select field, field and fieldId name the field.
type Option struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Color       string `json:"color,omitempty"`
	Description string `json:"description,omitempty"`
	Field       string `json:"field,omitempty"`
	FieldID     string `json:"fieldId,omitempty"`
}

// Options is GET /api/options?repo=&kind=&q=: kind is labels, assignees,
// milestones, types, projects, or fields (of the Project q).
type Options struct {
	Options []Option `json:"options"`
}

// FoundIssues is GET /api/find?repo=&q=: issues of repo by words in their
// title, or by number.
type FoundIssues struct {
	Issues []IssueRef `json:"issues"`
}

// Source is GET /api/source?id=: the Markdown of an issue's or comment's
// body, to edit it.
type Source struct {
	Body string `json:"body"`
}

// MarkdownRequest is POST /api/markdown: text to draw as GitHub would in
// repo.
type MarkdownRequest struct {
	Repo string `json:"repo"`
	Text string `json:"text"`
}

// Markdown is the answer to POST /api/markdown: the text drawn, made safe
// to show.
type Markdown struct {
	HTML string `json:"html"`
}

// Pull is GET /api/pull?repo=owner/name&number=: a pull request as its page
// shows it. Its review threads and its diff are asked for apart.
type Pull struct {
	Item Item `json:"item"`
	// Following is who follows it and what it links to.
	Following Following `json:"following"`
	BodyHTML  string    `json:"bodyHTML"`
	Milestone string    `json:"milestone,omitempty"`
	BaseRef   string    `json:"baseRef"`
	HeadRef   string    `json:"headRef"`
	// HeadRepo is the head's repository, empty when it was deleted.
	HeadRepo string `json:"headRepo,omitempty"`
	// HeadOID is the head commit when the pull request was read: the diff
	// to ask for.
	HeadOID string `json:"headOid"`
	Merged  bool   `json:"merged"`
	// MergedAt is in RFC 3339; empty when it is not merged.
	MergedAt string `json:"mergedAt,omitempty"`
	MergedBy string `json:"mergedBy,omitempty"`
	// Mergeable is MERGEABLE, CONFLICTING or UNKNOWN; MergeState GitHub's
	// mergeStateStatus (CLEAN, BLOCKED, BEHIND, DIRTY, UNSTABLE, ...).
	Mergeable  string `json:"mergeable"`
	MergeState string `json:"mergeState"`
	// ReviewDecision is APPROVED, CHANGES_REQUESTED, REVIEW_REQUIRED or
	// empty.
	ReviewDecision string     `json:"reviewDecision,omitempty"`
	Additions      int        `json:"additions"`
	Deletions      int        `json:"deletions"`
	ChangedFiles   int        `json:"changedFiles"`
	Commits        int        `json:"commits"`
	Checks         Checks     `json:"checks"`
	Reviewers      []Reviewer `json:"reviewers"`
	Timeline       Timeline   `json:"timeline"`
	Reactions      []Reaction `json:"reactions"`
	// FetchedAt is when it was read from GitHub, in RFC 3339.
	FetchedAt  string `json:"fetchedAt"`
	Refreshing bool   `json:"refreshing"`
	// Warning and Unmade are as an Issue's, in the answer to a write.
	Warning string   `json:"warning,omitempty"`
	Unmade  []string `json:"unmade,omitempty"`
	// Mine is true for the viewer's own pull request.
	Mine bool `json:"mine"`
	// MergeMethods are the ways the repository lets it be merged (MERGE,
	// SQUASH, REBASE); DefaultMethod is the viewer's last.
	MergeMethods     []string `json:"mergeMethods"`
	DefaultMethod    string   `json:"defaultMethod,omitempty"`
	AutoMergeAllowed bool     `json:"autoMergeAllowed"`
	// AutoMerge is set while it is to merge when it may.
	AutoMerge *AutoMerge `json:"autoMerge,omitempty"`
	// ViewerReview is the state of the viewer's latest review, if any.
	ViewerReview string  `json:"viewerReview,omitempty"`
	Can          PullCan `json:"can"`
}

// AutoMerge is a pull request's request to merge when it may.
type AutoMerge struct {
	Method string `json:"method"`
	By     string `json:"by"`
}

// PullCan says what the viewer may change of a pull request. Merge is
// true when it may push to the repository: GitHub may still refuse.
type PullCan struct {
	Update           bool `json:"update"`
	Label            bool `json:"label"`
	Assign           bool `json:"assign"`
	Close            bool `json:"close"`
	Reopen           bool `json:"reopen"`
	React            bool `json:"react"`
	Merge            bool `json:"merge"`
	EnableAutoMerge  bool `json:"enableAutoMerge"`
	DisableAutoMerge bool `json:"disableAutoMerge"`
}

// PullWrite is POST /api/pull/write: a change to a pull request, answered
// with the pull request as GitHub has it after. Op is one of an issue's
// title, body, comment, editComment, deleteComment, labels, assignees,
// milestone, close, reopen and react, with the same fields, or reviewers
// (add and remove: logins, or org/team for a team), ready, draft, merge
// and autoMerge (head and method), noAutoMerge, review (head, event and
// body, and review to send the pending one), thread (head, path, line,
// side, startLine and startSide, body, and review, or none to begin one:
// GitHub puts it on the lines of the head, so it is sent only while the
// head is the one given), reply
// (target: the thread, and body), resolve and unresolve (target), and
// discard (target: the pending review). Head is the head commit the page showed: a review or merge is
// not sent when the pull request has moved on, and the answer is 409 with
// headMoved.
type PullWrite struct {
	Repo    string   `json:"repo"`
	Number  int      `json:"number"`
	Op      string   `json:"op"`
	ID      string   `json:"id"`
	Title   string   `json:"title,omitempty"`
	Body    string   `json:"body,omitempty"`
	Add     []string `json:"add,omitempty"`
	Remove  []string `json:"remove,omitempty"`
	Target  string   `json:"target,omitempty"`
	Content string   `json:"content,omitempty"`
	Undo    bool     `json:"undo,omitempty"`
	Head    string   `json:"head,omitempty"`
	Method  string   `json:"method,omitempty"`
	Event   string   `json:"event,omitempty"`
	// Review is the viewer's pending review.
	Review string `json:"review,omitempty"`
	// Path, Line, Side, StartLine and StartSide place a comment on lines of
	// the diff at Head; StartLine is left out for one line.
	Path      string `json:"path,omitempty"`
	Line      int    `json:"line,omitempty"`
	Side      string `json:"side,omitempty"`
	StartLine int    `json:"startLine,omitempty"`
	StartSide string `json:"startSide,omitempty"`
}

// Checks are the checks of a pull request's head commit. State is their
// rollup: SUCCESS, FAILURE, PENDING, ERROR, EXPECTED, or empty for none.
type Checks struct {
	State string `json:"state,omitempty"`
	// Total counts every check, also those not in Runs.
	Total int     `json:"total"`
	Runs  []Check `json:"runs"`
}

// Check is a check run or a commit status. Status is QUEUED, IN_PROGRESS,
// COMPLETED, ...; Conclusion GitHub's (SUCCESS, FAILURE, NEUTRAL,
// SKIPPED, TIMED_OUT, ...), or a commit status's state (SUCCESS, FAILURE,
// PENDING, ERROR).
type Check struct {
	Name        string `json:"name"`
	Workflow    string `json:"workflow,omitempty"`
	Status      string `json:"status,omitempty"`
	Conclusion  string `json:"conclusion,omitempty"`
	URL         string `json:"url,omitempty"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required"`
}

// Reviewer is someone asked for a review or who gave one. State is the
// latest review's (APPROVED, CHANGES_REQUESTED, COMMENTED, DISMISSED), or
// REQUESTED when one is asked for.
type Reviewer struct {
	Login string `json:"login"`
	Team  bool   `json:"team,omitempty"`
	State string `json:"state"`
	// AvatarURL is a team's picture or a bot's, on GitHub's host for
	// them; a person's is found by the login
	AvatarURL string `json:"avatarUrl,omitempty"`
}

// Threads is GET /api/threads?repo=&number=: the review threads of a pull
// request.
type Threads struct {
	Threads []Thread `json:"threads"`
	// Total counts every thread, also those not read.
	Total      int    `json:"total"`
	FetchedAt  string `json:"fetchedAt"`
	Refreshing bool   `json:"refreshing"`
	// Pending is the viewer's review begun and not sent, if any: its
	// comments are in Threads, whose Review is its ID.
	Pending *PendingReview `json:"pending,omitempty"`
}

// PendingReview is a review the viewer has begun and not sent. Commit is
// the commit it is of; Comments counts its comments.
type PendingReview struct {
	ID       string `json:"id"`
	Commit   string `json:"commit"`
	Comments int    `json:"comments"`
}

// Thread is a conversation on lines of a pull request's diff. Line is the
// line on Side (LEFT, the base; RIGHT, the head) it is on, StartLine the
// first of a range; both are 0 when it is outdated.
type Thread struct {
	ID           string `json:"id"`
	Path         string `json:"path"`
	Side         string `json:"side"`
	StartSide    string `json:"startSide,omitempty"`
	Line         int    `json:"line,omitempty"`
	StartLine    int    `json:"startLine,omitempty"`
	OriginalLine int    `json:"originalLine,omitempty"`
	Outdated     bool   `json:"outdated"`
	Resolved     bool   `json:"resolved"`
	ResolvedBy   string `json:"resolvedBy,omitempty"`
	// DiffHunk is the diff the first comment was made on, up to its line.
	DiffHunk string `json:"diffHunk"`
	// Review is the ID of the review the first comment was given in.
	Review   string       `json:"review,omitempty"`
	Comments []IssueEvent `json:"comments"`
	// Total counts every comment, also those not in Comments.
	Total        int  `json:"total"`
	CanReply     bool `json:"canReply"`
	CanResolve   bool `json:"canResolve"`
	CanUnresolve bool `json:"canUnresolve"`
}

// Diff is GET /api/diff?repo=&number=&head=: the files a pull request
// changes at the head commit, without their hunks, which GET /api/diff/file
// gives one file at a time, asked for with Base and Head.
type Diff struct {
	Head  string     `json:"head"`
	Base  string     `json:"base"`
	Files []DiffFile `json:"files"`
	// TooLarge is set when GitHub would not give the diff: Files is empty.
	TooLarge bool `json:"tooLarge,omitempty"`
}

// DiffFile is a file of a Diff. Status is added, removed, modified,
// renamed or copied; OldPath is set for the last two. Lines counts the
// lines of its hunks. Hunks are set only by GET /api/diff/file.
type DiffFile struct {
	Path      string `json:"path"`
	OldPath   string `json:"oldPath,omitempty"`
	Status    string `json:"status"`
	Binary    bool   `json:"binary,omitempty"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Lines     int    `json:"lines"`
	Hunks     []Hunk `json:"hunks,omitempty"`
}

// Hunk is a part of a file's diff. Section is the text after the ranges
// of its @@ line, often the function.
type Hunk struct {
	OldStart int        `json:"oldStart"`
	OldLines int        `json:"oldLines"`
	NewStart int        `json:"newStart"`
	NewLines int        `json:"newLines"`
	Section  string     `json:"section,omitempty"`
	Lines    []DiffLine `json:"lines"`
}

// DiffLine is a line of a hunk. Kind is " ", "+", "-", or "\\" for a note
// such as "No newline at end of file". Old and New are its numbers in the
// base and the head, 0 on the side it is not in.
type DiffLine struct {
	Kind string `json:"k"`
	Old  int    `json:"o,omitempty"`
	New  int    `json:"n,omitempty"`
	Text string `json:"t"`
}

// Inbox is GET /api/inbox: the user's GitHub notifications, newest first,
// read and unread, and POST /api/inbox's answer.
type Inbox struct {
	Notifications []Notification `json:"notifications"`
	// More is set when GitHub has more than gh-site reads.
	More bool `json:"more"`
	// FetchedAt is when they were read; empty until they first are.
	FetchedAt string `json:"fetchedAt,omitempty"`
	// ReadOnOpen is whether opening an issue or pull request marks its
	// notifications read (the config file's inbox.read_on_open).
	ReadOnOpen bool `json:"readOnOpen"`
}

// Notification is a thread of the inbox. Kind is the subject's (Issue,
// PullRequest, Release, Discussion and others); Number and State are set for
// an issue or pull request, which opens in gh-site; URL, for the others,
// opens on GitHub.
type Notification struct {
	ID        string `json:"id"`
	Reason    string `json:"reason"`
	Unread    bool   `json:"unread"`
	UpdatedAt string `json:"updatedAt"`
	Repo      string `json:"repo"`
	Kind      string `json:"kind"`
	Number    int    `json:"number,omitempty"`
	Title     string `json:"title"`
	State     string `json:"state,omitempty"`
	URL       string `json:"url,omitempty"`
}

// InboxMark is POST /api/inbox: op is read or done (ids), readAll, or
// readItem (repo and number: the unread threads of that issue or pull
// request).
type InboxMark struct {
	Op     string   `json:"op"`
	IDs    []string `json:"ids,omitempty"`
	Repo   string   `json:"repo,omitempty"`
	Number int      `json:"number,omitempty"`
}

// BulkStep is one write, or the wait for checks, of a bulk item.
type BulkStep struct {
	// Name is approve, wait or merge, or the op of a job of one write.
	Name string `json:"name"`
	// State is pending, running, done, failed or canceled.
	State string `json:"state"`
}

// BulkItem is an issue, a pull request or a notification thread of a bulk
// job: as asked for, as planned, and as it went.
type BulkItem struct {
	Repo   string `json:"repo,omitempty"`
	Number int    `json:"number,omitempty"`
	// ID is the issue's or pull request's node ID.
	ID string `json:"id,omitempty"`
	PR bool   `json:"pr,omitempty"`
	// Head is the commit a pull request was chosen at.
	Head string `json:"head,omitempty"`
	// Thread is a notification thread's ID, for read and done.
	Thread string `json:"thread,omitempty"`
	// Method is how a pull request is merged.
	Method string     `json:"method,omitempty"`
	Steps  []BulkStep `json:"steps"`
	// State is pending, running, waiting, done, skipped, failed or
	// canceled; Result says why one was skipped or failed.
	State  string `json:"state,omitempty"`
	Result string `json:"result,omitempty"`
}

// BulkRequest is POST /api/bulk/plan and POST /api/bulk: an op and its
// items. Label, Body, and Project, Field and Option are what the op is
// made with.
type BulkRequest struct {
	Op      string     `json:"op"`
	Items   []BulkItem `json:"items"`
	Label   string     `json:"label,omitempty"`
	Body    string     `json:"body,omitempty"`
	Project string     `json:"project,omitempty"`
	Field   string     `json:"field,omitempty"`
	Option  string     `json:"option,omitempty"`
}

// BulkPlan is what POST /api/bulk/plan answers: each item's steps, or why
// it is skipped.
type BulkPlan struct {
	Items []BulkItem `json:"items"`
}

// BulkJob is a bulk job as it is now.
type BulkJob struct {
	ID    string     `json:"id"`
	Op    string     `json:"op"`
	Items []BulkItem `json:"items"`
	// State is running, done or canceled.
	State     string `json:"state"`
	StartedAt string `json:"startedAt"`
	EndedAt   string `json:"endedAt,omitempty"`
	// Seen is whether the job was looked at after it ended.
	Seen bool `json:"seen"`
}

// BulkJobs are the jobs the server keeps, the newest first.
type BulkJobs struct {
	Jobs []BulkJob `json:"jobs"`
}

// ProposedItem is an issue or a pull request of a proposal, as the AI read
// it: Head is the commit of a pull request it read.
type ProposedItem struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	ID     string `json:"id"`
	PR     bool   `json:"pr"`
	Title  string `json:"title"`
	Head   string `json:"head,omitempty"`
}

// Proposal is a change an AI proposed through MCP, for the user to review
// and run as a bulk job. Op, Label, Body, Project, Field and Option are as
// a BulkRequest's.
type Proposal struct {
	ID        string         `json:"id"`
	Op        string         `json:"op"`
	Label     string         `json:"label,omitempty"`
	Body      string         `json:"body,omitempty"`
	Project   string         `json:"project,omitempty"`
	Field     string         `json:"field,omitempty"`
	Option    string         `json:"option,omitempty"`
	Summary   string         `json:"summary,omitempty"`
	Items     []ProposedItem `json:"items"`
	CreatedAt string         `json:"createdAt"`
}

// Proposals is GET /api/proposals: what an AI outside gh-site proposed,
// newest first.
type Proposals struct {
	Proposals []Proposal `json:"proposals"`
}

// Agent is an AI's CLI gh-site found.
type Agent struct {
	// ID is claude or copilot.
	ID   string `json:"id"`
	Name string `json:"name"`
	// Levels are the levels it can run at: restricted, read, terminal.
	Levels []string `json:"levels"`
}

// Agents is GET /api/agents: the AI CLIs found, the default first.
type Agents struct {
	Agents []Agent `json:"agents"`
}

// ConversationSummary is a conversation, without its turns.
type ConversationSummary struct {
	ID    string `json:"id"`
	Agent string `json:"agent"`
	// Repo is the repository it is about; empty for everything.
	Repo      string `json:"repo,omitempty"`
	Title     string `json:"title"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
	// Level is how much the CLI may do: restricted, read or terminal.
	Level string `json:"level"`
}

// Conversations is GET /api/conversations: the latest, the last talked in
// first.
type Conversations struct {
	Conversations []ConversationSummary `json:"conversations"`
}

// Conversation is GET /api/conversations/{id}.
type Conversation struct {
	ConversationSummary `tstype:",extends"`
	Turns               []Turn `json:"turns"`
}

// Turn is a prompt and the answer to it.
type Turn struct {
	Seq    int    `json:"seq"`
	Prompt string `json:"prompt"`
	// Context is what the page told the AI the user was looking at, as
	// the user saw it.
	Context []string `json:"context,omitempty"`
	Parts   []Part   `json:"parts"`
	// State is running, done, failed or stopped.
	State string `json:"state"`
	Error string `json:"error,omitempty"`
	// Notes say how the turn ran: an instruction file left out, a session
	// started anew.
	Notes     []string `json:"notes,omitempty"`
	StartedAt string   `json:"startedAt"`
	EndedAt   string   `json:"endedAt,omitempty"`
}

// Part is a piece of an answer: text (kind text), or a tool the AI called
// (kind tool).
type Part struct {
	Kind string `json:"kind"`
	Text string `json:"text,omitempty"`
	// HTML is Text drawn and made safe, once the turn has ended.
	HTML   string `json:"html,omitempty"`
	ToolID string `json:"toolId,omitempty"`
	// Tool is gh-site's name of the tool (search_items).
	Tool string `json:"tool,omitempty"`
	// Input is what the tool was called with, as JSON.
	Input string `json:"input,omitempty"`
	// Result is what it answered, as the CLI passed it on: JSON for
	// gh-site's tools; cut at 64 KiB.
	Result  string `json:"result,omitempty"`
	Done    bool   `json:"done,omitempty"`
	IsError bool   `json:"isError,omitempty"`
	// Proposal is the change a call of propose_actions proposed, read from
	// what gh-site answered it.
	Proposal *Proposal `json:"proposal,omitempty"`
	// Job is the bulk job the proposal was run as; Dismissed, that the
	// user dismissed it.
	Job       string `json:"job,omitempty"`
	Dismissed bool   `json:"dismissed,omitempty"`
	// Approval is, for an approval part (kind approval), where the user's
	// answer is: asking, allowed, denied or timedOut. ToolID is its key;
	// Tool and Input, what the CLI asks to run, as it sent them.
	Approval string `json:"approval,omitempty"`
}

// DecideProposal is POST /api/conversations/{id}/proposals/{tool}: what
// the user did with the proposal the tool call made. Job is the bulk job
// it was run as; empty, it was dismissed.
type DecideProposal struct {
	Job string `json:"job,omitempty"`
}

// StartConversation is POST /api/conversations.
type StartConversation struct {
	// Agent is the CLI's ID; empty for the default.
	Agent string `json:"agent,omitempty"`
	// Repo is the repository it is about; empty for everything.
	Repo string `json:"repo,omitempty"`
	// Level is how much the CLI may do; empty for restricted. Past
	// restricted, the repository must be trusted with it and cloned.
	Level string `json:"level,omitempty"`
}

// Trust is a repository the user trusts an AI's CLI with: up to Level
// (read or terminal), since CreatedAt.
type Trust struct {
	Repo      string `json:"repo"`
	Level     string `json:"level"`
	CreatedAt string `json:"createdAt"`
}

// TrustedRepos is GET /api/trusted.
type TrustedRepos struct {
	Repos []Trust `json:"repos"`
}

// SetTrust is POST /api/trusted: trusts Repo up to Level; restricted, or
// empty, stops trusting it.
type SetTrust struct {
	Repo  string `json:"repo"`
	Level string `json:"level"`
}

// RepoLevels is GET /api/trusted/{owner}/{name}: what a conversation about
// the repository can run at. Trusted is the widest level the user trusts
// it with, empty when none; Clone, whether it has a clone to run in.
type RepoLevels struct {
	Repo    string `json:"repo"`
	Trusted string `json:"trusted,omitempty"`
	Clone   bool   `json:"clone"`
}

// AnswerToolUse is POST /api/conversations/{id}/approvals/{key}: the
// user's answer to a tool use the CLI asks about.
type AnswerToolUse struct {
	Allow bool `json:"allow"`
}

// About is what the user is looking at, told to the AI before a prompt.
type About struct {
	// Items are issues and pull requests, as owner/repo#number.
	Items []string `json:"items,omitempty"`
	// Query is the search of the list on the page.
	Query string `json:"query,omitempty"`
	Repo  string `json:"repo,omitempty"`
}

// SendPrompt is POST /api/conversations/{id}/messages.
type SendPrompt struct {
	Prompt string `json:"prompt"`
	About  About  `json:"about"`
}

// TurnDelta is an event of GET /api/conversations/{id}/stream: the turn
// running as it is (type turn, first and last), text added to a part
// (text), a part new or changed (part), or the turn's notes (notes).
type TurnDelta struct {
	Type  string   `json:"type"`
	Turn  *Turn    `json:"turn,omitempty"`
	Index int      `json:"index"`
	Text  string   `json:"text,omitempty"`
	Part  *Part    `json:"part,omitempty"`
	Notes []string `json:"notes,omitempty"`
}

// Commit is one commit of a pull request. Checks is the state of its
// checks (SUCCESS, FAILURE, PENDING, ...), empty when it has none.
type Commit struct {
	OID      string `json:"oid"`
	Headline string `json:"headline"`
	Author   string `json:"author"`
	// At is in RFC 3339.
	At     string `json:"at"`
	URL    string `json:"url"`
	Checks string `json:"checks,omitempty"`
}

// Commits are the last commits of a pull request, oldest first, and how
// many it has.
type Commits struct {
	Commits []Commit `json:"commits"`
	Total   int      `json:"total"`
}

// Viewed are the paths of a pull request's files the viewer marked as
// viewed.
type Viewed struct {
	Paths []string `json:"paths"`
}

// ViewedWrite marks the file at Path of the pull request ID (Repo#Number)
// as viewed, or with Viewed false not.
type ViewedWrite struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	ID     string `json:"id"`
	Path   string `json:"path"`
	Viewed bool   `json:"viewed"`
}
