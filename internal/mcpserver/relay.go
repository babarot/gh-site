package mcpserver

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/babarot/gh-site/internal/logging"
)

// Definitions are the tools as a CLI lists them: what the relay offers
// whether or not gh-site's server is running.
func Definitions(ctx context.Context) ([]*mcp.Tool, error) {
	s := &Server{log: logging.Discard()}
	srv := s.server(caller{})
	ct, st := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		return nil, err
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: Name}, nil).Connect(ctx, ct, nil)
	if err != nil {
		return nil, err
	}
	defer cs.Close()
	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		return nil, err
	}
	return res.Tools, nil
}

// bearer sends the token with each request.
type bearer struct {
	token string
	next  http.RoundTripper
}

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return b.next.RoundTrip(r)
}

// Relay serves MCP on in and out, the stdio of a CLI, and sends each call
// of a tool to gh-site's server at endpoint with the token. When the
// server is not running, a call answers so, and the next one tries again.
func Relay(ctx context.Context, in io.ReadCloser, out io.WriteCloser, endpoint, token, version, down string, log *slog.Logger) error {
	tools, err := Definitions(ctx)
	if err != nil {
		return err
	}
	var mu sync.Mutex
	var session *mcp.ClientSession
	connect := func(ctx context.Context) (*mcp.ClientSession, error) {
		mu.Lock()
		defer mu.Unlock()
		if session != nil {
			return session, nil
		}
		t := &mcp.StreamableClientTransport{Endpoint: endpoint, DisableStandaloneSSE: true, MaxRetries: -1,
			HTTPClient: &http.Client{Transport: bearer{token: token, next: http.DefaultTransport}}}
		cs, err := mcp.NewClient(&mcp.Implementation{Name: Name + "-relay", Version: version}, nil).Connect(ctx, t, nil)
		if err != nil {
			return nil, err
		}
		session = cs
		return cs, nil
	}
	forget := func(cs *mcp.ClientSession) {
		mu.Lock()
		if session == cs {
			session = nil
		}
		mu.Unlock()
		_ = cs.Close()
	}
	call := func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var last error
		for range 2 {
			cs, err := connect(ctx)
			if err != nil {
				last = err
				break
			}
			res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: req.Params.Name, Arguments: req.Params.Arguments})
			if err == nil {
				return res, nil
			}
			// the server may have restarted: connect again once
			last = err
			forget(cs)
		}
		log.Info("relay a tool call", "tool", req.Params.Name, logging.KeyErr, last.Error())
		return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: down + " (" + last.Error() + ")"}}}, nil
	}
	srv := mcp.NewServer(&mcp.Implementation{Name: Name, Version: version}, &mcp.ServerOptions{Instructions: instructions})
	for _, t := range tools {
		srv.AddTool(t, call)
	}
	err = srv.Run(ctx, &mcp.IOTransport{Reader: in, Writer: out})
	mu.Lock()
	if session != nil {
		_ = session.Close()
	}
	mu.Unlock()
	if errors.Is(err, context.Canceled) || errors.Is(err, io.EOF) {
		return nil
	}
	return err
}
