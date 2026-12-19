package server

import (
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/babarot/gh-site/internal/bulk"
	"github.com/babarot/gh-site/internal/conversation"
	"github.com/babarot/gh-site/internal/mcpserver"
	"github.com/babarot/gh-site/internal/sched"
)

// keepAlive is how often an idle event stream gets a comment, so a proxy
// between does not close it.
const keepAlive = 15 * time.Second

// rateLimitEvery is the least time between two ratelimit events: the limits
// change with every request, which can be many a second.
const rateLimitEvery = 500 * time.Millisecond

// hub sends events to every open page, and keeps when the last one closed.
type hub struct {
	mu      sync.Mutex
	clients map[chan []byte]struct{}
	// empty is when the last page closed, or when the server started.
	empty time.Time

	// latest is the ratelimit event waiting for rateLimitEvery to pass.
	latest  *RateLimit
	pending bool
}

func (s *Server) events() *hub {
	s.hubOnce.Do(func() {
		s.hubv = &hub{clients: map[chan []byte]struct{}{}, empty: s.Started}
	})
	return s.hubv
}

func (h *hub) add() chan []byte {
	ch := make(chan []byte, 64)
	h.mu.Lock()
	h.clients[ch] = struct{}{}
	h.mu.Unlock()
	return ch
}

func (h *hub) remove(ch chan []byte) {
	h.mu.Lock()
	if _, ok := h.clients[ch]; ok {
		delete(h.clients, ch)
		close(ch)
	}
	if len(h.clients) == 0 {
		h.empty = time.Now()
	}
	h.mu.Unlock()
}

// send sends e to every page. A page whose buffer is full is dropped rather
// than holding the others up; it connects again and reads anew.
func (h *hub) send(e Event) {
	b, err := json.Marshal(e)
	if err != nil {
		return
	}
	frame := []byte("data: " + string(b) + "\n\n")
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.clients {
		select {
		case ch <- frame:
		default:
			delete(h.clients, ch)
			close(ch)
			if len(h.clients) == 0 {
				h.empty = time.Now()
			}
		}
	}
}

// Publish tells the open pages that something of the kind changed; key
// says which, for a list its query.
func (s *Server) Publish(kind, key string) {
	e := Event{Type: kind}
	switch kind {
	case "list":
		e.List = key
	case "issue", "threads":
		e.Issue = key
	case bulk.Changed:
		e.Job = key
	case mcpserver.ChangedProposals:
		e.Conversation = key
	case conversation.Changed:
		e.Conversation = key
	case conversation.ChangedTrust:
		e.Repo = key
	}
	s.events().send(e)
}

// PublishRateLimit tells the open pages GitHub's limits, at most once every
// rateLimitEvery: the last status wins.
func (s *Server) PublishRateLimit(st sched.Status) {
	h := s.events()
	rl := rateLimit(st)
	h.mu.Lock()
	h.latest = &rl
	if h.pending {
		h.mu.Unlock()
		return
	}
	h.pending = true
	h.mu.Unlock()
	time.AfterFunc(rateLimitEvery, func() {
		h.mu.Lock()
		rl := h.latest
		h.pending = false
		h.mu.Unlock()
		h.send(Event{Type: "ratelimit", RateLimit: rl})
	})
}

// Idle says since when no page has been open; ok is false while one is.
func (s *Server) Idle() (since time.Time, ok bool) {
	h := s.events()
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.empty, len(h.clients) == 0
}

// stream is GET /api/events: the events, as server-sent events, for as
// long as the page is open.
func (s *Server) stream(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	hub := s.events()
	ch := hub.add()
	defer hub.remove(ch)
	hello, _ := json.Marshal(Event{Type: "connected"})
	if _, err := io.WriteString(w, "data: "+string(hello)+"\n\n"); err != nil {
		return
	}
	if rc.Flush() != nil {
		return
	}
	ping := time.NewTicker(keepAlive)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case frame, ok := <-ch:
			if !ok {
				return
			}
			if _, err := w.Write(frame); err != nil {
				return
			}
		case <-ping.C:
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
				return
			}
		}
		if rc.Flush() != nil {
			return
		}
	}
}

func rateLimit(st sched.Status) RateLimit {
	api := func(a sched.APIStatus) APILimit {
		out := APILimit{Known: a.Known, Limit: a.Limit, Remaining: a.Remaining, Held: a.Held}
		if !a.Reset.IsZero() {
			out.ResetAt = a.Reset.Format(time.RFC3339)
		}
		if !a.PausedUntil.IsZero() {
			out.PausedUntil = a.PausedUntil.Format(time.RFC3339)
		}
		return out
	}
	return RateLimit{GraphQL: api(st.GraphQL), REST: api(st.REST), Spent: st.Spent, Budget: st.Budget}
}
