package state

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func open(t *testing.T, path string) *State {
	t.Helper()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestFavoritesOutliveARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.db")
	s := open(t, path)
	for _, r := range []string{"octo-org/tool", "octocat/hello", "octo-org/web", "octocat/hello"} {
		if err := s.AddFavorite(r); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.OrderFavorites([]string{"octo-org/web", "octo-org/tool", "gone/repo"}); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveFavorite("OCTO-ORG/TOOL"); err != nil {
		t.Fatal(err)
	}
	s.Close()

	s = open(t, path)
	defer s.Close()
	got, err := s.Favorites()
	if want := []string{"octo-org/web", "octocat/hello"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("favorites %v, want %v (%v)", got, want, err)
	}
	if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("mode %v %v", st.Mode(), err)
	}
}

func TestRecent(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "state.db"))
	defer s.Close()
	at := time.Unix(1_800_000_000, 0)
	for i := range keepRecent + 5 {
		if err := s.Opened(RecentRepo, fmt.Sprintf("octo-org/r%d", i), at.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Opened(RecentRepo, "octo-org/r10", at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	got, err := s.Recent(RecentRepo, 3)
	if want := []string{"octo-org/r10", "octo-org/r54", "octo-org/r53"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("recent %v, want %v (%v)", got, want, err)
	}
	all, _ := s.Recent(RecentRepo, 1000)
	if len(all) != keepRecent {
		t.Errorf("kept %d", len(all))
	}
}

func TestNewerSchemaIsLeftAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.db")
	s := open(t, path)
	if err := s.AddFavorite("octo-org/tool"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(fmt.Sprintf("PRAGMA user_version = %d", len(migrations)+1)); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if _, err := Open(path); !errors.Is(err, ErrNewer) {
		t.Errorf("Open: %v", err)
	}
	// and the file still holds what it held
	if b, err := os.ReadFile(path); err != nil || len(b) == 0 {
		t.Errorf("the file: %v", err)
	}
}

func TestConversations(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	at := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	for i, id := range []string{"a", "b"} {
		if err := s.PutConversation(Conversation{ID: id, Agent: "claude", Repo: "octo-org/tool", Title: "Is #1 safe?", Created: at, Updated: at.Add(time.Duration(i) * time.Minute)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.PutTurn("a", 0, []byte(`{"prompt":"x"}`)); err != nil {
		t.Fatal(err)
	}
	if err := s.PutTurn("a", 0, []byte(`{"prompt":"y"}`)); err != nil {
		t.Fatal(err)
	}
	if err := s.PutTurn("a", 1, []byte(`{"prompt":"z"}`)); err != nil {
		t.Fatal(err)
	}
	c, _ := s.GetConversation("a")
	c.Session, c.Updated = "s-1", at.Add(time.Hour)
	if err := s.PutConversation(c); err != nil {
		t.Fatal(err)
	}
	cs, err := s.Conversations(10)
	if err != nil || len(cs) != 2 || cs[0].ID != "a" || cs[0].Session != "s-1" || !cs[0].Created.Equal(at) {
		t.Fatalf("%+v %v", cs, err)
	}
	turns, _ := s.Turns("a")
	if len(turns) != 2 || string(turns[0]) != `{"prompt":"y"}` {
		t.Errorf("turns %q", turns)
	}
	if err := s.DeleteConversation("a"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetConversation("a"); !errors.Is(err, ErrNoConversation) {
		t.Errorf("deleted: %v", err)
	}
	if turns, _ := s.Turns("a"); len(turns) != 0 {
		t.Errorf("its turns are left: %q", turns)
	}
}

func TestTrust(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "state.db"))
	at := time.UnixMilli(1_900_000_000_000)
	if tr, err := s.TrustOf("octo-org/tool"); err != nil || tr.Level != "" {
		t.Fatalf("%+v %v", tr, err)
	}
	if err := s.PutTrust(Trust{Repo: "octo-org/tool", Level: "read", Created: at}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutTrust(Trust{Repo: "Octo-Org/Tool", Level: "terminal", Created: at}); err != nil {
		t.Fatal(err)
	}
	if tr, _ := s.TrustOf("OCTO-ORG/tool"); tr.Level != "terminal" || !tr.Created.Equal(at) {
		t.Errorf("%+v", tr)
	}
	if all, _ := s.Trusted(); len(all) != 1 {
		t.Errorf("%+v", all)
	}
	if err := s.DeleteTrust("octo-org/TOOL"); err != nil {
		t.Fatal(err)
	}
	if all, _ := s.Trusted(); len(all) != 0 {
		t.Errorf("still %+v", all)
	}
	// a conversation keeps the level it was started with
	c := Conversation{ID: "c", Agent: "claude", Repo: "octo-org/tool", Title: "t", Level: "read", Created: at, Updated: at}
	_ = s.PutConversation(c)
	c.Level = "terminal"
	_ = s.PutConversation(c)
	if got, _ := s.GetConversation("c"); got.Level != "read" {
		t.Errorf("level %q", got.Level)
	}
}
