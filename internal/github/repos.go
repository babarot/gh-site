package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/babarot/gh-site/internal/model"
)

// Card is one repository's card on the home page.
type Card struct {
	// Repo is owner/name as asked for.
	Repo string
	// Found is false when the repository is gone or not readable.
	Found bool
	// Issues and PRs are how many are open.
	Issues, PRs int
	// Items are the open issues and pull requests updated last.
	Items []model.Item
}

// MaxCards is the most cards Cards reads in one query.
const MaxCards = 25

// Cards reads, in one query, how many issues and pull requests are open in
// each repository and the n updated last. A query of 6 cards of 3 costs 1
// point.
func (c *Client) Cards(ctx context.Context, repos []string, n int) ([]Card, int, error) {
	if len(repos) == 0 {
		return nil, 0, nil
	}
	if len(repos) > MaxCards {
		return nil, 0, fmt.Errorf("cards: %d at once, more than %d", len(repos), MaxCards)
	}
	var decl, body strings.Builder
	vars := map[string]any{"n": n}
	decl.WriteString("$n: Int!")
	for i, r := range repos {
		owner, name, ok := strings.Cut(r, "/")
		if !ok {
			return nil, 0, fmt.Errorf("cards: %q is not owner/name", r)
		}
		vars[fmt.Sprintf("o%d", i)], vars[fmt.Sprintf("r%d", i)] = owner, name
		vars[fmt.Sprintf("q%d", i)] = "repo:" + r + " is:open sort:updated-desc"
		fmt.Fprintf(&decl, ", $o%d: String!, $r%d: String!, $q%d: String!", i, i, i)
		fmt.Fprintf(&body, `c%d: repository(owner: $o%d, name: $r%d) { issues(states: OPEN) { totalCount } pullRequests(states: OPEN) { totalCount } }
s%d: search(type: ISSUE, query: $q%d, first: $n) { nodes { __typename ... on Issue { %s } ... on PullRequest { isDraft %s } } }
`, i, i, i, i, i, itemFields, itemFields)
	}
	q := "query(" + decl.String() + ") {\n" + body.String() + rateLimitField + "\n}"
	type counts struct {
		Issues       struct{ TotalCount int }
		PullRequests struct{ TotalCount int }
	}
	type found struct {
		Nodes []itemNode
	}
	// A repository gone or not readable comes back null, with an error
	// beside the other cards' data
	raw := map[string]json.RawMessage{}
	if err := c.query(ctx, q, vars, &raw); err != nil && !onlyNotFound(err) {
		return nil, 0, fmt.Errorf("cards: %w", err)
	}
	var rl struct{ Cost int }
	_ = json.Unmarshal(raw["rateLimit"], &rl)
	out := make([]Card, len(repos))
	for i, r := range repos {
		out[i].Repo = r
		var cn *counts
		if err := json.Unmarshal(raw[fmt.Sprintf("c%d", i)], &cn); err != nil || cn == nil {
			continue
		}
		out[i].Found, out[i].Issues, out[i].PRs = true, cn.Issues.TotalCount, cn.PullRequests.TotalCount
		var s found
		_ = json.Unmarshal(raw[fmt.Sprintf("s%d", i)], &s)
		for _, nd := range s.Nodes {
			if nd.ID != "" {
				out[i].Items = append(out[i].Items, nd.item())
			}
		}
	}
	return out, rl.Cost, nil
}

// onlyNotFound says whether err is GraphQL errors that all say something
// was not found or not readable: the data beside them is good.
func onlyNotFound(err error) bool {
	ge, ok := errors.AsType[*api.GraphQLError](err)
	if !ok || len(ge.Errors) == 0 {
		return false
	}
	for _, e := range ge.Errors {
		if e.Type != "NOT_FOUND" && e.Type != "FORBIDDEN" {
			return false
		}
	}
	return true
}

// RepoPage is one page of the repositories the user can read.
type RepoPage struct {
	Repos []model.Repo
	Total int
	// Next is the cursor of the next page; empty on the last.
	Next string
}

const repoFields = `id nameWithOwner description isPrivate isArchived isFork pushedAt`

type repoNode struct {
	ID            string
	NameWithOwner string
	Description   string
	IsPrivate     bool
	IsArchived    bool
	IsFork        bool
	PushedAt      *time.Time
}

func (n repoNode) repo() model.Repo {
	r := model.Repo{ID: n.ID, Name: n.NameWithOwner, Description: n.Description, Private: n.IsPrivate, Archived: n.IsArchived, Fork: n.IsFork}
	if n.PushedAt != nil {
		r.PushedAt = *n.PushedAt
	}
	return r
}

// Repos reads a page of 100 of the repositories the user owns, collaborates
// on, or can read as a member of their organization. A page costs 1 point.
func (c *Client) Repos(ctx context.Context, after string) (RepoPage, error) {
	var resp struct {
		Viewer struct {
			Repositories struct {
				TotalCount int
				PageInfo   struct {
					HasNextPage bool
					EndCursor   string
				}
				Nodes []repoNode
			}
		}
	}
	q := `query($after: String) { viewer { repositories(first: 100, after: $after,
	  affiliations: [OWNER, COLLABORATOR, ORGANIZATION_MEMBER], ownerAffiliations: [OWNER, COLLABORATOR, ORGANIZATION_MEMBER],
	  orderBy: {field: PUSHED_AT, direction: DESC}) {
	  totalCount pageInfo { hasNextPage endCursor } nodes { ` + repoFields + ` } } } ` + rateLimitField + ` }`
	vars := map[string]any{"after": nil}
	if after != "" {
		vars["after"] = after
	}
	if err := c.query(ctx, q, vars, &resp); err != nil {
		return RepoPage{}, fmt.Errorf("repositories: %w", err)
	}
	rs := resp.Viewer.Repositories
	p := RepoPage{Total: rs.TotalCount}
	if rs.PageInfo.HasNextPage {
		p.Next = rs.PageInfo.EndCursor
	}
	for _, n := range rs.Nodes {
		if n.ID != "" {
			p.Repos = append(p.Repos, n.repo())
		}
	}
	return p, nil
}

// Contributed are the repositories the user committed to in the last year,
// owner/name. It costs 1 point and takes some seconds.
func (c *Client) Contributed(ctx context.Context) ([]string, error) {
	var resp struct {
		Viewer struct {
			ContributionsCollection struct {
				CommitContributionsByRepository []struct {
					Repository struct{ NameWithOwner string }
				}
			}
		}
	}
	q := `query { viewer { contributionsCollection { commitContributionsByRepository(maxRepositories: 100) { repository { nameWithOwner } } } } ` + rateLimitField + ` }`
	if err := c.query(ctx, q, nil, &resp); err != nil {
		return nil, fmt.Errorf("contributions: %w", err)
	}
	var out []string
	for _, r := range resp.Viewer.ContributionsCollection.CommitContributionsByRepository {
		out = append(out, r.Repository.NameWithOwner)
	}
	return out, nil
}

// SearchRepos searches GitHub's repositories: for owners whose
// repositories are not kept.
func (c *Client) SearchRepos(ctx context.Context, q string) ([]model.Repo, error) {
	var resp struct {
		Search struct {
			Nodes []repoNode
		}
	}
	query := `query($q: String!) { search(type: REPOSITORY, query: $q, first: 20) { nodes { ... on Repository { ` + repoFields + ` } } } ` + rateLimitField + ` }`
	if err := c.query(ctx, query, map[string]any{"q": q}, &resp); err != nil {
		return nil, fmt.Errorf("search repositories: %w", err)
	}
	var out []model.Repo
	for _, n := range resp.Search.Nodes {
		if n.ID != "" {
			out = append(out, n.repo())
		}
	}
	return out, nil
}
