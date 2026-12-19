package mcpserver

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/babarot/gh-site/internal/logging"
)

// relay runs the relay to endpoint, and connects a client to its stdio.
func relay(t *testing.T, endpoint, token string) *mcp.ClientSession {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- Relay(ctx, inR, outW, endpoint, token, "1.2.3", "gh-site is not running", logging.Discard())
	}()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "cli"}, nil).Connect(ctx, &mcp.IOTransport{Reader: outR, Writer: inW}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cs.Close()
		cancel()
		if err := <-done; err != nil {
			t.Errorf("relay: %v", err)
		}
	})
	return cs
}

func TestRelaySendsCallsOnWithTheToken(t *testing.T) {
	s, srv, _ := newTest(t)
	conv, _ := s.Open("c1")
	cs := relay(t, srv.URL, conv)
	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil || len(tools.Tools) != 8 {
		t.Fatalf("tools %v, %v", tools, err)
	}
	call(t, cs, "propose_actions", map[string]any{"op": "close", "items": []map[string]any{{"repo": "octo-org/tool", "number": 1}}}, nil)
	if got := s.Proposals("c1"); len(got) != 1 {
		t.Errorf("proposals %+v", got)
	}
}

func TestRelayWithNoServerSaysSo(t *testing.T) {
	cs := relay(t, "http://127.0.0.1:1/mcp", "outside-token")
	// the tools are listed all the same, from the relay's own copy
	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil || len(tools.Tools) != 8 {
		t.Fatalf("tools %v, %v", tools, err)
	}
	if res := call(t, cs, "viewer", nil, nil); !strings.HasPrefix(errText(res), "gh-site is not running") {
		t.Errorf("answered %+v", res)
	}
}
