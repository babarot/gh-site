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

// Viewer is the GitHub user gh is logged in as: GET /api/viewer.
type Viewer struct {
	Login string `json:"login"`
	Name  string `json:"name"`
}

// APILimit is what is known of one of GitHub's APIs' limits.
type APILimit struct {
	// Known is false until GitHub has told the limit.
	Known     bool `json:"known"`
	Limit     int  `json:"limit"`
	Remaining int  `json:"remaining"`
	// ResetAt is when the points come back, in RFC 3339.
	ResetAt string `json:"resetAt,omitempty"`
	// PausedUntil is set while GitHub has turned requests of this API away:
	// when they may go again, in RFC 3339.
	PausedUntil string `json:"pausedUntil,omitempty"`
	// Held says why reading ahead and refreshing are held, when they are.
	Held string `json:"held,omitempty"`
}

// RateLimit is GitHub's limits as gh-site knows them: GET /api/ratelimit,
// and the ratelimit event.
type RateLimit struct {
	GraphQL APILimit `json:"graphql"`
	REST    APILimit `json:"rest"`
	// Spent is the points gh-site spent in the background in the last
	// hour, and Budget how many it may.
	Spent  int `json:"spent"`
	Budget int `json:"budget"`
}

// Event is one message of GET /api/events. Type says what changed:
// "connected" first, then "viewer" or "ratelimit", which carries RateLimit.
type Event struct {
	Type      string     `json:"type"`
	RateLimit *RateLimit `json:"rateLimit,omitempty"`
}
