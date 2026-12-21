package main

// Talking to git: every read goes through the git command line, so tgit sees the repository the
// way the user's own git does (config, worktrees, credentials, hooks).

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const gitTimeout = 30 * time.Second

var (
	errNoGit   = errors.New("git is not installed (or not on PATH)")
	gitCommand = "git" // a seam for tests
)

// notRepoError says the folder tgit was started in isn't inside a git work tree.
type notRepoError struct{ dir string }

func (e notRepoError) Error() string { return "not a git repository: " + e.dir }

// gitCmd prepares a git command in dir. Optional locks are off, so tgit never takes the index
// lock behind the user's back (as IDEs do), and colors and pagers are off.
func gitCmd(ctx context.Context, dir string, args ...string) *exec.Cmd {
	full := append([]string{"-c", "color.ui=never", "-c", "core.quotepath=off", "--no-pager"}, args...)
	cmd := exec.CommandContext(ctx, gitCommand, full...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "LC_ALL=C", "GIT_TERMINAL_PROMPT=0")
	return cmd
}

// gitError turns a failed run into an error with git's own message.
func gitError(err error, stderr string, args []string) error {
	if errors.Is(err, exec.ErrNotFound) {
		return errNoGit
	}
	msg := strings.TrimSpace(stderr)
	if msg == "" {
		msg = err.Error()
	}
	return fmt.Errorf("git %s: %s", args[0], msg)
}

// git runs a git command in dir and returns its stdout.
func git(dir string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	cmd := gitCmd(ctx, dir, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return out, gitError(err, stderr.String(), args)
	}
	return out, nil
}

// gitCapped is git for output that can be huge (a diff): it reads at most limit bytes of stdout,
// then stops git, and says that it did.
func gitCapped(dir string, limit int, args ...string) (out []byte, truncated bool, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	cmd := gitCmd(ctx, dir, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, false, err
	}
	if err := cmd.Start(); err != nil {
		return nil, false, gitError(err, "", args)
	}
	out, rerr := io.ReadAll(io.LimitReader(pipe, int64(limit)+1))
	if len(out) > limit {
		out, truncated = out[:limit], true
		cancel() // enough: don't wait for the rest
	}
	werr := cmd.Wait()
	if truncated {
		return out, true, nil
	}
	if rerr != nil {
		return out, false, rerr
	}
	if werr != nil {
		return out, false, gitError(werr, stderr.String(), args)
	}
	return out, false, nil
}

// findRepo returns the top folder of the work tree that dir is in.
func findRepo(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if fi, err := os.Stat(abs); err != nil {
		return "", err
	} else if !fi.IsDir() {
		return "", fmt.Errorf("%s is not a folder", abs)
	}
	out, err := git(abs, "rev-parse", "--show-toplevel")
	if errors.Is(err, errNoGit) {
		return "", err
	}
	root := strings.TrimSpace(string(out))
	if err != nil || root == "" {
		return "", notRepoError{abs}
	}
	return root, nil
}

// RefKind is what a ref is: a local branch, a remote-tracking branch, or a tag.
type RefKind int

const (
	refLocal RefKind = iota
	refRemote
	refTag
)

// Ref is a branch or a tag.
type Ref struct {
	Kind     RefKind
	Full     string // refs/heads/feature/x
	Name     string // feature/x; origin/main; v1.0.0
	Hash     string // the commit it points to (a tag is peeled to its commit)
	Upstream string // origin/feature/x, for a local branch that tracks one
	Ahead    int
	Behind   int
	Gone     bool // the upstream is gone
	Head     bool // checked out
}

// Head is what is checked out.
type Head struct {
	Branch   string // "" when detached or the repository has no commits yet
	Hash     string // "" when the repository has no commits yet
	Detached bool
}

// refFormat is one ref per line, fields split by NUL. %(*objectname) is a tag's commit.
const refFormat = "%(refname)%00%(objectname)%00%(*objectname)%00%(upstream:short)%00%(upstream:track,nobracket)%00%(HEAD)%00%(symref)"

// loadRefs lists the branches and tags, and what is checked out.
func loadRefs(root string) ([]Ref, Head, error) {
	out, err := git(root, "for-each-ref", "--format="+refFormat, "refs/heads", "refs/remotes", "refs/tags")
	if err != nil {
		return nil, Head{}, err
	}
	refs := parseRefs(string(out))
	head := Head{}
	if b, err := git(root, "symbolic-ref", "-q", "--short", "HEAD"); err == nil {
		head.Branch = strings.TrimSpace(string(b))
	} else {
		head.Detached = true
	}
	if b, err := git(root, "rev-parse", "-q", "--verify", "HEAD^{commit}"); err == nil {
		head.Hash = strings.TrimSpace(string(b))
	} else {
		head.Detached = false // an unborn branch, not a detached HEAD
	}
	return refs, head, nil
}

func parseRefs(out string) []Ref {
	var refs []Ref
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, "\x00")
		if len(f) < 7 || f[6] != "" { // symbolic refs such as origin/HEAD
			continue
		}
		r := Ref{Full: f[0], Hash: f[1], Upstream: f[3], Head: f[5] == "*"}
		switch {
		case strings.HasPrefix(r.Full, "refs/heads/"):
			r.Kind, r.Name = refLocal, strings.TrimPrefix(r.Full, "refs/heads/")
		case strings.HasPrefix(r.Full, "refs/remotes/"):
			r.Kind, r.Name = refRemote, strings.TrimPrefix(r.Full, "refs/remotes/")
		case strings.HasPrefix(r.Full, "refs/tags/"):
			r.Kind, r.Name = refTag, strings.TrimPrefix(r.Full, "refs/tags/")
			if f[2] != "" {
				r.Hash = f[2]
			}
		default:
			continue
		}
		r.Ahead, r.Behind, r.Gone = parseTrack(f[4])
		refs = append(refs, r)
	}
	return refs
}

// parseTrack reads %(upstream:track,nobracket): "ahead 1, behind 2", "gone" or "".
func parseTrack(s string) (ahead, behind int, gone bool) {
	if s == "gone" {
		return 0, 0, true
	}
	for _, part := range strings.Split(s, ",") {
		f := strings.Fields(part)
		if len(f) != 2 {
			continue
		}
		n, _ := strconv.Atoi(f[1])
		switch f[0] {
		case "ahead":
			ahead = n
		case "behind":
			behind = n
		}
	}
	return ahead, behind, false
}

// Commit is one entry of the log.
type Commit struct {
	Hash    string
	Parents []string
	Author  string
	Email   string
	Time    time.Time
	Subject string
}

const logFormat = "%H%x1f%P%x1f%an%x1f%ae%x1f%at%x1f%s%x1e"

// loadLog reads up to n commits of rev, after skipping the first skip, in topological order (as
// the graph needs: children before parents).
func loadLog(root, rev string, skip, n int) ([]Commit, error) {
	out, err := git(root, "log", "--topo-order", "--format="+logFormat,
		"--skip="+strconv.Itoa(skip), "-n", strconv.Itoa(n), rev, "--")
	if err != nil {
		return nil, err
	}
	return parseLog(string(out)), nil
}

func parseLog(out string) []Commit {
	var commits []Commit
	for _, rec := range strings.Split(out, "\x1e") {
		rec = strings.TrimLeft(rec, "\n")
		if rec == "" {
			continue
		}
		f := strings.Split(rec, "\x1f")
		if len(f) < 6 {
			continue
		}
		secs, _ := strconv.ParseInt(f[4], 10, 64)
		commits = append(commits, Commit{
			Hash:    f[0],
			Parents: strings.Fields(f[1]),
			Author:  clean(f[2]),
			Email:   f[3],
			Time:    time.Unix(secs, 0),
			Subject: clean(f[5]),
		})
	}
	return commits
}

// clean makes text from git safe to draw: a terminal acts on control characters (tab, CR, ESC)
// and on invisible format characters (zero-width and bidi marks), and lays the line out
// differently from the width we count, which shifts or garbles the rest of the screen. Tabs
// become spaces, newlines stay, and the other control and format characters go.
func clean(s string) string {
	ok := true
	for _, r := range s {
		if r != '\n' && (r < ' ' || r == 0x7f || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Cc, r) || r == '\u2028' || r == '\u2029') {
			ok = false
			break
		}
	}
	if ok {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n':
			b.WriteRune(r)
		case r == '\t':
			b.WriteString("    ")
		case r < ' ', r == 0x7f, r == '\u2028', r == '\u2029', unicode.Is(unicode.Cc, r), unicode.Is(unicode.Cf, r):
			// dropped
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
