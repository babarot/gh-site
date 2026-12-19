package store

import (
	"testing"
	"time"

	"github.com/babarot/gh-site/internal/model"
)

func TestIssues(t *testing.T) {
	s := openTemp(t)
	at := time.Unix(1_800_000_000, 0)
	is := model.Issue{Item: model.Item{ID: "I_1", Repo: "octo-org/tool", Number: 12, Title: "Crash", UpdatedAt: at}, BodyHTML: "<p>x</p>",
		Timeline: model.Timeline{Total: 1, Events: []model.Event{{ID: "IC_1", Kind: "IssueComment", Actor: "hubot", At: at}}}}
	if _, _, ok, _ := s.Issue("octo-org/tool#12"); ok {
		t.Fatal("kept before it was put")
	}
	if changed, err := s.PutIssue(is, at); err != nil || !changed {
		t.Fatalf("first: %v %v", changed, err)
	}
	if changed, _ := s.PutIssue(is, at.Add(time.Minute)); changed {
		t.Error("the same issue changed")
	}
	got, when, ok, err := s.Issue("OCTO-ORG/tool#12")
	if err != nil || !ok || !when.Equal(at.Add(time.Minute)) || got.Timeline.Events[0].Actor != "hubot" || got.BodyHTML != "<p>x</p>" {
		t.Errorf("issue %+v %v %v %v", got, when, ok, err)
	}
	is.Title = "Crash on start"
	if changed, _ := s.PutIssue(is, at); !changed {
		t.Error("a new title is no change")
	}
}
