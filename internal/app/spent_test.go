package app

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"testing"
	"time"

	"github.com/babarot/gh-site/internal/sched"
)

func TestSpentLogSaysWhatGhSiteAndOthersSpent(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&buf, nil))
	sc := sched.New(sched.Options{})
	reset := time.Now().Add(time.Hour)
	spend := func(p sched.Priority, cost, remaining int) {
		t.Helper()
		done, err := sc.Wait(context.Background(), sched.Request{API: sched.GraphQL, Priority: p})
		if err != nil {
			t.Fatal(err)
		}
		done(sched.Result{Cost: cost, Limit: 5000, Remaining: remaining, Reset: reset})
	}
	spend(sched.Visible, 1, 4900)
	l := newSpentLog(sc, log)
	l.flush()
	buf.Reset()
	// nothing asked: no line
	l.flush()
	if buf.Len() != 0 {
		t.Fatalf("a line with nothing spent: %s", buf.String())
	}
	// gh-site spends 5 of the 30 points that went
	spend(sched.Background, 3, 4880)
	spend(sched.User, 2, 4870)
	l.flush()
	var line struct {
		Msg     string
		GraphQL struct{ Requests, User, Visible, Background int }
		Remain  int `json:"remaining"`
		Others  *int
	}
	if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
		t.Fatal(err, buf.String())
	}
	if line.Msg != "github points spent" || line.GraphQL.Requests != 2 || line.GraphQL.Background != 3 || line.GraphQL.User != 2 ||
		line.Remain != 4870 || line.Others == nil || *line.Others != 25 {
		t.Errorf("%s", buf.String())
	}
}
