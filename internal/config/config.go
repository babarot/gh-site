// Package config reads the user's config file. gh-site never writes it: it
// is often kept in dotfiles, and may be read-only.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// DefaultLimit is how many items a view holds when its limit is not set.
const DefaultLimit = 100

// MaxLimit is the most items a view may hold: GitHub's search returns no
// more than 1000 for one query.
const MaxLimit = 1000

// Sections a view is listed under.
const (
	SectionPulls  = "pulls"
	SectionIssues = "issues"
	SectionSaved  = "saved"
)

// Config is what the config file says, with the defaults for what it does
// not.
type Config struct {
	// Port is the port the server listens on, when --port is not given.
	Port int
	// Views are the lists in the sidebar, in order: the built-in ones
	// unless the file turns them off, then the file's own.
	Views []View
	// HomeItems is how many issues and pull requests each card on the
	// home page shows before it is opened up.
	HomeItems int
	// SearchOnly are owners (organizations, mostly) whose repositories are
	// not kept, but searched on GitHub when the user looks for one: for an
	// organization with too many to keep.
	SearchOnly []string
	// ReadOnOpen is whether opening an issue or pull request marks its
	// notifications read.
	ReadOnOpen bool
	// Agent is the AI's CLI a new conversation is with, when the user does
	// not choose: claude or copilot.
	Agent string
	// Clones are the directories the user keeps clones under, as
	// <dir>/<host>/<owner>/<repo>, where a repository's instruction files
	// are read from; empty asks ghq.
	Clones []string
	// HomeInstructions is whether the user's own instruction files
	// (~/.claude/CLAUDE.md) go into a conversation's instructions.
	HomeInstructions bool
	// Path is the file read, or would have been when it does not exist.
	Path string
}

// DefaultHomeItems is how many items a home card shows unless the file says.
const DefaultHomeItems = 3

// MaxHomeItems is the most a home card may show at first.
const MaxHomeItems = 10

// View is a list defined by a GitHub search query.
type View struct {
	// ID names the view in URLs: made from its section and name.
	ID      string
	Section string
	Name    string
	Query   string
	// Limit is the most items the list holds.
	Limit int
	// Action is the change its list offers first for what is chosen in
	// it, as one of Actions' values; empty for none. It is never made
	// without the user confirming it.
	Action string
}

// Actions are what a view's action may be in the file, and the change of
// the API each names.
var Actions = map[string]string{
	"approve-and-merge": "approveMerge",
	"approve":           "approve",
	"merge":             "merge",
	"assign-me":         "assign",
	"close":             "close",
	"reopen":            "reopen",
}

// DefaultPort is the port when neither the file nor --port sets one.
const DefaultPort = 7744

// Defaults are the built-in views.
func Defaults() []View {
	v := func(id, section, name, q string) View {
		return View{ID: id, Section: section, Name: name, Query: q, Limit: DefaultLimit}
	}
	return []View{
		v("review-requested", SectionPulls, "Review requests", "is:open is:pr review-requested:@me"),
		v("pulls-created", SectionPulls, "Created", "is:open is:pr author:@me"),
		v("pulls-involved", SectionPulls, "Involved", "is:open is:pr involves:@me"),
		v("issues-assigned", SectionIssues, "Assigned", "is:open is:issue assignee:@me"),
		v("issues-created", SectionIssues, "Created", "is:open is:issue author:@me"),
		v("issues-involved", SectionIssues, "Involved", "is:open is:issue involves:@me"),
	}
}

// Path is where the config file is: $GH_SITE_CONFIG, else
// $XDG_CONFIG_HOME/gh-site/config.toml, else ~/.config/gh-site/config.toml
// (on macOS too, as gh does).
func Path() string {
	if p := os.Getenv("GH_SITE_CONFIG"); p != "" {
		return p
	}
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			home = "."
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "gh-site", "config.toml")
}

// file is the config file as written.
type file struct {
	Port         int        `toml:"port"`
	DefaultViews *bool      `toml:"default_views"`
	Views        []fileView `toml:"views"`
	Home         struct {
		Items int `toml:"items"`
	} `toml:"home"`
	Repositories struct {
		SearchOnly []string `toml:"search_only"`
	} `toml:"repositories"`
	Inbox struct {
		ReadOnOpen *bool `toml:"read_on_open"`
	} `toml:"inbox"`
	AI struct {
		Agent            string   `toml:"agent"`
		Clones           []string `toml:"clones"`
		HomeInstructions *bool    `toml:"home_instructions"`
	} `toml:"ai"`
}

// Agents are the AI CLIs a conversation can be with.
var Agents = []string{"claude", "copilot"}

type fileView struct {
	Name  string `toml:"name"`
	Query string `toml:"query"`
	Limit int    `toml:"limit"`
	// Action is one of Actions' keys.
	Action string `toml:"action"`
}

// Load reads the config file at path. A missing file is no error: it gives
// the defaults. A mistake in the file is, with where it is.
func Load(path string) (Config, error) {
	c := Config{Port: DefaultPort, Views: Defaults(), HomeItems: DefaultHomeItems, ReadOnOpen: true, Agent: Agents[0], HomeInstructions: true, Path: path}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	var f file
	dec := toml.NewDecoder(bytes.NewReader(b)).DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return c, describe(path, err)
	}
	if f.Port != 0 {
		if f.Port < 1 || f.Port > 65535 {
			return c, fmt.Errorf("%s: port %d is not a port", path, f.Port)
		}
		c.Port = f.Port
	}
	if n := f.Home.Items; n != 0 {
		if n < 1 || n > MaxHomeItems {
			return c, fmt.Errorf("%s: home.items %d is not between 1 and %d", path, n, MaxHomeItems)
		}
		c.HomeItems = n
	}
	for _, o := range f.Repositories.SearchOnly {
		o = strings.TrimSpace(o)
		if o == "" || strings.ContainsAny(o, "/ ") {
			return c, fmt.Errorf("%s: repositories.search_only: %q is not an owner", path, o)
		}
		c.SearchOnly = append(c.SearchOnly, o)
	}
	if f.Inbox.ReadOnOpen != nil {
		c.ReadOnOpen = *f.Inbox.ReadOnOpen
	}
	if a := f.AI.Agent; a != "" {
		if !slices.Contains(Agents, a) {
			return c, fmt.Errorf("%s: ai.agent %q is not one of %s", path, a, strings.Join(Agents, ", "))
		}
		c.Agent = a
	}
	for _, d := range f.AI.Clones {
		if home, err := os.UserHomeDir(); err == nil && (d == "~" || strings.HasPrefix(d, "~/")) {
			d = filepath.Join(home, strings.TrimPrefix(d, "~"))
		}
		if !filepath.IsAbs(d) {
			return c, fmt.Errorf("%s: ai.clones: %q is not an absolute path", path, d)
		}
		c.Clones = append(c.Clones, filepath.Clean(d))
	}
	if f.AI.HomeInstructions != nil {
		c.HomeInstructions = *f.AI.HomeInstructions
	}
	if f.DefaultViews != nil && !*f.DefaultViews {
		c.Views = nil
	}
	taken := map[string]bool{}
	for _, v := range c.Views {
		taken[v.ID] = true
	}
	for i, fv := range f.Views {
		where := fmt.Sprintf("%s: views[%d]", path, i)
		name, query := strings.TrimSpace(fv.Name), strings.TrimSpace(fv.Query)
		switch {
		case name == "":
			return c, fmt.Errorf("%s: no name", where)
		case query == "":
			return c, fmt.Errorf("%s (%s): no query", where, name)
		case fv.Limit < 0 || fv.Limit > MaxLimit:
			return c, fmt.Errorf("%s (%s): limit %d is not between 1 and %d", where, name, fv.Limit, MaxLimit)
		}
		action, ok := Actions[fv.Action]
		if fv.Action != "" && !ok {
			names := slices.Sorted(maps.Keys(Actions))
			return c, fmt.Errorf("%s (%s): action %q is not one of %s", where, name, fv.Action, strings.Join(names, ", "))
		}
		limit := fv.Limit
		if limit == 0 {
			limit = DefaultLimit
		}
		id := slug(name)
		if id == "" {
			id = "view"
		}
		for base, n := id, 2; taken[id]; n++ {
			id = fmt.Sprintf("%s-%d", base, n)
		}
		taken[id] = true
		c.Views = append(c.Views, View{ID: id, Section: SectionSaved, Name: name, Query: query, Limit: limit, Action: action})
	}
	return c, nil
}

// describe says where in the file a mistake is.
func describe(path string, err error) error {
	if se, ok := errors.AsType[*toml.StrictMissingError](err); ok && len(se.Errors) > 0 {
		var keys []string
		for _, e := range se.Errors {
			keys = append(keys, strings.Join(e.Key(), "."))
		}
		row, col := se.Errors[0].Position()
		return fmt.Errorf("%s:%d:%d: unknown key %s", path, row, col, strings.Join(keys, ", "))
	}
	if de, ok := errors.AsType[*toml.DecodeError](err); ok {
		row, col := de.Position()
		return fmt.Errorf("%s:%d:%d: %s", path, row, col, de.Error())
	}
	return fmt.Errorf("%s: %w", path, err)
}

// slug makes name fit in a URL: lower case letters and digits of ASCII,
// with one - for each run of anything else.
func slug(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			dash = false
			continue
		}
		dash = true
	}
	return b.String()
}
