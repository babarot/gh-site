package store

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/babarot/gh-site/internal/model"
)

func TestViewer(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, _, ok, err := s.Viewer(); ok || err != nil {
		t.Fatalf("an empty store has a viewer: %v, %v", ok, err)
	}
	at := time.Unix(1_800_000_000, 0)
	want := model.Viewer{Login: "octocat", Name: "The Octocat", AvatarURL: "https://avatars.githubusercontent.com/u/1", Orgs: []string{"octo-org"}}
	for range 2 {
		if err := s.PutViewer(want, at); err != nil {
			t.Fatal(err)
		}
	}
	got, gotAt, ok, err := s.Viewer()
	if !ok || err != nil || !got.Equal(want) || !gotAt.Equal(at) {
		t.Errorf("viewer %+v at %v, %v, %v", got, gotAt, ok, err)
	}
}

func TestETag(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, _, ok := s.ETag("u"); ok {
		t.Fatal("an empty store has an ETag")
	}
	_ = s.PutETag("u", `"a"`, []byte("one"))
	_ = s.PutETag("u", `"b"`, []byte("two"))
	if etag, body, ok := s.ETag("u"); !ok || etag != `"b"` || string(body) != "two" {
		t.Errorf("%q %q %v", etag, body, ok)
	}
}

func TestAnotherSchemaIsMadeAnew(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.PutETag("u", `"a"`, []byte("one"))
	if _, err := s.db.Exec("PRAGMA user_version = 999"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, _, ok := s.ETag("u"); ok {
		t.Error("the file of another schema was kept")
	}
	// the same schema is kept
	_ = s.PutETag("u", `"a"`, []byte("one"))
	s.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, _, ok := s.ETag("u"); !ok {
		t.Error("the file of this schema was made anew")
	}
}
