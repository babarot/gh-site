package server

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/babarot/gh-site/internal/model"
)

// Events about what only this machine keeps.
const (
	eventFavorites = "favorites"
	recentRepo     = "repo"
	// shown is how many recent, active and matching repositories are
	// offered.
	shown = 10
	// maxBody is the largest request body the API reads.
	maxBody = 64 << 10
)

var repoName = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})/[A-Za-z0-9._-]{1,100}$`)

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	favs, err := s.Local.Favorites()
	if err != nil {
		fail(w, http.StatusInternalServerError, Error{Error: err.Error()})
		return
	}
	// The home page is where the repository list is first wanted
	if _, err := s.Backend.Repos(); err != nil {
		s.Log.Warn("start reading the repositories", "err", err.Error())
	}
	h, err := s.Backend.Home(visible(r), favs, s.HomeItems)
	if err != nil {
		fail(w, http.StatusBadGateway, Error{Error: err.Error()})
		return
	}
	out := Home{Cards: []Card{}, Items: s.HomeItems, Refreshing: h.Refreshing}
	for _, c := range h.Cards {
		card := Card{Repo: c.Repo, Found: c.Found, Issues: c.Issues, PRs: c.PRs, Items: []Item{}}
		if !c.FetchedAt.IsZero() {
			card.FetchedAt = c.FetchedAt.UTC().Format(time.RFC3339)
		}
		for _, it := range c.Items {
			card.Items = append(card.Items, item(it))
		}
		out.Cards = append(out.Cards, card)
	}
	writeJSON(w, out)
}

func repo(r model.Repo) Repo {
	out := Repo{Name: r.Name, Description: r.Description, Private: r.Private, Archived: r.Archived}
	if !r.PushedAt.IsZero() {
		out.PushedAt = r.PushedAt.UTC().Format(time.RFC3339)
	}
	return out
}

// repos is GET /api/repos?q=: the favorites, the recent and active
// repositories, and those matching q.
func (s *Server) repos(w http.ResponseWriter, r *http.Request) {
	held, err := s.Backend.Repos()
	if err != nil {
		fail(w, http.StatusInternalServerError, Error{Error: err.Error()})
		return
	}
	byName := map[string]model.Repo{}
	for _, x := range held.Repos {
		byName[strings.ToLower(x.Name)] = x
	}
	known := func(names []string) []Repo {
		out := []Repo{}
		for _, n := range names {
			if x, ok := byName[strings.ToLower(n)]; ok {
				out = append(out, repo(x))
			} else {
				out = append(out, Repo{Name: n})
			}
		}
		return out
	}
	favs, err := s.Local.Favorites()
	if err != nil {
		fail(w, http.StatusInternalServerError, Error{Error: err.Error()})
		return
	}
	recent, err := s.Local.Recent(recentRepo, shown)
	if err != nil {
		fail(w, http.StatusInternalServerError, Error{Error: err.Error()})
		return
	}
	active, err := s.Backend.Active(shown + len(favs) + len(recent))
	if err != nil {
		fail(w, http.StatusInternalServerError, Error{Error: err.Error()})
		return
	}
	// Each repository is offered once, in the first group it is in
	seen := map[string]bool{}
	only := func(names []string, n int) []string {
		var out []string
		for _, x := range names {
			if k := strings.ToLower(x); !seen[k] && len(out) < n {
				seen[k] = true
				out = append(out, x)
			}
		}
		return out
	}
	out := Repos{
		Favorites: known(only(favs, len(favs))),
		Recent:    known(only(recent, shown)),
		Active:    known(only(active, shown)),
		Matches:   []Repo{},
		Held:      len(held.Repos), Reading: held.Reading, Done: held.Done, Total: held.Total,
	}
	if q := strings.TrimSpace(r.URL.Query().Get("q")); q != "" {
		found, err := s.Backend.FindRepos(visible(r), q, 30)
		if err != nil {
			out.Warning = "could not search GitHub: " + err.Error()
		}
		for _, x := range found {
			out.Matches = append(out.Matches, repo(x))
		}
	}
	writeJSON(w, out)
}

// readJSON reads a request's JSON body into v, saying why when it cannot.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	return readJSONUpTo(w, r, v, maxBody)
}

func readJSONUpTo(w http.ResponseWriter, r *http.Request, v any, max int64) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, max))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		fail(w, http.StatusBadRequest, Error{Error: "the body is not what this API takes: " + err.Error()})
		return false
	}
	return true
}

func validRepo(w http.ResponseWriter, name string) bool {
	if !repoName.MatchString(name) {
		fail(w, http.StatusBadRequest, Error{Error: "not owner/name: " + name})
		return false
	}
	return true
}

// favoritesChanged answers with the favorites and tells the other pages.
func (s *Server) favoritesChanged(w http.ResponseWriter) {
	favs, err := s.Local.Favorites()
	if err != nil {
		fail(w, http.StatusInternalServerError, Error{Error: err.Error()})
		return
	}
	s.Publish(eventFavorites, "")
	writeJSON(w, Favorites{Favorites: favs})
}

func (s *Server) favorites(w http.ResponseWriter, _ *http.Request) {
	favs, err := s.Local.Favorites()
	if err != nil {
		fail(w, http.StatusInternalServerError, Error{Error: err.Error()})
		return
	}
	writeJSON(w, Favorites{Favorites: favs})
}

func (s *Server) addFavorite(w http.ResponseWriter, r *http.Request) {
	var req RepoRequest
	if !readJSON(w, r, &req) || !validRepo(w, req.Repo) {
		return
	}
	if err := s.Local.AddFavorite(req.Repo); err != nil {
		fail(w, http.StatusInternalServerError, Error{Error: err.Error()})
		return
	}
	s.favoritesChanged(w)
}

// removeFavorite is DELETE /api/favorites?repo=owner/name.
func (s *Server) removeFavorite(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("repo")
	if !validRepo(w, name) {
		return
	}
	if err := s.Local.RemoveFavorite(name); err != nil {
		fail(w, http.StatusInternalServerError, Error{Error: err.Error()})
		return
	}
	s.favoritesChanged(w)
}

func (s *Server) orderFavorites(w http.ResponseWriter, r *http.Request) {
	var req OrderRequest
	if !readJSON(w, r, &req) {
		return
	}
	for _, n := range req.Order {
		if !validRepo(w, n) {
			return
		}
	}
	if err := s.Local.OrderFavorites(req.Order); err != nil {
		fail(w, http.StatusInternalServerError, Error{Error: err.Error()})
		return
	}
	s.favoritesChanged(w)
}

// opened is POST /api/opened: the page notes a repository the user opened,
// for the recent ones.
func (s *Server) opened(w http.ResponseWriter, r *http.Request) {
	var req RepoRequest
	if !readJSON(w, r, &req) || !validRepo(w, req.Repo) {
		return
	}
	if err := s.Local.Opened(recentRepo, req.Repo, time.Now()); err != nil {
		fail(w, http.StatusInternalServerError, Error{Error: err.Error()})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
