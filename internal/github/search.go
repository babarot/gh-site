package github

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/babarot/gh-site/internal/model"
)

// PageSize is how many items one page of a list holds. A search costs
// about the same for 30 items as for 1, and 30 fill a screen.
const PageSize = 30

// Page is one page of a search's results.
type Page struct {
	Items []model.Item
	// Total is how many items match, of which GitHub returns no more than
	// 1000.
	Total int
	// Next is the cursor of the page after this one; empty on the last.
	Next string
	// Cost is the points the search spent.
	Cost int
}

// itemFields are the fields of an issue or pull request a list shows: none
// that GitHub works out per item, so a page of 30 costs 1 point.
const itemFields = `id number title state url createdAt updatedAt
	repository { nameWithOwner } author { login ... on Bot { avatarUrl(size: 80) } }
	labels(first: 10) { nodes { name color } }
	assignees(first: 5) { nodes { login } }
	comments { totalCount }`

const searchQuery = `query($q: String!, $first: Int!, $after: String) {
  search(type: ISSUE, query: $q, first: $first, after: $after) {
    issueCount
    pageInfo { hasNextPage endCursor }
    nodes {
      __typename
      ... on Issue { ` + itemFields + ` }
      ... on PullRequest { isDraft ` + itemFields + ` }
    }
  }
  ` + rateLimitField + `
}`

type itemNode struct {
	Typename   string `json:"__typename"`
	ID         string
	Number     int
	Title      string
	State      string
	IsDraft    bool
	CreatedAt  time.Time
	UpdatedAt  time.Time
	Repository struct{ NameWithOwner string }
	Author     *login
	Labels     struct {
		Nodes []struct{ Name, Color string }
	}
	Assignees struct {
		Nodes []struct{ Login string }
	}
	Comments struct{ TotalCount int }
}

func (n itemNode) item() model.Item {
	it := model.Item{
		ID: n.ID, Repo: n.Repository.NameWithOwner, Number: n.Number, PR: n.Typename == "PullRequest",
		State: n.State, Draft: n.IsDraft, Title: n.Title, Comments: n.Comments.TotalCount,
		CreatedAt: n.CreatedAt, UpdatedAt: n.UpdatedAt,
	}
	it.Author, it.AuthorAvatarURL = n.Author.name(), n.Author.picture()
	for _, l := range n.Labels.Nodes {
		it.Labels = append(it.Labels, model.Label{Name: l.Name, Color: l.Color})
	}
	for _, a := range n.Assignees.Nodes {
		it.Assignees = append(it.Assignees, a.Login)
	}
	return it
}

// Search reads one page of issues and pull requests matching q, most
// recently updated first, after the cursor (empty for the first page).
func (c *Client) Search(ctx context.Context, q, after string) (Page, error) {
	var resp struct {
		Search struct {
			IssueCount int
			PageInfo   struct {
				HasNextPage bool
				EndCursor   string
			}
			Nodes []itemNode
		}
		RateLimit struct{ Cost int }
	}
	vars := map[string]any{"q": q + " sort:updated-desc", "first": PageSize, "after": nil}
	if after != "" {
		vars["after"] = after
	}
	if err := c.query(ctx, searchQuery, vars, &resp); err != nil {
		return Page{}, fmt.Errorf("search: %w", err)
	}
	p := Page{Total: resp.Search.IssueCount, Cost: resp.RateLimit.Cost}
	if resp.Search.PageInfo.HasNextPage {
		p.Next = resp.Search.PageInfo.EndCursor
	}
	for _, n := range resp.Search.Nodes {
		// A search for issues returns nothing else, but a node it cannot
		// show (one being deleted) comes back empty
		if n.ID != "" {
			p.Items = append(p.Items, n.item())
		}
	}
	return p, nil
}

// MaxStatuses is the most pull requests PRStatuses reads at once: the most
// nodes GitHub takes.
const MaxStatuses = 100

const statusQuery = `query($ids: [ID!]!) {
  nodes(ids: $ids) {
    ... on PullRequest {
      id headRefOid reviewDecision mergeable additions deletions
      commits(last: 1) { nodes { commit { statusCheckRollup { state } } } }
    }
  }
  ` + rateLimitField + `
}`

// PRStatuses reads the checks, review decision and mergeability of the pull
// requests by their node IDs, at most MaxStatuses. A pull request gone or
// not readable is left out.
func (c *Client) PRStatuses(ctx context.Context, ids []string) ([]model.PRStatus, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if len(ids) > MaxStatuses {
		return nil, fmt.Errorf("pull request statuses: %d at once, more than %d", len(ids), MaxStatuses)
	}
	var resp struct {
		Nodes []*struct {
			ID             string
			HeadRefOid     string
			ReviewDecision string
			Mergeable      string
			Additions      int
			Deletions      int
			Commits        struct {
				Nodes []struct {
					Commit struct {
						StatusCheckRollup *struct{ State string }
					}
				}
			}
		}
	}
	if err := c.query(ctx, statusQuery, map[string]any{"ids": ids}, &resp); err != nil {
		return nil, fmt.Errorf("pull request statuses: %w", err)
	}
	var out []model.PRStatus
	for _, n := range resp.Nodes {
		if n == nil || n.ID == "" {
			continue
		}
		st := model.PRStatus{ID: n.ID, Review: n.ReviewDecision, Mergeable: n.Mergeable, HeadOID: n.HeadRefOid, Additions: n.Additions, Deletions: n.Deletions}
		if len(n.Commits.Nodes) > 0 && n.Commits.Nodes[0].Commit.StatusCheckRollup != nil {
			st.Checks = n.Commits.Nodes[0].Commit.StatusCheckRollup.State
		}
		out = append(out, st)
	}
	return out, nil
}

// MaxCounts is the most searches Counts makes in one query.
const MaxCounts = 30

// Counts reads how many issues and pull requests match each query, in one
// query that asks for no items: it costs 1 point however many it counts.
func (c *Client) Counts(ctx context.Context, queries []string) ([]int, error) {
	if len(queries) == 0 {
		return nil, nil
	}
	if len(queries) > MaxCounts {
		return nil, fmt.Errorf("count: %d searches, more than %d", len(queries), MaxCounts)
	}
	var params, fields strings.Builder
	vars := make(map[string]any, len(queries))
	for i, q := range queries {
		fmt.Fprintf(&params, "$q%d: String!, ", i)
		fmt.Fprintf(&fields, "c%d: search(type: ISSUE, query: $q%d, first: 0) { issueCount }\n", i, i)
		vars[fmt.Sprintf("q%d", i)] = q
	}
	q := "query(" + strings.TrimSuffix(params.String(), ", ") + ") {\n" + fields.String() + rateLimitField + "\n}"
	var resp map[string]json.RawMessage
	if err := c.query(ctx, q, vars, &resp); err != nil {
		return nil, fmt.Errorf("count: %w", err)
	}
	out := make([]int, len(queries))
	for i := range queries {
		var s struct{ IssueCount int }
		if err := json.Unmarshal(resp[fmt.Sprintf("c%d", i)], &s); err != nil {
			return nil, fmt.Errorf("count: %w", err)
		}
		out[i] = s.IssueCount
	}
	return out, nil
}
