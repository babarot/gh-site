package conversation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/babarot/gh-site/internal/agent"
	"github.com/babarot/gh-site/internal/logging"
	"github.com/babarot/gh-site/internal/state"
)

// ErrLevel is returned for a level a conversation cannot have.
var ErrLevel = errors.New("not at this level")

// allowed says whether a conversation with a about repo can run at level,
// and at a level past Restricted, where the repository's clone is.
func (m *Manager) allowed(a agent.Agent, repo, level string) (clone string, err error) {
	switch {
	case !slices.Contains(agent.Levels, level):
		return "", fmt.Errorf("%w: no such level %q", ErrLevel, level)
	case !slices.Contains(a.Levels(), level):
		return "", fmt.Errorf("%w: %s runs only %v", ErrLevel, a.Name(), a.Levels())
	case level == agent.Restricted:
		return "", nil
	case repo == "":
		return "", fmt.Errorf("%w: a conversation about everything is restricted", ErrLevel)
	}
	t, err := m.o.Store.TrustOf(repo)
	if err != nil {
		return "", err
	}
	if t.Level == "" || agent.Wider(level, t.Level) {
		return "", fmt.Errorf("%w: %s is not trusted with %s", ErrLevel, repo, level)
	}
	dir := m.o.Work.Clone(repo)
	if dir == "" {
		return "", fmt.Errorf("%w: there is no clone of %s", ErrLevel, repo)
	}
	// the CLI's rules name the clone by the path it resolves to
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return "", err
	}
	return dir, nil
}

// Levels is what repo is trusted with (empty, when it is not) and
// whether it has a clone: the levels past Restricted a conversation about
// it can have.
func (m *Manager) Levels(repo string) (trusted string, clone bool, err error) {
	t, err := m.o.Store.TrustOf(repo)
	if err != nil {
		return "", false, err
	}
	return t.Level, m.o.Work.Clone(repo) != "", nil
}

// Trusted are the repositories the user trusts.
func (m *Manager) Trusted() ([]state.Trust, error) { return m.o.Store.Trusted() }

// Trust trusts repo up to level; Restricted, or empty, stops trusting it.
// Only the user does it, on the page.
func (m *Manager) Trust(repo, level string) error {
	var err error
	switch {
	case level == "" || level == agent.Restricted:
		err = m.o.Store.DeleteTrust(repo)
	case slices.Contains(agent.Levels, level):
		err = m.o.Store.PutTrust(state.Trust{Repo: repo, Level: level, Created: time.Now()})
	default:
		return fmt.Errorf("%w: no such level %q", ErrLevel, level)
	}
	if err == nil {
		m.o.Log.Info("repository trust changed", logging.KeyRepo, repo, logging.KeyLevel, level)
		m.o.Pub.Publish(ChangedTrust, repo)
	}
	return err
}

// ChangedTrust is the event of what a repository is trusted with changing.
const ChangedTrust = "trust"

// ask is a tool use waiting for the user's answer.
type ask struct {
	conversation string
	answer       chan bool
}

// The states of an approval part.
const (
	Asking   = "asking"
	Allowed  = "allowed"
	Denied   = "denied"
	TimedOut = "timedOut"
)

// ErrNoAsk is returned by Answer for a tool use not waiting for an
// answer: answered, timed out, or never asked.
var ErrNoAsk = errors.New("no such tool use waiting")

// Approve asks the user of the conversation id whether the CLI may use
// tool with input, shown as it is, and waits for the answer: no answer in
// time, or the turn ending, is a no. Only a conversation at Terminal,
// with a turn running, is asked.
func (m *Manager) Approve(ctx context.Context, id, tool string, input map[string]any) (bool, string, error) {
	c, err := m.o.Store.GetConversation(id)
	if err != nil {
		return false, "", err
	}
	m.mu.Lock()
	l := m.live[id]
	m.mu.Unlock()
	if c.Level != agent.Terminal || l == nil {
		return false, "This conversation does not ask the user about tools.", nil
	}
	in, err := json.Marshal(input)
	if err != nil {
		return false, "", err
	}
	a := &ask{conversation: id, answer: make(chan bool, 1)}
	key := newID()
	m.mu.Lock()
	m.asks[key] = a
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.asks, key)
		m.mu.Unlock()
	}()
	index := -1
	l.update(func(t *Turn) []Delta {
		t.Parts = append(t.Parts, Part{Kind: "approval", ToolID: key, Tool: tool, Input: in, Approval: Asking})
		index = len(t.Parts) - 1
		p := t.Parts[index]
		return []Delta{{Type: "part", Index: index, Part: &p}}
	})
	m.persist(id, l, false)
	m.o.Pub.Publish(Changed, id)
	log := m.o.Log.With(logging.KeyConversation, id, logging.KeyTool, tool)
	log.Info("tool use asked")

	outcome, why := TimedOut, fmt.Sprintf("The user did not answer within %s.", m.o.Ask)
	timer := time.NewTimer(m.o.Ask)
	defer timer.Stop()
	select {
	case ok := <-a.answer:
		if ok {
			outcome, why = Allowed, ""
		} else {
			outcome, why = Denied, "The user denied it."
		}
	case <-timer.C:
	case <-ctx.Done():
		why = "The turn ended."
	case <-l.done:
		why = "The turn ended."
	}
	l.update(func(t *Turn) []Delta {
		if index < len(t.Parts) && t.Parts[index].ToolID == key {
			t.Parts[index].Approval = outcome
			p := t.Parts[index]
			return []Delta{{Type: "part", Index: index, Part: &p}}
		}
		return nil
	})
	m.persist(id, l, false)
	log.Info("tool use answered", "outcome", outcome)
	return outcome == Allowed, why, nil
}

// Answer is the user's answer to the tool use key of the conversation id.
func (m *Manager) Answer(id, key string, allow bool) error {
	m.mu.Lock()
	a := m.asks[key]
	m.mu.Unlock()
	if a == nil || a.conversation != id {
		return ErrNoAsk
	}
	select {
	case a.answer <- allow:
		return nil
	default:
		return ErrNoAsk
	}
}
