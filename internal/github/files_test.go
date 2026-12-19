package github

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"sync"
	"testing"

	"github.com/babarot/gh-site/internal/sched"
)

func TestFile(t *testing.T) {
	var mu sync.Mutex
	auth := map[string]string{}
	g := newGitHub(t, func(_ int, w http.ResponseWriter, r *http.Request, _ string) {
		mu.Lock()
		auth[r.Host+r.URL.Path] = r.Header.Get("Authorization")
		mu.Unlock()
		switch r.Host + r.URL.Path {
		case "github.com/user-attachments/assets/abc":
			http.Redirect(w, r, "https://private-user-images.githubusercontent.com/1/2-abc.png?jwt=x", http.StatusFound)
		case "private-user-images.githubusercontent.com/1/2-abc.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = io.WriteString(w, "\x89PNG")
		case "github.com/user-attachments/assets/old":
			http.Redirect(w, r, "https://github-production-user-asset-6210df.s3.amazonaws.com/1/2-old.png?X-Amz-Signature=x", http.StatusFound)
		case "github-production-user-asset-6210df.s3.amazonaws.com/1/2-old.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = io.WriteString(w, "\x89PNG")
		case "github.com/user-attachments/assets/away":
			http.Redirect(w, r, "https://example.com/x.png", http.StatusFound)
		case "camo.githubusercontent.com/page":
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, "<script></script>")
		}
	})
	s := sched.New(sched.Options{})
	c := newClient(t, g, s, nil, nil)
	f, err := c.File(context.Background(), "https://github.com/user-attachments/assets/abc")
	if err != nil || f.Type != "image/png" || string(f.Body) != "\x89PNG" {
		t.Fatalf("file %+v %v", f, err)
	}
	// the token went to github.com, and not past the redirect
	if auth["github.com/user-attachments/assets/abc"] != "token test-token" || auth["private-user-images.githubusercontent.com/1/2-abc.png"] != "" {
		t.Errorf("authorization %v", auth)
	}
	// an older attachment is kept on S3, where GitHub sends it on
	if f, err := c.File(context.Background(), "https://github.com/user-attachments/assets/old"); err != nil || f.Type != "image/png" {
		t.Errorf("old attachment %+v %v", f, err)
	}
	if auth["github-production-user-asset-6210df.s3.amazonaws.com/1/2-old.png"] != "" {
		t.Error("the token went to S3")
	}
	for _, u := range []string{
		"https://github-production-user-asset-6210df.s3.amazonaws.com/1/2-old.png",
		"https://example.com/x.png",
		"http://github.com/user-attachments/assets/abc",
		"https://user:pw@github.com/x",
		"https://github.com:8443/x",
		"https://github.com/user-attachments/assets/away",
		"https://camo.githubusercontent.com/page",
	} {
		if _, err := c.File(context.Background(), u); !errors.Is(err, ErrNotAllowed) {
			t.Errorf("%s: %v", u, err)
		}
	}
	if _, ok := auth["example.com/x.png"]; ok {
		t.Error("followed a redirect off GitHub")
	}
	if st := s.Status(); st.Running != 0 || st.GraphQL.Known || st.REST.Known {
		t.Errorf("status %+v", st)
	}
}

func TestFileHostsOfAnEnterpriseServer(t *testing.T) {
	c := &Client{host: "ghe.example.com"}
	for u, want := range map[string]bool{
		"https://ghe.example.com/storage/user/1/files/a.png": true,
		"https://camo.githubusercontent.com/x":               false,
	} {
		p, _ := url.Parse(u)
		if c.AllowedFile(p) != want {
			t.Errorf("%s: %v", u, !want)
		}
	}
}
