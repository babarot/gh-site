// Package app puts gh-site together: its commands and flags, the log, the
// token, and running the server in the background or in the foreground.
package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/babarot/gh-site/internal/bulk"
	"github.com/babarot/gh-site/internal/config"
	"github.com/babarot/gh-site/internal/github"
	"github.com/babarot/gh-site/internal/inbox"
	"github.com/babarot/gh-site/internal/logging"
	"github.com/babarot/gh-site/internal/mcpserver"
	"github.com/babarot/gh-site/internal/sched"
	"github.com/babarot/gh-site/internal/server"
	"github.com/babarot/gh-site/internal/state"
	"github.com/babarot/gh-site/internal/store"
	"github.com/babarot/gh-site/internal/syncer"
	"github.com/babarot/gh-site/internal/version"
	"github.com/babarot/gh-site/internal/webui"
)

// DefaultPort is the port gh-site listens on unless --port says otherwise.
// It is fixed, so a bookmark and the URL rex open forwards stay the same.
const DefaultPort = config.DefaultPort

// exitCode ends gh site with the code, after the command has said why.
type exitCode int

func (c exitCode) Error() string { return fmt.Sprintf("exit %d", int(c)) }

// Run runs gh site with the arguments and returns the exit code: 0 when it
// did what was asked, 1 when it failed, and 2 when it was called wrongly.
func Run(args []string, stdout, stderr io.Writer) int {
	root := newRootCommand(stdout, stderr)
	root.SetArgs(args)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cmd, err := root.ExecuteContextC(ctx)
	if err == nil {
		return 0
	}
	if code, ok := errors.AsType[exitCode](err); ok {
		return int(code)
	}
	fmt.Fprintf(stderr, "gh-site: %v\n", err)
	fmt.Fprint(stderr, cmd.UsageString())
	return 2
}

// failed says why the command failed and ends it with 1.
func failed(stderr io.Writer, err error) error {
	fmt.Fprintf(stderr, "gh-site: %v\n", err)
	return exitCode(1)
}

type options struct {
	port       int
	noOpen     bool
	foreground bool
	resetToken bool

	// cfg is the config file read before the command runs, and cfgErr why
	// it could not be. stop and status go on without it.
	cfg    config.Config
	cfgErr error
}

// loadConfig reads the config file; its port is used unless --port is given.
func (o *options) loadConfig(cmd *cobra.Command) {
	o.cfg, o.cfgErr = config.Load(config.Path())
	if o.cfgErr == nil && !cmd.Flags().Changed("port") {
		o.port = o.cfg.Port
	}
}

func newRootCommand(stdout, stderr io.Writer) *cobra.Command {
	var o options
	root := &cobra.Command{
		Use:         "gh-site",
		Short:       "A web UI for GitHub issues and pull requests, served on this machine",
		Annotations: map[string]string{cobra.CommandDisplayNameAnnotation: "gh site"},
		Long: `gh site starts gh-site's server in the background, unless it runs, and
opens its page in the browser. Run it again to open the page again.`,
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) > 0 {
				return fmt.Errorf("unknown command %q", args[0])
			}
			return nil
		},
		Version:          version.String(),
		SilenceUsage:     true,
		SilenceErrors:    true,
		PersistentPreRun: func(cmd *cobra.Command, _ []string) { o.loadConfig(cmd) },
		RunE: func(cmd *cobra.Command, _ []string) error {
			if o.cfgErr != nil {
				return failed(stderr, o.cfgErr)
			}
			if o.resetToken {
				if err := resetToken(cmd.Context(), o.port, stdout); err != nil {
					return failed(stderr, err)
				}
			}
			if o.foreground {
				return foreground(cmd.Context(), o, stdout, stderr)
			}
			return background(cmd.Context(), o, stdout, stderr)
		},
	}
	root.SetOut(stdout)
	root.SetErr(stderr)
	root.SetVersionTemplate("{{.Version}}\n")
	root.PersistentFlags().IntVar(&o.port, "port", DefaultPort, "port to listen on, on loopback only")
	root.Flags().BoolVar(&o.noOpen, "no-open", false, "print the URL instead of opening it")
	root.Flags().BoolVar(&o.foreground, "foreground", false, "run the server in this terminal until Ctrl-C")
	root.Flags().BoolVar(&o.resetToken, "reset-token", false, "make a new token, so the URLs given before stop working")
	root.AddCommand(stopCommand(&o, stdout, stderr), statusCommand(&o, stdout, stderr), serveCommand(&o, stderr), mcpCommand(&o, stderr))
	return root
}

func stopCommand(o *options, stdout, stderr io.Writer) *cobra.Command {
	return &cobra.Command{
		Use:   "stop",
		Short: "Stop the server running in the background",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			h, ok := probe(o.port)
			if !ok {
				fmt.Fprintln(stdout, "gh-site is not running")
				return nil
			}
			if err := stopServer(o.port, h); err != nil {
				return failed(stderr, err)
			}
			fmt.Fprintln(stdout, "stopped gh-site")
			return nil
		},
	}
}

func statusCommand(o *options, stdout, _ io.Writer) *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Say whether the server runs; exits with 1 when it does not",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			h, ok := probe(o.port)
			if !ok {
				fmt.Fprintln(stdout, "gh-site is not running")
				return exitCode(1)
			}
			fmt.Fprintf(stdout, "gh-site %s is running at %s (%s)\n", h.Version, baseURL(o.port), describe(h))
			return nil
		},
	}
}

// serveCommand is what the background process runs: the server, logging to
// the file only.
func serveCommand(o *options, stderr io.Writer) *cobra.Command {
	return &cobra.Command{
		Use:    "serve",
		Short:  "Run the server in the foreground, logging to the file only",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if o.cfgErr != nil {
				return failed(stderr, o.cfgErr)
			}
			if err := serve(cmd.Context(), o.port, o.cfg, nil, nil, idleStop); err != nil {
				return failed(stderr, err)
			}
			return nil
		},
	}
}

// foreground runs the server in this process until Ctrl-C, logging to the
// terminal too. When gh-site already runs on the port, it opens that one.
func foreground(ctx context.Context, o options, stdout, stderr io.Writer) error {
	if h, ok := probe(o.port); ok {
		return openRunning(ctx, o, h, stdout, stderr)
	}
	ready := func(token string) {
		u := pageURL(o.port, token)
		if o.noOpen {
			fmt.Fprintf(stdout, "gh-site is running at %s\n", u)
			return
		}
		if err := openURL(ctx, u, stdout, stderr); err != nil {
			fmt.Fprintf(stderr, "gh-site: open %s: %v\n", baseURL(o.port), err)
		}
	}
	if err := serve(ctx, o.port, o.cfg, stderr, ready, 0); err != nil {
		return failed(stderr, err)
	}
	return nil
}

// serve runs the server until ctx is done. The log goes to the file, and to
// also when it is not nil. ready is called with the token once it listens.
// With idle, the server stops itself after that long with no page open.
func serve(ctx context.Context, port int, cfg config.Config, also io.Writer, ready func(token string), idle time.Duration) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	level := slog.LevelInfo
	if s := os.Getenv("GH_SITE_LOG_LEVEL"); s != "" {
		l, err := logging.ParseLevel(s)
		if err != nil {
			return err
		}
		level = l
	}
	log, closeLog, err := logging.Open(logging.Options{Level: level, Also: also})
	if err != nil {
		return fmt.Errorf("open the log file: %w", err)
	}
	defer closeLog.Close()
	log = log.With(logging.KeyRun, logging.NewID(), logging.KeyPort, port)

	ls, err := server.Listen(port)
	if errors.Is(err, server.ErrPortInUse) {
		return portTaken(port)
	}
	if err != nil {
		return err
	}
	token, err := sessionToken()
	if err != nil {
		for _, l := range ls {
			l.Close()
		}
		return err
	}
	mcpToken, err := tokenAt(mcpTokenPath())
	if err != nil {
		for _, l := range ls {
			l.Close()
		}
		return err
	}
	pidFile := pidPath(port)
	if err := writePID(pidFile); err != nil {
		for _, l := range ls {
			l.Close()
		}
		return err
	}
	defer removePID(pidFile)

	cachePath := filepath.Join(cacheDir(), "cache.db")
	cache, err := store.Open(cachePath)
	if err != nil {
		for _, l := range ls {
			l.Close()
		}
		return fmt.Errorf("open %s: %w", cachePath, err)
	}
	defer cache.Close()

	// Kept only here, so never made anew: a newer gh-site's file is left
	// alone
	statePath := filepath.Join(logging.StateDir(), "state.db")
	local, err := state.Open(statePath)
	if err != nil {
		for _, l := range ls {
			l.Close()
		}
		return err
	}
	defer local.Close()

	sc := sched.New(sched.Options{})
	gh, err := github.New(github.Options{Sched: sc, Cache: cache, Log: log})
	if err != nil {
		for _, l := range ls {
			l.Close()
		}
		return err
	}
	s := &server.Server{
		Port: port, Token: token, UI: webui.FS(),
		Version: version.String(), Build: buildID(), Started: time.Now(),
		DevOrigin: os.Getenv("GH_SITE_DEV_ORIGIN"),
		Log:       log,
		Local:     local, HomeItems: cfg.HomeItems, GitHubHost: gh.Host(),
	}
	s.About = about(cfg, filepath.Dir(cachePath))
	sy := syncer.New(ctx, gh, cache, s, sc, log)
	in := inbox.New(gh, cache, s, log)
	s.Inbox, s.ReadOnOpen = in, cfg.ReadOnOpen
	go in.Run(ctx)
	s.Bulk = bulk.New(ctx, sy, in, s, log)
	ms := mcpserver.New(sy, local, in, s, log, mcpToken, version.String())
	s.MCP, s.Proposals = ms.Handler(), ms
	cm, err := conversations(cfg, gh, ms, local, s, port, log)
	if err != nil {
		return err
	}
	defer cm.Close()
	s.Conversations = cm
	ms.SetApprover(approver{cm})
	sy.SearchOnly = cfg.SearchOnly
	s.Backend = sy
	for _, v := range cfg.Views {
		s.Views = append(s.Views, server.View{ID: v.ID, Section: v.Section, Name: v.Name, Query: v.Query, Limit: v.Limit, Action: v.Action})
	}
	sc.OnChange(s.PublishRateLimit)
	spent := newSpentLog(sc, log)
	go spent.run(ctx)
	// what was spent since the last line, as the server stops
	defer spent.flush()
	if idle > 0 {
		go stopWhenIdle(ctx, s, idle, time.Minute, cancel, log)
	}
	log.Info("start", logging.KeyVersion, s.Version, logging.KeyPID, os.Getpid(), "github_host", gh.Host())
	// The listeners take connections already; the server answers them once
	// Serve runs. ready runs beside it, as a browser it starts may wait for
	// the page before it returns.
	if ready != nil {
		go ready(token)
	}
	err = s.Serve(ctx, ls...)
	if err != nil {
		log.Error("server stopped", logging.KeyErr, err.Error())
		return err
	}
	log.Info("stop")
	return nil
}

// portTaken is the error when a program other than gh-site has the port: the
// URL must not change without the user knowing, so gh-site does not look for
// another.
func portTaken(port int) error {
	return fmt.Errorf("port %d is used by another program; stop it, or run gh site --port <port>", port)
}

// about is what the About pane shows of the files gh-site uses. The config
// file is read again here only to show it: what the server runs with is
// what config.Load read.
func about(cfg config.Config, cache string) server.AboutInfo {
	a := server.AboutInfo{
		Config: server.ConfigFile{Path: cfg.Path},
		Log:    logging.DefaultPath(),
		State:  logging.StateDir(),
		Cache:  cache,
	}
	if b, err := os.ReadFile(cfg.Path); err == nil {
		a.Config.Found, a.Config.Text = true, string(b)
	}
	return a
}
