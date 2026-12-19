package conversation

import (
	"slices"
	"sync"

	"github.com/babarot/gh-site/internal/agent"
)

// Delta is a change of a running turn, for a page watching it.
type Delta struct {
	// Type is turn (the whole turn, Turn), text (Text added to the text
	// part Index), part (the part Index is Part, new or changed) or
	// notes (the turn's Notes).
	Type  string   `json:"type"`
	Turn  *Turn    `json:"turn,omitempty"`
	Index int      `json:"index"`
	Text  string   `json:"text,omitempty"`
	Part  *Part    `json:"part,omitempty"`
	Notes []string `json:"notes,omitempty"`
}

// live is a turn running, and the pages watching it.
type live struct {
	mu     sync.Mutex
	turn   Turn
	cancel func()
	subs   map[chan Delta]struct{}
	closed bool
	// done is closed once the turn has ended and been kept.
	done chan struct{}
	// saving is held from taking the turn to keeping it, so that an older
	// copy is never kept after a newer one; kept is set once the ended
	// turn is kept, after which it is not kept from here again.
	saving sync.Mutex
	kept   bool
}

func (l *live) snapshot() Turn {
	l.mu.Lock()
	defer l.mu.Unlock()
	return clone(l.turn)
}

func clone(t Turn) Turn {
	t.Parts = slices.Clone(t.Parts)
	t.Notes = slices.Clone(t.Notes)
	t.Context = slices.Clone(t.Context)
	return t
}

// update changes the turn with f and sends the deltas it returns.
func (l *live) update(f func(*Turn) []Delta) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, d := range f(&l.turn) {
		l.sendLocked(d)
	}
}

// sendLocked sends d to every page watching; one too slow to take it is
// let go, and reads the turn anew when it comes back.
func (l *live) sendLocked(d Delta) {
	for ch := range l.subs {
		select {
		case ch <- d:
		default:
			delete(l.subs, ch)
			close(ch)
		}
	}
}

// apply adds what the CLI said to the turn. It says whether the turn is
// worth keeping now: after a tool, not after every bit of text.
func (l *live) apply(e agent.Event) (keep bool) {
	l.update(func(t *Turn) []Delta {
		switch e.Kind {
		case agent.Text:
			n := len(t.Parts)
			if n > 0 && t.Parts[n-1].Kind == "text" {
				t.Parts[n-1].Text += e.Text
				return []Delta{{Type: "text", Index: n - 1, Text: e.Text}}
			}
			t.Parts = append(t.Parts, Part{Kind: "text", Text: e.Text})
			p := t.Parts[n]
			return []Delta{{Type: "part", Index: n, Part: &p}}
		case agent.ToolUse:
			t.Parts = append(t.Parts, Part{Kind: "tool", ToolID: e.Tool.ID, Tool: e.Tool.Name, Input: e.Tool.Input})
			p := t.Parts[len(t.Parts)-1]
			keep = true
			return []Delta{{Type: "part", Index: len(t.Parts) - 1, Part: &p}}
		case agent.ToolResult:
			for i := len(t.Parts) - 1; i >= 0; i-- {
				if t.Parts[i].Kind == "tool" && t.Parts[i].ToolID == e.Tool.ID {
					r := e.Tool.Result
					if len(r) > maxResult {
						r = r[:maxResult]
					}
					t.Parts[i].Result, t.Parts[i].Done, t.Parts[i].IsError = r, true, e.Tool.IsError
					p := t.Parts[i]
					keep = true
					return []Delta{{Type: "part", Index: i, Part: &p}}
				}
			}
		}
		return nil
	})
	return keep
}

// finish ends the turn with f, and sends it whole.
func (l *live) finish(f func(*Turn)) {
	l.update(func(t *Turn) []Delta {
		f(t)
		c := clone(*t)
		return []Delta{{Type: "turn", Turn: &c}}
	})
}

// watch is a channel of the turn's deltas, after the turn as it is now.
// It is closed when the turn ends.
func (l *live) watch() (Turn, chan Delta) {
	l.mu.Lock()
	defer l.mu.Unlock()
	ch := make(chan Delta, 256)
	if l.closed {
		close(ch)
	} else {
		l.subs[ch] = struct{}{}
	}
	return clone(l.turn), ch
}

func (l *live) unwatch(ch chan Delta) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.subs[ch]; ok {
		delete(l.subs, ch)
		close(ch)
	}
}

func (l *live) close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	for ch := range l.subs {
		close(ch)
	}
	l.subs = map[chan Delta]struct{}{}
}

// Watch is the conversation's running turn as it is now, and its changes
// until it ends; ok is false when no turn runs. Call stop when done.
func (m *Manager) Watch(id string) (t Turn, ch <-chan Delta, stop func(), ok bool) {
	m.mu.Lock()
	l := m.live[id]
	m.mu.Unlock()
	if l == nil {
		return Turn{}, nil, func() {}, false
	}
	t, c := l.watch()
	return t, c, func() { l.unwatch(c) }, true
}
