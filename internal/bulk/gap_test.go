package bulk_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/babarot/gh-site/internal/bulk"
	"github.com/babarot/gh-site/internal/github"
	"github.com/babarot/gh-site/internal/inbox"
	"github.com/babarot/gh-site/internal/logging"
	"github.com/babarot/gh-site/internal/sched"
	"github.com/babarot/gh-site/internal/store"
	"github.com/babarot/gh-site/internal/syncer"
)

// made is when a made-up GitHub began and ended answering one write.
type made struct {
	what       string
	start, end time.Time
}

// toServer sends what the client addresses to GitHub to the test server.
type toServer struct{ url *url.URL }

func (t toServer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Host = r.URL.Host
	r.URL.Scheme, r.URL.Host = t.url.Scheme, t.url.Host
	return http.DefaultTransport.RoundTrip(r)
}

type nopPub struct{}

func (nopPub) Publish(string, string) {}

// Two jobs side by side, of issues in two repositories and of notification
// threads, through the real client and scheduler: their writes go one at
// a time, each at least the scheduler's gap of a second after the last.
func TestWritesGoOneAtATimeASecondApart(t *testing.T) {
	if testing.Short() {
		t.Skip("takes seconds")
	}
	var mu sync.Mutex
	var writes []made
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("X-RateLimit-Limit", "5000")
		w.Header().Set("X-RateLimit-Remaining", "4000")
		w.Header().Set("X-RateLimit-Reset", "1893456000")
		w.Header().Set("Content-Type", "application/json")
		what := r.Method + " " + r.URL.Path
		write := r.Method != http.MethodGet && r.URL.Path != "/graphql" || strings.Contains(string(b), "mutation")
		switch {
		case r.URL.Path == "/graphql" && strings.Contains(string(b), "addComment"):
			what = "comment"
			_, _ = io.WriteString(w, `{"data":{"m0":{"subject":{"id":"I_1","number":1,"title":"x","state":"OPEN","repository":{"nameWithOwner":"octo-org/tool"}}},"rateLimit":{"cost":1,"remaining":4000,"limit":5000,"resetAt":"2030-01-01T00:00:00Z"}}}`)
		case r.URL.Path == "/graphql":
			_, _ = io.WriteString(w, `{"data":{"rateLimit":{"cost":1,"remaining":4000,"limit":5000,"resetAt":"2030-01-01T00:00:00Z"}}}`)
		default:
			w.WriteHeader(http.StatusResetContent)
		}
		if write {
			mu.Lock()
			writes = append(writes, made{what: what, start: start, end: time.Now()})
			mu.Unlock()
		}
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	log := logging.Discard()
	sc := sched.New(sched.Options{})
	cache, err := store.Open(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer cache.Close()
	gh, err := github.New(github.Options{Host: "github.com", Sched: sc, Cache: cache, Log: log, Transport: toServer{u},
		ReadToken: func() string { return "test-token" }})
	if err != nil {
		t.Fatal(err)
	}
	sy := syncer.New(ctx, gh, cache, nopPub{}, sc, log)
	in := inbox.New(gh, cache, nopPub{}, log)
	r := bulk.New(ctx, sy, in, nopPub{}, log)

	comments, err := r.Start(bulk.OpComment, []bulk.Item{
		{Repo: "octo-org/tool", Number: 1, ID: "I_1"},
		{Repo: "octocat/hello", Number: 2, ID: "I_2"},
	}, bulk.Args{Body: "Thanks"})
	if err != nil {
		t.Fatal(err)
	}
	threads, err := r.Start(bulk.OpRead, []bulk.Item{{Thread: "1"}, {Thread: "2"}}, bulk.Args{})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{comments.ID, threads.ID} {
		deadline := time.Now().Add(20 * time.Second)
		for {
			j, err := r.Job(id)
			if err != nil {
				t.Fatal(err)
			}
			if j.State != bulk.Running {
				for _, it := range j.Items {
					if it.State != bulk.Done {
						t.Errorf("job %s: %+v", j.Op, it)
					}
				}
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("the jobs did not end")
			}
			time.Sleep(10 * time.Millisecond)
		}
	}

	mu.Lock()
	defer mu.Unlock()
	slices.SortFunc(writes, func(a, b made) int { return a.start.Compare(b.start) })
	if len(writes) != 4 {
		t.Fatalf("%d writes, want 4: %+v", len(writes), writes)
	}
	for i := 1; i < len(writes); i++ {
		if gap := writes[i].start.Sub(writes[i-1].end); gap < time.Second {
			t.Errorf("%s began %v after %s ended, want at least a second", writes[i].what, gap, writes[i-1].what)
		}
	}
}
