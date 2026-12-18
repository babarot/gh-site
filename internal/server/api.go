package server

// The types in this file are what the API answers with, and nothing else:
// tygo writes them into ui/src/gen for the UI (mise run types).

// Health is what GET /api/health answers, with no session: enough for gh
// site to tell that the program on the port is gh-site, which build it is,
// and which process to stop.
type Health struct {
	// App is always "gh-site".
	App     string `json:"app"`
	Version string `json:"version"`
	// Build tells one build of the binary from another, so gh site can
	// replace a server left running from an older one.
	Build string `json:"build"`
	PID   int    `json:"pid"`
	// Started is when the server started, in RFC 3339.
	Started string `json:"started"`
}

// Session is what GET /api/session answers to a page that has the session
// cookie. A page without it gets 401 and tells the user to open the URL gh
// site prints.
type Session struct {
	Version string `json:"version"`
}

// Error is the body of every error the API answers with.
type Error struct {
	Error string `json:"error"`
	// Unauthorized is true when the page has no session: the cookie is
	// missing or holds an old token.
	Unauthorized bool `json:"unauthorized,omitempty"`
}
