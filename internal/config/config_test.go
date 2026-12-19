package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func write(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestMissingFileGivesTheDefaults(t *testing.T) {
	c, err := Load(filepath.Join(t.TempDir(), "none.toml"))
	if err != nil || c.Port != DefaultPort || len(c.Views) != len(Defaults()) || c.Views[0].ID != "review-requested" {
		t.Errorf("Load = %+v, %v", c, err)
	}
}

func TestViewsAreAddedAfterTheDefaults(t *testing.T) {
	c, err := Load(write(t, `
port = 7800

[[views]]
name = "Renovate · my repos"
query = "is:open is:pr user:octocat author:renovate[bot]"

[[views]]
name = "Renovate: my repos"
query = "is:open is:pr author:renovate[bot]"
limit = 30
action = "approve-and-merge"

[[views]]
name = "レビュー"
query = "is:open is:pr"
`))
	if err != nil {
		t.Fatal(err)
	}
	if c.Port != 7800 {
		t.Errorf("port %d", c.Port)
	}
	saved := c.Views[len(Defaults()):]
	want := []View{
		{ID: "renovate-my-repos", Section: SectionSaved, Name: "Renovate · my repos", Query: "is:open is:pr user:octocat author:renovate[bot]", Limit: DefaultLimit},
		{ID: "renovate-my-repos-2", Section: SectionSaved, Name: "Renovate: my repos", Query: "is:open is:pr author:renovate[bot]", Limit: 30, Action: "approveMerge"},
		{ID: "view", Section: SectionSaved, Name: "レビュー", Query: "is:open is:pr", Limit: DefaultLimit},
	}
	if len(saved) != len(want) {
		t.Fatalf("views %+v", saved)
	}
	for i := range want {
		if saved[i] != want[i] {
			t.Errorf("view %d = %+v, want %+v", i, saved[i], want[i])
		}
	}
}

func TestDefaultsCanBeTurnedOff(t *testing.T) {
	c, err := Load(write(t, "default_views = false\n[[views]]\nname = \"Mine\"\nquery = \"is:open author:@me\"\n"))
	if err != nil || len(c.Views) != 1 || c.Views[0].ID != "mine" {
		t.Errorf("Load = %+v, %v", c.Views, err)
	}
}

func TestMistakesSayWhere(t *testing.T) {
	for _, tc := range []struct{ body, want string }{
		{"port = \"x\"\n", ":1:"},
		{"\n\nprot = 1\n", ":3:1: unknown key prot"},
		{"[[views]]\nquery = \"is:pr\"\n", "views[0]: no name"},
		{"[[views]]\nname = \"A\"\n", "views[0] (A): no query"},
		{"[[views]]\nname = \"A\"\nquery = \"is:pr\"\nlimit = 5000\n", "limit 5000"},
		{"port = 70000\n", "port 70000"},
		{"[[views]]\nname = \"A\"\nquery = \"is:pr\"\naction = \"merge-all\"\n", `action "merge-all" is not one of approve, approve-and-merge, assign-me`},
	} {
		_, err := Load(write(t, tc.body))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: %v, want %q", tc.body, err, tc.want)
		}
	}
}

func TestPath(t *testing.T) {
	t.Setenv("GH_SITE_CONFIG", "")
	t.Setenv("XDG_CONFIG_HOME", "/x/config")
	if p := Path(); p != "/x/config/gh-site/config.toml" {
		t.Errorf("Path() = %q", p)
	}
	t.Setenv("GH_SITE_CONFIG", "/y/c.toml")
	if p := Path(); p != "/y/c.toml" {
		t.Errorf("Path() = %q", p)
	}
}

func TestHomeAndRepositories(t *testing.T) {
	c, err := Load(write(t, "[home]\nitems = 5\n\n[repositories]\nsearch_only = [\"big-org\"]\n"))
	if err != nil || c.HomeItems != 5 || len(c.SearchOnly) != 1 || c.SearchOnly[0] != "big-org" {
		t.Errorf("Load = %+v, %v", c, err)
	}
	if c, _ := Load(filepath.Join(t.TempDir(), "none.toml")); c.HomeItems != DefaultHomeItems {
		t.Errorf("default home items %d", c.HomeItems)
	}
	for _, body := range []string{"[home]\nitems = 11\n", "[repositories]\nsearch_only = [\"a/b\"]\n"} {
		if _, err := Load(write(t, body)); err == nil {
			t.Errorf("%q: no error", body)
		}
	}
}

func TestReadOnOpenCanBeTurnedOff(t *testing.T) {
	c, err := Load(filepath.Join(t.TempDir(), "none.toml"))
	if err != nil || !c.ReadOnOpen {
		t.Errorf("default %v %v", c.ReadOnOpen, err)
	}
	c, err = Load(write(t, "[inbox]\nread_on_open = false\n"))
	if err != nil || c.ReadOnOpen {
		t.Errorf("off %v %v", c.ReadOnOpen, err)
	}
}

func TestAI(t *testing.T) {
	home, _ := os.UserHomeDir()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[ai]\nagent = \"copilot\"\nclones = [\"~/src\", \"/work/src/\"]\nhome_instructions = false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil || c.Agent != "copilot" || !slices.Equal(c.Clones, []string{filepath.Join(home, "src"), "/work/src"}) || c.HomeInstructions {
		t.Errorf("%+v %v", c, err)
	}
	if c, _ := Load(filepath.Join(t.TempDir(), "none.toml")); c.Agent != "claude" || !c.HomeInstructions || c.Clones != nil {
		t.Errorf("defaults %+v", c)
	}
	for _, bad := range []string{"[ai]\nagent = \"gemini\"\n", "[ai]\nclones = [\"src\"]\n"} {
		if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
}
