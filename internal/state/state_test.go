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
