package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
)

// run runs a git command in dir for a test's setup, with a fixed identity and dates.
func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Ada", "GIT_AUTHOR_EMAIL=ada@example.com",
		"GIT_COMMITTER_NAME=Ada", "GIT_COMMITTER_EMAIL=ada@example.com",
		"GIT_AUTHOR_DATE=2026-01-02T10:00:00Z", "GIT_COMMITTER_DATE=2026-01-02T10:00:00Z",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func commit(t *testing.T, dir, msg string) {
	t.Helper()
	run(t, dir, "commit", "-q", "--allow-empty", "-m", msg)
}

// testRepo makes a repository with main, a merged feature/a, an open feature/b, a tag and an
// origin remote, and main checked out:
//
//   - merge feature/a (main)
//     |\
//     | * a2
//     | * a1
//   - | m2
//     |/
//   - m1 (tag v1.0)
func testRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run(t, dir, "init", "-q", "-b", "main")
	commit(t, dir, "m1")
	run(t, dir, "tag", "-a", "v1.0", "-m", "v1.0")
	run(t, dir, "checkout", "-q", "-b", "feature/a")
	commit(t, dir, "a1")
	commit(t, dir, "a2")
	run(t, dir, "checkout", "-q", "main")
	commit(t, dir, "m2")
	run(t, dir, "merge", "-q", "--no-ff", "-m", "merge feature/a", "feature/a")
	run(t, dir, "checkout", "-q", "-b", "feature/b", "main~1")
	commit(t, dir, "b1")
	run(t, dir, "checkout", "-q", "main")
	// A remote: a bare clone, fetched back as origin.
	bare := filepath.Join(t.TempDir(), "origin.git")
	run(t, dir, "clone", "-q", "--bare", dir, bare)
	run(t, dir, "remote", "add", "origin", bare)
	run(t, dir, "fetch", "-q", "origin")
	run(t, dir, "branch", "-q", "--set-upstream-to=origin/main", "main")
	commit(t, dir, "m3 (not pushed)")
	return dir
}

// drive runs a command and feeds its messages back, as Bubble Tea would, skipping timers.
func drive(m *model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	switch msg := msg.(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			drive(m, c)
		}
	case nil, spinner.TickMsg, splashDoneMsg, splashMaxMsg, updateTickMsg:
	default:
		_, next := m.Update(msg)
		if _, isSel := msg.(selectMsg); isSel || next != nil {
			drive(m, next)
		}
	}
}

// readyModel starts tgit on dir and loads everything, past the splash.
func readyModel(t *testing.T, dir string) *model {
	t.Helper()
	m := newModel(dir)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	root, err := findRepo(dir)
	m.Update(repoMsg{root, err})
	drive(m, m.refsCmd())
	m.Update(splashDoneMsg{})
	if m.splash {
		t.Fatalf("still on the splash; fatal %v", m.fatal)
	}
	return m
}

// selectNode moves the tree cursor to path and lets the log follow.
func selectNode(t *testing.T, m *model, path string) {
	t.Helper()
	if !m.tree.moveTo(path) {
		t.Fatalf("no node %s", path)
	}
	m.selGen++
	_, cmd := m.Update(selectMsg{m.selGen})
	drive(m, cmd)
	if m.log.loading {
		t.Fatal("log still loading")
	}
}

func subjects(m *model) []string {
	var s []string
	for _, c := range m.log.commits {
		s = append(s, c.Subject)
	}
	return s
}

func TestNotARepository(t *testing.T) {
	dir := t.TempDir()
	m := newModel(dir)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	root, err := findRepo(dir)
	m.Update(repoMsg{root, err})
	v := m.View()
	if !strings.Contains(v, "not a git repository") || !strings.Contains(v, "press any key to quit") {
		t.Errorf("view:\n%s", v)
	}
	if cmd := m.key("x"); cmd == nil {
		t.Error("a key doesn't quit")
	}
}

func TestNoGit(t *testing.T) {
	old := gitCommand
	gitCommand = "tgit-no-such-git"
	defer func() { gitCommand = old }()
	if _, err := findRepo(t.TempDir()); err != errNoGit {
		t.Errorf("err %v", err)
	}
}

func TestFindRepoFromSubfolder(t *testing.T) {
	dir := testRepo(t)
	sub := filepath.Join(dir, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	root, err := findRepo(sub)
	want, _ := filepath.EvalSymlinks(dir)
	if got, _ := filepath.EvalSymlinks(root); err != nil || got != want {
		t.Errorf("root %q, err %v; want %q", root, err, want)
	}
}

func TestRefs(t *testing.T) {
	dir := testRepo(t)
	refs, head, err := loadRefs(dir)
	if err != nil {
		t.Fatal(err)
	}
	if head.Branch != "main" || head.Detached || head.Hash == "" {
		t.Errorf("head %+v", head)
	}
	names := map[string]Ref{}
	for _, r := range refs {
		names[r.Full] = r
	}
	if _, ok := names["refs/remotes/origin/HEAD"]; ok {
		t.Error("origin/HEAD is listed")
	}
	main := names["refs/heads/main"]
	if !main.Head || main.Upstream != "origin/main" || main.Ahead != 1 || main.Behind != 0 {
		t.Errorf("main %+v", main)
	}
	tag := names["refs/tags/v1.0"]
	if tag.Kind != refTag || tag.Hash != run(t, dir, "rev-parse", "v1.0^{commit}") {
		t.Errorf("tag %+v (a tag must point to its commit)", tag)
	}
	if names["refs/remotes/origin/feature/a"].Kind != refRemote {
		t.Error("origin/feature/a missing")
	}
}

func TestTrack(t *testing.T) {
	for in, want := range map[string][3]any{
		"":                   {0, 0, false},
		"ahead 3":            {3, 0, false},
		"behind 2":           {0, 2, false},
		"ahead 1, behind 12": {1, 12, false},
		"gone":               {0, 0, true},
	} {
		a, b, g := parseTrack(in)
		if a != want[0] || b != want[1] || g != want[2] {
			t.Errorf("%q: %d %d %v", in, a, b, g)
		}
	}
}

func TestTree(t *testing.T) {
	m := readyModel(t, testRepo(t))
	var rows []string
	for _, n := range m.tree.rows {
		rows = append(rows, strings.Repeat("  ", n.depth)+n.label)
	}
	want := []string{
		"HEAD (main)",
		"Local",
		"  feature",
		"    a",
		"    b",
		"  main",
		"Remote",
		"  origin",
		"    feature",
		"      a",
		"      b",
		"    main",
		"Tags",
	}
	if strings.Join(rows, "\n") != strings.Join(want, "\n") {
		t.Errorf("tree:\n%s\nwant:\n%s", strings.Join(rows, "\n"), strings.Join(want, "\n"))
	}
	if n := m.tree.current(); n == nil || n.path != "ref:refs/heads/main" {
		t.Errorf("the cursor starts on %+v, not on the checked-out branch", n)
	}
	// Tags open; a folder closes with ← and the cursor stays on it.
	m.tree.moveTo("tags")
	m.key("right")
	if m.tree.rows[len(m.tree.rows)-1].label != "v1.0" {
		t.Error("tags didn't open")
	}
	m.tree.moveTo("local/feature")
	m.key("left")
	if m.tree.current().path != "local/feature" || len(m.tree.rows) != 12 {
		t.Errorf("after closing feature: %d rows, cursor %s", len(m.tree.rows), m.tree.current().path)
	}
}

func TestSelectedIsNotCheckedOut(t *testing.T) {
	dir := testRepo(t)
	m := readyModel(t, dir)
	if got := strings.Join(subjects(m), ","); got != "m3 (not pushed),merge feature/a,a2,a1,m2,m1" &&
		got != "m3 (not pushed),merge feature/a,m2,a2,a1,m1" {
		t.Errorf("main's log: %s", got)
	}
	selectNode(t, m, "ref:refs/heads/feature/b")
	if got := strings.Join(subjects(m), ","); got != "b1,m2,m1" {
		t.Errorf("feature/b's log: %s", got)
	}
	if b := run(t, dir, "branch", "--show-current"); b != "main" {
		t.Errorf("selecting feature/b checked out %s", b)
	}
	v := m.View()
	if !strings.Contains(v, "Log: feature/b") || !strings.Contains(v, "● main") {
		t.Errorf("view:\n%s", v)
	}
	selectNode(t, m, "ref:refs/remotes/origin/main")
	if got := subjects(m)[0]; got != "merge feature/a" {
		t.Errorf("origin/main starts at %q", got)
	}
}

func TestGraph(t *testing.T) {
	// The test repository's main, laid out by hand.
	commits := []Commit{
		{Hash: "M3", Parents: []string{"MG"}},
		{Hash: "MG", Parents: []string{"M2", "A2"}},
		{Hash: "A2", Parents: []string{"A1"}},
		{Hash: "M2", Parents: []string{"M1"}},
		{Hash: "A1", Parents: []string{"M1"}},
		{Hash: "M1"},
	}
	var g graph
	var got []string
	for _, c := range commits {
		row, _ := g.add(c)
		got = append(got, row.String())
	}
	want := []string{
		"●",
		"●─╮",
		"│ ●",
		"● │",
		"│ ●",
		"●─╯",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("graph:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestEmptyRepository(t *testing.T) {
	dir := t.TempDir()
	run(t, dir, "init", "-q", "-b", "main")
	m := readyModel(t, dir)
	v := m.View()
	if !strings.Contains(v, "HEAD (no commits yet)") || !strings.Contains(v, "no commits yet") {
		t.Errorf("view:\n%s", v)
	}
}

func TestDetachedHead(t *testing.T) {
	dir := testRepo(t)
	run(t, dir, "checkout", "-q", "--detach", "v1.0")
	m := readyModel(t, dir)
	if !m.head.Detached || !strings.Contains(m.tree.rows[0].label, "detached at") {
		t.Errorf("head %+v, first row %q", m.head, m.tree.rows[0].label)
	}
	if m.log.rev != "HEAD" || subjects(m)[0] != "m1" {
		t.Errorf("log %s: %v", m.log.rev, subjects(m))
	}
}

func TestShow(t *testing.T) {
	if os.Getenv("TGIT_SHOW") == "" {
		t.Skip("TGIT_SHOW=1 prints the screen")
	}
	m := readyModel(t, testRepo(t))
	t.Log("\n" + m.View())
}
