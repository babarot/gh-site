package agent

import (
	"context"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestEnvHasNoToken(t *testing.T) {
	got := Env([]string{"PATH=/bin", "GH_TOKEN=a", "GITHUB_TOKEN=b", "GH_ENTERPRISE_TOKEN=c", "GITHUB_ENTERPRISE_TOKEN=d", "GH_SITE_TOKEN=e", "HOME=/h", "COPILOT_HOME=/x"}, "COPILOT_HOME=/y")
	if want := []string{"PATH=/bin", "HOME=/h", "COPILOT_HOME=/y"}; !slices.Equal(got, want) {
		t.Errorf("%v", got)
	}
}

// What a CLI starts runs in its group, and stops with it; it gets no
// token.
func TestAProcessGroupStops(t *testing.T) {
	t.Setenv("GH_TOKEN", "secret-token")
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, "sh", "-c", `echo "token=$GH_TOKEN"; sleep 30 & sleep 30`)
	Prepare(cmd)
	var out strings.Builder
	cmd.Stdout = &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	start := time.Now()
	cancel()
	_ = cmd.Wait()
	if time.Since(start) > 4*time.Second {
		t.Errorf("it took %s to stop", time.Since(start))
	}
	if strings.TrimSpace(out.String()) != "token=" {
		t.Errorf("the CLI saw %q", out.String())
	}
}

func TestToolName(t *testing.T) {
	for in, want := range map[string]string{"mcp__gh-site__get_item": "get_item", "gh-site-get_item": "get_item", "gh-site/viewer": "viewer", "Bash": "Bash"} {
		if got := ToolName(in); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
}
