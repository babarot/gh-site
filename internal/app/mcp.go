package app

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/babarot/gh-site/internal/mcpserver"
	"github.com/babarot/gh-site/internal/version"
)

// mcpCommand relays MCP on stdio to the running server's /mcp, for an AI's
// CLI to register as an MCP server.
func mcpCommand(o *options, stderr io.Writer) *cobra.Command {
	var tokenFile string
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Serve gh-site's MCP tools on stdio, for an AI's CLI to use",
		Long: `gh site mcp serves gh-site's MCP tools on stdio and sends each call to the
running gh-site, which reads GitHub as its pages do. Register it in an AI's
CLI, for example: claude mcp add gh-site -- gh site mcp

No tool changes GitHub. A change the AI proposes shows in gh-site's
Proposals, for you to review and run.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path := tokenFile
			if path == "" {
				path = mcpTokenPath()
			}
			var token string
			var err error
			if tokenFile == "" {
				// made here when gh-site has not run yet, and read by it
				token, err = tokenAt(path)
			} else {
				var b []byte
				b, err = os.ReadFile(path)
				token = strings.TrimSpace(string(b))
			}
			if err != nil {
				return failed(stderr, fmt.Errorf("read the token: %w", err))
			}
			log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
			down := fmt.Sprintf("gh-site is not running on port %d: start it with gh site --no-open, then try again", o.port)
			endpoint := fmt.Sprintf("http://127.0.0.1:%d/mcp", o.port)
			if err := mcpserver.Relay(cmd.Context(), os.Stdin, os.Stdout, endpoint, token, version.String(), down, log); err != nil {
				return failed(stderr, err)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&tokenFile, "token-file", "", "the file of the token to send; gh-site's own for an AI outside it when not given")
	return cmd
}
