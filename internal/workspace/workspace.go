// Package workspace makes the working directory an AI's CLI runs in when
// restricted, finds a repository's clone, and reads the instruction files a
// conversation's instructions are made of.
//
// A restricted CLI's working directory is never a clone of the user's: a
// clone holds secrets (.env) and settings a CLI would run
// (.claude/settings.json), and a CLI reads what is under its working
// directory with no rule asked. It is an empty directory of gh-site's own
// instead, and the instruction files the CLI would have read from the
// clone are read by gh-site, only these, and put in the instructions. Only
// at a level the user trusts the repository with does a CLI run in the
// clone itself.
package workspace

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/babarot/gh-site/internal/github"
	"github.com/babarot/gh-site/internal/logging"
)

// MaxFile is the largest instruction file read; a larger one is left out.
const MaxFile = 64 << 10

// RepoFiles are the instruction files a repository's conversation reads,
// from the root of its clone or its default branch. Nothing they name with
// @ is read.
var RepoFiles = []string{"CLAUDE.md", "AGENTS.md", ".github/copilot-instructions.md"}

// HomeFiles are the user's own instruction files, by agent, from the home
// directory.
var HomeFiles = map[string][]string{
	"claude":  {".claude/CLAUDE.md"},
	"copilot": {".copilot/copilot-instructions.md"},
}

// Files reads a file of a repository on GitHub.
type Files interface {
	Contents(ctx context.Context, repo, path string) (github.Content, error)
}

// Workspace makes working directories and reads instruction files.
type Workspace struct {
	// Dir holds the working directories.
	Dir string
	// Clones are the directories clones are kept under, as
	// <clone>/<host>/<owner>/<repo> (ghq's layout).
	Clones []string
	Host   string
	// Home is the user's home directory; empty reads no home file.
	Home  string
	Files Files
	Log   *slog.Logger
}

var repoName = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})/[A-Za-z0-9._-]{1,100}$`)

// For makes and returns the working directory of agent's conversations
// about repo, or of those about everything when repo is empty. It is
// meant to stay empty, but for what the agent itself writes there.
func (w *Workspace) For(agent, repo string) (string, error) {
	sub := "_all"
	if repo != "" {
		if !repoName.MatchString(repo) || strings.Contains(repo, "..") {
			return "", fmt.Errorf("not a repository: %q", repo)
		}
		sub = repo
	}
	if agent == "" || strings.ContainsAny(agent, `/\.`) {
		return "", fmt.Errorf("not an agent: %q", agent)
	}
	dir := filepath.Join(w.Dir, agent, filepath.FromSlash(sub))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

// Part is an instruction file read.
type Part struct {
	// Name says where it is from: ~/.claude/CLAUDE.md, or the file's path
	// in the repository.
	Name string
	// From is home, clone or github.
	From string
	Text string
}

// Found are the instruction files of a conversation, and why any was
// left out.
type Found struct {
	Home, Repo []Part
	// Skipped says, for each file left out, why: for the conversation's
	// page.
	Skipped []string
}

// Read reads agent's home files, and repo's when repo is not empty: from
// its clone if there is one, else from GitHub.
func (w *Workspace) Read(ctx context.Context, agent, repo string) Found {
	var f Found
	if w.Home != "" {
		for _, name := range HomeFiles[agent] {
			// The user's own: a link is followed, as dotfiles often are.
			b, err := readUpTo(filepath.Join(w.Home, filepath.FromSlash(name)))
			switch {
			case errors.Is(err, os.ErrNotExist):
			case errors.Is(err, errTooLarge):
				f.Skipped = append(f.Skipped, fmt.Sprintf("~/%s was not read: it is larger than %d KiB", name, MaxFile>>10))
			case err != nil:
				w.Log.Warn("read an instruction file", "file", "~/"+name, logging.KeyErr, err.Error())
			default:
				f.Home = append(f.Home, Part{Name: "~/" + name, From: "home", Text: string(b)})
			}
		}
	}
	if repo == "" {
		return f
	}
	if clone := w.Clone(repo); clone != "" {
		for _, name := range RepoFiles {
			b, err := ReadInClone(clone, name)
			switch {
			case errors.Is(err, os.ErrNotExist):
			case err != nil:
				f.Skipped = append(f.Skipped, fmt.Sprintf("%s was not read from the clone: %v", name, err))
			default:
				f.Repo = append(f.Repo, Part{Name: name, From: "clone", Text: string(b)})
			}
		}
		return f
	}
	if w.Files == nil {
		return f
	}
	for _, name := range RepoFiles {
		c, err := w.Files.Contents(ctx, repo, name)
		switch {
		case errors.Is(err, github.ErrNotFound):
		case err != nil:
			f.Skipped = append(f.Skipped, fmt.Sprintf("%s could not be read from GitHub", name))
			w.Log.Warn("read an instruction file", logging.KeyRepo, repo, "file", name, logging.KeyErr, err.Error())
		case c.Type != "file":
			f.Skipped = append(f.Skipped, fmt.Sprintf("%s was not read: it is a %s, not a file", name, c.Type))
		case c.Size > MaxFile || len(c.Data) > MaxFile:
			f.Skipped = append(f.Skipped, fmt.Sprintf("%s was not read: it is larger than %d KiB", name, MaxFile>>10))
		default:
			f.Repo = append(f.Repo, Part{Name: name, From: "github", Text: string(c.Data)})
		}
	}
	return f
}

// Clone is the directory of repo's clone, if there is one whose origin is
// repo.
func (w *Workspace) Clone(repo string) string {
	for _, root := range w.Clones {
		if root == "" {
			continue
		}
		dir := filepath.Join(root, w.Host, filepath.FromSlash(repo))
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			continue
		}
		b, err := ReadInClone(dir, ".git/config")
		if err != nil {
			continue
		}
		if strings.EqualFold(Origin(b, w.Host), repo) {
			return dir
		}
	}
	return ""
}

// Origin is the owner/repo that the origin remote of a git config points
// to on host, or empty.
func Origin(config []byte, host string) string {
	sc := bufio.NewScanner(bytes.NewReader(config))
	in := false
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(l, "[") {
			in = l == `[remote "origin"]`
			continue
		}
		k, v, ok := strings.Cut(l, "=")
		if !in || !ok || strings.TrimSpace(k) != "url" {
			continue
		}
		u := strings.TrimSpace(v)
		for _, p := range []string{"https://" + host + "/", "ssh://git@" + host + "/", "git@" + host + ":", "git://" + host + "/"} {
			if rest, ok := strings.CutPrefix(u, p); ok {
				rest = strings.TrimSuffix(strings.TrimSuffix(rest, "/"), ".git")
				if repoName.MatchString(rest) {
					return rest
				}
			}
		}
	}
	return ""
}

var errTooLarge = errors.New("too large")

// ErrLink is returned by ReadInClone for a path through a symbolic link.
var ErrLink = errors.New("it is a symbolic link")

// ReadInClone reads name, a path under dir, following no symbolic link on
// the way: a clone may hold a link committed as CLAUDE.md, or as a
// directory on the way to one, that points to a secret, which gh-site
// would otherwise read and send to the model. Each directory on the way is
// opened from the one before it, and the file from the last, each refusing
// a link: one swapped in after it was looked at is not followed either.
func ReadInClone(dir, name string) ([]byte, error) {
	fd, err := unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: dir, Err: err}
	}
	defer func() { _ = unix.Close(fd) }()
	parts := strings.Split(name, "/")
	for _, d := range parts[:len(parts)-1] {
		if err := look(fd, d, true); err != nil {
			return nil, err
		}
		next, err := unix.Openat(fd, d, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", d, opened(err))
		}
		_ = unix.Close(fd)
		fd = next
	}
	last := parts[len(parts)-1]
	if err := look(fd, last, false); err != nil {
		return nil, err
	}
	ffd, err := unix.Openat(fd, last, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, opened(err)
	}
	f := os.NewFile(uintptr(ffd), name)
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, errors.New("it is not a regular file")
	}
	b, err := io.ReadAll(io.LimitReader(f, MaxFile+1))
	if err != nil {
		return nil, err
	}
	if len(b) > MaxFile {
		return nil, fmt.Errorf("it is larger than %d KiB", MaxFile>>10)
	}
	return b, nil
}

// look says why name in the directory fd is not to be read: a link, not
// there, not a directory (dir) or not a regular file, too large.
func look(fd int, name string, dir bool) error {
	var st unix.Stat_t
	if err := unix.Fstatat(fd, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		if errors.Is(err, unix.ENOENT) {
			return os.ErrNotExist
		}
		return err
	}
	switch mode := st.Mode & unix.S_IFMT; {
	case mode == unix.S_IFLNK:
		if dir {
			return fmt.Errorf("%s: %w", name, ErrLink)
		}
		return ErrLink
	case dir && mode != unix.S_IFDIR:
		return os.ErrNotExist
	case !dir && mode != unix.S_IFREG:
		return errors.New("it is not a regular file")
	case !dir && st.Size > MaxFile:
		return fmt.Errorf("it is larger than %d KiB", MaxFile>>10)
	}
	return nil
}

// opened is the error of an open that refused a link.
func opened(err error) error {
	if errors.Is(err, unix.ELOOP) || errors.Is(err, unix.ENOTDIR) || errors.Is(err, unix.EMLINK) {
		return ErrLink
	}
	return err
}

// readUpTo reads path, which may be a link, if it is no larger than
// MaxFile.
func readUpTo(path string) ([]byte, error) {
	fd, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer fd.Close()
	b, err := io.ReadAll(io.LimitReader(fd, MaxFile+1))
	if err != nil {
		return nil, err
	}
	if len(b) > MaxFile {
		return nil, errTooLarge
	}
	return b, nil
}
