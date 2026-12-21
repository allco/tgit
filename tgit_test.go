package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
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
	case nil, spinner.TickMsg, splashDoneMsg, updateTickMsg, syncTickMsg:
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
	m.sync.off = true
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
	m := readyModel(t, dirtyRepo(t))
	for _, sz := range [][2]int{{160, 45}, {140, 40}, {100, 35}} {
		m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		for _, onWip := range []bool{true, false} {
			m.focus = focusFiles
			m.log.cursor = 0
			if !onWip {
				m.log.cursor = 1
			}
			loadSelected(t, m)
			loadDiffNow(t, m)
			t.Logf("%dx%d, %s\n%s", sz[0], sz[1], map[bool]string{true: "uncommitted changes", false: "a commit"}[onWip], m.View())
		}
	}
}

func TestHelpIsAligned(t *testing.T) {
	m := readyModel(t, testRepo(t))
	m.key("?")
	col := -1
	for _, line := range strings.Split(ansi.Strip(m.View()), "\n") {
		for _, k := range helpKeys {
			if strings.Contains(line, k[1]) {
				c := ansi.StringWidth(line[:strings.Index(line, k[1])])
				if col >= 0 && c != col {
					t.Fatalf("%q starts at column %d, not %d", k[1], c, col)
				}
				col = c
			}
		}
	}
	if col < 0 {
		t.Fatal("no keys in the help")
	}
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// filesRepo has one commit that adds, changes, renames and deletes files, with a message body.
func filesRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run(t, dir, "init", "-q", "-b", "main")
	write(t, dir, "src/old.go", "package main\n\nfunc a() {}\nfunc b() {}\nfunc c() {}\n")
	write(t, dir, "change.txt", "one\n")
	write(t, dir, "gone.txt", "bye\n")
	run(t, dir, "add", "-A")
	commit(t, dir, "first")
	run(t, dir, "mv", "src/old.go", "src/new.go")
	write(t, dir, "change.txt", "two\n")
	write(t, dir, "docs/added.md", "# hi\n")
	run(t, dir, "rm", "-q", "gone.txt")
	run(t, dir, "add", "-A")
	run(t, dir, "commit", "-q", "-m", "Rework files\n\nA body that explains why.\nSecond line.")
	return dir
}

// loadSelected runs the details load for the log cursor, without the debounce.
func loadSelected(t *testing.T, m *model) {
	t.Helper()
	m.Update(nil) // syncDetails
	_, cmd := m.Update(detailsWantMsg{m.det.gen})
	drive(m, cmd)
	if m.det.d == nil {
		t.Fatalf("no details; err %v", m.det.err)
	}
}

func TestDetails(t *testing.T) {
	m := readyModel(t, filesRepo(t))
	m.Update(tea.WindowSizeMsg{Width: 150, Height: 45})
	loadSelected(t, m)
	d := m.det.d
	want := map[string]string{"M": "change.txt", "A": "docs/added.md", "D": "gone.txt", "R": "src/new.go"}
	if len(d.Files) != 4 {
		t.Fatalf("files %+v", d.Files)
	}
	for _, f := range d.Files {
		if want[f.Status] != f.Path {
			t.Errorf("%s %s", f.Status, f.Path)
		}
		if f.Status == "R" && f.Old != "src/old.go" {
			t.Errorf("rename from %q", f.Old)
		}
	}
	v := ansi.Strip(m.View())
	for _, s := range []string{"Commit " + shortHash(d.Hash), "Rework files", "A body that explains why.",
		"Ada <ada@example.com>", "Files (4)", "R new.go ← src/old.go", "D gone.txt", "▾ src", "▾ docs"} {
		if !strings.Contains(v, s) {
			t.Errorf("no %q in:\n%s", s, v)
		}
	}
	// The details are a third column: the top border has three titles.
	top := strings.SplitN(v, "\n", 2)[0]
	if !strings.Contains(top, "Branches") || !strings.Contains(top, "Log:") || !strings.Contains(top, "Commit ") {
		t.Errorf("top border %q", top)
	}

	// Moving in the log switches the details; the cache serves the commit seen before.
	m.focus = focusLog
	m.key("down")
	loadSelected(t, m)
	if m.det.d.Message != "first" {
		t.Errorf("details of %q", m.det.d.Message)
	}
	m.key("up")
	m.Update(nil)
	if m.det.d == nil || !strings.HasPrefix(m.det.d.Message, "Rework") {
		t.Error("the cached details weren't used")
	}
}

func TestDetailsUnderLog(t *testing.T) {
	m := readyModel(t, filesRepo(t))
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	loadSelected(t, m)
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	ly := m.layout()
	if ly.side || !strings.Contains(lines[1+ly.logH], "├─ Commit ") {
		t.Errorf("no details divider at row %d:\n%s", 1+ly.logH, strings.Join(lines, "\n"))
	}
	// The wheel scrolls the info, within its lines.
	info := ly.panes[2]
	if info.id != paneInfo || ly.infoH == 0 || ly.filesH == 0 || ly.infoH+1+ly.filesH != ly.detH {
		t.Fatalf("commit side not split: %+v", ly)
	}
	for i := 0; i < 20; i++ {
		m.Update(tea.MouseMsg{X: info.x + 2, Y: info.y + 1, Button: tea.MouseButtonWheelDown})
	}
	if m.det.offset != max(m.det.lines-ly.infoH, 0) {
		t.Errorf("offset %d of %d lines in %d rows", m.det.offset, m.det.lines, ly.infoH)
	}
	// Clicking the files focuses them, and a click on a row moves the cursor there.
	m.focus = focusLog
	files := ly.panes[3]
	click := func(row int) {
		m.Update(tea.MouseMsg{X: files.x + 2, Y: files.y + row, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	}
	click(2)
	if m.focus != focusFiles || m.files.cursor != 2 { // docs/, added.md, src/ ...
		t.Errorf("focus %d, cursor %d after a click on the files", m.focus, m.files.cursor)
	}
	// Keys move in the tree.
	m.key("down")
	if m.files.cursor != 3 {
		t.Errorf("cursor %d after down", m.files.cursor)
	}
	click(3) // a second click on a file opens its diff, which is the other tab here
	if m.focus != focusDiff {
		t.Errorf("focus %d after clicking the selected file", m.focus)
	}
}

func TestMergeDetails(t *testing.T) {
	m := readyModel(t, testRepo(t))
	m.log.cursor = 1 // merge feature/a
	loadSelected(t, m)
	if len(m.det.d.Parents) != 2 || !strings.Contains(ansi.Strip(strings.Join(infoLines(m.det.d, 60), "\n")), "parents ") {
		t.Errorf("merge details %+v", m.det.d)
	}
}

func TestFocusedBorder(t *testing.T) {
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(termenv.Ascii)
	m := readyModel(t, filesRepo(t))
	m.Update(tea.WindowSizeMsg{Width: 150, Height: 20})
	hi, lo := focusBorderStyle.Render("│"), borderStyle.Render("│")
	row := func() string { return strings.Split(m.View(), "\n")[3] }
	for _, c := range []struct {
		focus focusPane
		want  []string // the four verticals of a row, left to right
	}{
		{focusBranches, []string{hi, hi, lo, lo}},
		{focusLog, []string{lo, hi, hi, lo}},
		{focusFiles, []string{lo, lo, hi, hi}},
	} {
		m.focus = c.focus
		r := row()
		var got []string
		for i := 0; i < len(r); {
			switch {
			case strings.HasPrefix(r[i:], hi):
				got, i = append(got, hi), i+len(hi)
			case strings.HasPrefix(r[i:], lo):
				got, i = append(got, lo), i+len(lo)
			default:
				i++
			}
		}
		if strings.Join(got, ",") != strings.Join(c.want, ",") {
			t.Errorf("focus %d: borders %q, want %q", c.focus, got, c.want)
		}
	}
}

// typeText sends text as the terminal does: letters as runes, a space as the space key.
func typeText(m *model, text string) {
	for _, r := range text {
		if r == ' ' {
			drive(m, func() tea.Msg { return tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}} })
			continue
		}
		_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		drive(m, cmd)
	}
}

func TestMatcher(t *testing.T) {
	mt := newMatcher("fe LOG")
	for s, want := range map[string]bool{
		"feature/login-fix": true,
		"FEATURE/Log":       true,
		"login/feature":     false,
		"fe":                false,
	} {
		if mt.match(s) != want {
			t.Errorf("%q: %v", s, !want)
		}
	}
	if got := mt.spans("feature/login"); len(got) != 2 || got[0] != [2]int{0, 2} || got[1] != [2]int{8, 11} {
		t.Errorf("spans %v", got)
	}
	if newMatcher("   ") != nil || !(*matcher)(nil).match("x") {
		t.Error("an empty filter must match everything")
	}
	if !newMatcher("a.b").match("a.b") || newMatcher("a.b").match("axb") {
		t.Error("the filter is not a regular expression")
	}
}

func TestTreeFilter(t *testing.T) {
	m := readyModel(t, testRepo(t))
	m.key("`")
	if m.editing() != &m.treeF {
		t.Fatal("` didn't open the tree's filter")
	}
	typeText(m, "fe /a")
	var rows []string
	for _, n := range m.tree.rows {
		rows = append(rows, n.label)
	}
	if got := strings.Join(rows, ","); got != "HEAD (main),Local,feature,a,Remote,origin,feature,a" {
		t.Errorf("filtered tree %s", got)
	}
	if n := m.tree.current(); n.kind != nodeRef || n.ref.Name != "feature/a" {
		t.Errorf("cursor on %s", n.path)
	}
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "/ fe /a") {
		t.Errorf("no filter box:\n%s", v)
	}
	// q goes into the box; enter keeps the filter and gives the keys back to the list.
	typeText(m, "q")
	if m.treeF.text != "fe /aq" {
		t.Errorf("text %q", m.treeF.text)
	}
	m.key("backspace")
	m.key("enter")
	if m.editing() != nil || m.treeF.text != "fe /a" || !strings.Contains(ansi.Strip(m.View()), "2 matches") {
		t.Errorf("after enter: editing %v, text %q", m.editing(), m.treeF.text)
	}
	// esc on the filtered list clears it.
	m.key("esc")
	if m.treeF.shown() || len(m.tree.rows) != 13 {
		t.Errorf("after esc: %d rows, box %v", len(m.tree.rows), m.treeF.shown())
	}
}

func TestLogFilter(t *testing.T) {
	m := readyModel(t, testRepo(t))
	m.focus = focusLog
	m.log.cursor = 2
	m.key("/")
	if m.log.cursor != 2 {
		t.Error("opening the box moved the cursor")
	}
	typeText(m, "a 2")
	if got := strings.Join(subjectsShown(m), ","); got != "a2" {
		t.Errorf("filtered log %s", got)
	}
	typeText(m, "")
	m.key("ctrl+u")
	typeText(m, "M")
	if got := strings.Join(subjectsShown(m), ","); got != "m3 (not pushed),merge feature/a,m2,m1" {
		t.Errorf("filtered log %s", got)
	}
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "4 of 6") || !strings.Contains(v, "│▌● ") {
		t.Errorf("view:\n%s", v)
	}
	// ↓ in the box moves the list; esc closes the box and shows every commit again, with the
	// cursor still on its commit.
	m.key("down")
	if m.log.current().Subject != "merge feature/a" {
		t.Errorf("cursor on %q", m.log.current().Subject)
	}
	m.key("esc")
	if m.logF.shown() || m.log.n() != 6 || m.log.current().Subject != "merge feature/a" {
		t.Errorf("after esc: %d rows, cursor on %q", m.log.n(), m.log.current().Subject)
	}
	// The filter stays when another branch is selected.
	m.key("/")
	typeText(m, "b")
	m.key("enter")
	selectNode(t, m, "ref:refs/heads/feature/b")
	if got := strings.Join(subjectsShown(m), ","); got != "b1" {
		t.Errorf("feature/b filtered: %s", got)
	}
}

func subjectsShown(m *model) []string {
	var s []string
	for i := 0; i < m.log.n(); i++ {
		s = append(s, m.log.commits[m.log.at(i)].Subject)
	}
	return s
}

func TestFilterKeepsSearching(t *testing.T) {
	m := readyModel(t, testRepo(t))
	m.log.done = false // pretend there is more history
	m.focus = focusLog
	m.key("/")
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
	if cmd == nil || !m.log.loading {
		t.Error("a filter doesn't load more of the log to search it")
	}
}

func TestMouseToggle(t *testing.T) {
	m := readyModel(t, testRepo(t))
	m.key("m")
	if !m.noMouse || !strings.Contains(m.statusLine(), "mouse off") {
		t.Errorf("m: noMouse %v, status %q", m.noMouse, m.statusLine())
	}
	m.key("esc")
	if m.noMouse {
		t.Error("esc didn't turn the mouse back on")
	}
}

// splashModel starts tgit on dir with the splash up, before anything is loaded.
func splashModel(dir string) *model {
	m := newModel(dir)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	return m
}

func TestSplashDefaultMinimum(t *testing.T) {
	if splashMin != 600*time.Millisecond || newModel(".").splashFor != splashMin {
		t.Errorf("splashMin %v", splashMin)
	}
}

func TestSplashShownBeforeLoad(t *testing.T) {
	m := splashModel(testRepo(t))
	v := m.View()
	if !m.splash || !strings.Contains(v, "Opening repository…") || !strings.Contains(v, "Reading commit log…") {
		t.Errorf("splash view:\n%s", v)
	}
}

func TestSplashStaysUntilMinTime(t *testing.T) {
	dir := testRepo(t)
	m := splashModel(dir)
	root, err := findRepo(dir)
	m.Update(repoMsg{root, err})
	if v := m.View(); !strings.Contains(v, "✓ Repository opened") {
		t.Errorf("step not ticked off:\n%s", v)
	}
	drive(m, m.refsCmd())
	if m.loading() || !m.splash {
		t.Fatalf("loaded, min time not passed: splash %v loading %v", m.splash, m.loading())
	}
	if v := m.View(); !strings.Contains(v, "✓ Commit log read") {
		t.Errorf("view:\n%s", v)
	}
	m.Update(splashDoneMsg{})
	if m.splash {
		t.Error("splash still up after loading and the min time")
	}
}

func TestSplashStaysWhileLoading(t *testing.T) {
	dir := testRepo(t)
	m := splashModel(dir)
	root, err := findRepo(dir)
	m.Update(repoMsg{root, err})
	m.Update(splashDoneMsg{}) // the time passed, the load did not finish
	if !m.splash {
		t.Fatal("splash ended before the load")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}}) // other keys don't skip it
	if !m.splash {
		t.Fatal("a key skipped the splash")
	}
	drive(m, m.refsCmd())
	if m.splash {
		t.Error("splash still up after the load finished")
	}
}

func TestSplashQuit(t *testing.T) {
	m := splashModel(testRepo(t))
	if cmd := m.key("q"); cmd == nil || cmd() != tea.Quit() {
		t.Error("q does not quit")
	}
	if cmd := m.key("ctrl+c"); cmd == nil {
		t.Error("ctrl+c does not quit")
	}
}

func TestSplashResize(t *testing.T) {
	m := splashModel(testRepo(t))
	for _, w := range []int{20, 60, 200} {
		m.Update(tea.WindowSizeMsg{Width: w, Height: 20})
		if v := m.View(); !strings.Contains(v, "Opening repository…") {
			t.Errorf("width %d:\n%s", w, v)
		}
	}
}

func TestSplashErrorNotHidden(t *testing.T) {
	m := splashModel(t.TempDir())
	root, err := findRepo(m.dir)
	m.Update(repoMsg{root, err})
	m.Update(splashDoneMsg{})
	if v := m.View(); !strings.Contains(v, "not a git repository") {
		t.Errorf("view:\n%s", v)
	}
	if cmd := m.key("x"); cmd == nil {
		t.Error("a key doesn't quit on a fatal error")
	}
}

func TestSplashNoWaitWhenZero(t *testing.T) {
	m := newModel(testRepo(t))
	m.splashFor = 0
	m.Init()
	if !m.splashMinDone {
		t.Error("zero min time should count as passed")
	}
}

func TestShowSplash(t *testing.T) {
	if os.Getenv("TGIT_SHOW") == "" {
		t.Skip("set TGIT_SHOW=1")
	}
	dir := testRepo(t)
	m := splashModel(dir)
	root, err := findRepo(dir)
	m.Update(repoMsg{root, err})
	fmt.Println(m.View())
}

func TestClean(t *testing.T) {
	in := "a\tb\r\nc\x1b[31m d\u200e\u202e e\u2028f"
	want := "a    b\nc[31m d e" + "f"
	if got := clean(in); got != want {
		t.Fatalf("clean = %q, want %q", got, want)
	}
	if clean("plain ✓ текст") != "plain ✓ текст" {
		t.Fatal("clean changed ordinary text")
	}
}

func resizeModel(t *testing.T, w int) *model {
	m := readyModel(t, testRepo(t))
	m.Update(tea.WindowSizeMsg{Width: w, Height: 30})
	return m
}

func TestResizeGrowShrinkReset(t *testing.T) {
	m := resizeModel(t, 160)
	auto := m.layout()
	m.focus = focusBranches
	m.key(">")
	if g := m.layout(); g.lw != auto.lw+resizeStep {
		t.Fatalf("grow: lw %d, was %d", g.lw, auto.lw)
	}
	m.key("<")
	m.key("<")
	if g := m.layout(); g.lw != auto.lw-resizeStep {
		t.Fatalf("shrink: lw %d", g.lw)
	}
	m.key("=")
	m.focus = focusFiles
	m.key(">")
	if g := m.layout(); g.dw != auto.dw+resizeStep || !g.side {
		t.Fatalf("details grow: dw %d, was %d", g.dw, auto.dw)
	}
	m.focus = focusLog
	m.key(">") // the log grows at the cost of the details
	if g := m.layout(); g.dw != auto.dw {
		t.Fatalf("log grow: dw %d, want %d", g.dw, auto.dw)
	}
	m.key("=")
	if g := m.layout(); !reflect.DeepEqual(g, auto) {
		t.Fatalf("reset: %+v, want %+v", g, auto)
	}
}

func TestResizeMinimums(t *testing.T) {
	m := resizeModel(t, 160)
	m.focus = focusBranches
	for i := 0; i < 100; i++ {
		m.key("<")
	}
	if g := m.layout(); g.lw+1 != minBranchW+1 {
		t.Fatalf("branches min: lw %d", g.lw)
	}
	for i := 0; i < 100; i++ {
		m.key(">")
	}
	if g := m.layout(); g.rw < minLogW || g.dw < minDetailsW {
		t.Fatalf("branches max leaves log %d details %d", g.rw, g.dw)
	}
	m.key("=")
	m.focus = focusFiles
	for i := 0; i < 100; i++ {
		m.key("<")
	}
	if g := m.layout(); g.dw != minDetailsW {
		t.Fatalf("details min: %d", g.dw)
	}
	for i := 0; i < 100; i++ {
		m.key(">")
	}
	if g := m.layout(); g.rw < minLogW {
		t.Fatalf("details max leaves log %d", g.rw)
	}
}

func TestResizeReclampOnWindowResize(t *testing.T) {
	m := resizeModel(t, 200)
	m.focus = focusBranches
	for i := 0; i < 100; i++ {
		m.key(">")
	}
	m.Update(tea.WindowSizeMsg{Width: 135, Height: 30})
	if g := m.layout(); !g.side || g.rw < minLogW || g.dw < minDetailsW {
		t.Fatalf("after shrink: %+v", g)
	}
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30}) // details go under the log
	if g := m.layout(); g.side || g.rw < minLogUnder {
		t.Fatalf("under: %+v", g)
	}
	m.Update(tea.WindowSizeMsg{Width: 30, Height: 30}) // too small: automatic layout
	if g := m.layout(); g.lw+1 != m.branchWidth() {
		t.Fatalf("tiny: %+v", g)
	}
}

func TestResizeByDrag(t *testing.T) {
	m := resizeModel(t, 160)
	ly := m.layout()
	x := ly.lw + 1
	m.Update(tea.MouseMsg{X: x, Y: 5, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m.Update(tea.MouseMsg{X: x + 6, Y: 5, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion})
	m.Update(tea.MouseMsg{X: x + 6, Y: 5, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	if g := m.layout(); g.lw != ly.lw+6 {
		t.Fatalf("drag: lw %d, want %d", g.lw, ly.lw+6)
	}
	ly = m.layout()
	x = ly.lw + 2 + ly.rw
	m.Update(tea.MouseMsg{X: x, Y: 5, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m.Update(tea.MouseMsg{X: x - 4, Y: 5, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion})
	m.Update(tea.MouseMsg{X: x - 4, Y: 5, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	if g := m.layout(); g.dw != ly.dw+4 {
		t.Fatalf("drag details: dw %d, want %d", g.dw, ly.dw+4)
	}
}

func TestResizeHeightKeys(t *testing.T) {
	m := resizeModel(t, 100)
	auto := m.layout()
	if auto.side {
		t.Fatal("expected details under the log")
	}
	m.focus = focusLog
	m.key(">")
	if g := m.layout(); g.logH != auto.logH+resizeStep || g.logH+1+g.detH != g.h {
		t.Fatalf("log grow: %+v, was %+v", g, auto)
	}
	m.key("<")
	m.key("<")
	if g := m.layout(); g.logH != auto.logH-resizeStep {
		t.Fatalf("log shrink: %+v", g)
	}
	m.key("=")
	m.focus = focusFiles
	m.key(">")
	if g := m.layout(); g.detH != auto.detH+resizeStep {
		t.Fatalf("details grow: %+v, was %+v", g, auto)
	}
	m.key("=")
	if g := m.layout(); !reflect.DeepEqual(g, auto) {
		t.Fatalf("reset: %+v, want %+v", g, auto)
	}
	m.focus = focusBranches // still widths
	m.key(">")
	if g := m.layout(); g.lw != auto.lw+resizeStep || g.logH != auto.logH {
		t.Fatalf("branches: %+v", g)
	}
}

func TestResizeHeightMinimumsAndReclamp(t *testing.T) {
	m := resizeModel(t, 100)
	m.focus = focusLog
	for i := 0; i < 100; i++ {
		m.key("<")
	}
	if g := m.layout(); g.logH != minLogH {
		t.Fatalf("log min: %d", g.logH)
	}
	for i := 0; i < 100; i++ {
		m.key(">")
	}
	if g := m.layout(); g.detH != minDetH {
		t.Fatalf("details min: %d", g.detH)
	}
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 16}) // re-clamped, nothing negative
	if g := m.layout(); g.logH < minLogH || g.detH < minDetH || g.logH+1+g.detH != g.h {
		t.Fatalf("after resize: %+v", g)
	}
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 8}) // too short for the minimums: automatic split
	if g := m.layout(); g.logH < 1 || g.logH+1+g.detH != g.h {
		t.Fatalf("tiny: %+v", g)
	}
}

func TestResizeHeightByDrag(t *testing.T) {
	m := resizeModel(t, 100)
	ly := m.layout()
	y := ly.logH + 1 // screen row of the horizontal border
	x := ly.lw + 5
	m.Update(tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m.Update(tea.MouseMsg{X: x, Y: y + 3, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion})
	m.Update(tea.MouseMsg{X: x, Y: y + 3, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	if g := m.layout(); g.logH != ly.logH+3 || m.drag != 0 {
		t.Fatalf("drag: logH %d, want %d", g.logH, ly.logH+3)
	}
	// a press elsewhere does not start a drag
	m.Update(tea.MouseMsg{X: x, Y: 2, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	if m.drag != 0 {
		t.Fatal("drag started off the border")
	}
	// dragging far up stops at the minimum
	y = m.layout().logH + 1
	m.Update(tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m.Update(tea.MouseMsg{X: x, Y: 1, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion})
	m.Update(tea.MouseMsg{X: x, Y: 1, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	if g := m.layout(); g.logH != minLogH {
		t.Fatalf("drag up: %d", g.logH)
	}
}

func TestShowNarrow(t *testing.T) {
	if os.Getenv("TGIT_SHOW") == "" {
		t.Skip()
	}
	m := resizeModel(t, 100)
	m.focus = focusLog
	m.key(">")
	m.key(">")
	fmt.Println(m.View())
}

func mouseDrag(m *model, x0, y0, x1, y1 int) {
	m.Update(tea.MouseMsg{X: x0, Y: y0, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m.Update(tea.MouseMsg{X: x1, Y: y1, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion})
	m.Update(tea.MouseMsg{X: x1, Y: y1, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
}

func sizedModel(t *testing.T, w, h int) *model {
	m := readyModel(t, testRepo(t))
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return m
}

func TestResizeDiffSplitKeys(t *testing.T) {
	m := sizedModel(t, 160, 45)
	auto := m.layout()
	if !auto.side || auto.logH != auto.h*2/5 || auto.logH+1+auto.diffH != auto.h {
		t.Fatalf("auto layout %+v", auto)
	}
	m.focus = focusDiff
	m.key(">") // the diff grows, the row above shrinks
	if g := m.layout(); g.diffH != auto.diffH+resizeStep || g.logH != auto.logH-resizeStep {
		t.Fatalf("diff grow: %+v, was %+v", g, auto)
	}
	m.key("<")
	m.key("<")
	if g := m.layout(); g.diffH != auto.diffH-resizeStep {
		t.Fatalf("diff shrink: %+v", g)
	}
	for i := 0; i < 100; i++ {
		m.key(">")
	}
	if g := m.layout(); g.logH != minTopH || g.logH+1+g.diffH != g.h {
		t.Fatalf("top minimum: %+v", g)
	}
	for i := 0; i < 100; i++ {
		m.key("<")
	}
	if g := m.layout(); g.diffH != minDiffH || g.logH+1+g.diffH != g.h {
		t.Fatalf("diff minimum: %+v", g)
	}
	m.key("=")
	if g := m.layout(); !reflect.DeepEqual(g, auto) {
		t.Fatalf("reset: %+v, want %+v", g, auto)
	}
	// the widths still work with the diff under them
	m.focus = focusBranches
	m.key(">")
	if g := m.layout(); g.lw != auto.lw+resizeStep || g.logH != auto.logH {
		t.Fatalf("branches: %+v", g)
	}
}

func TestResizeDiffSplitByDrag(t *testing.T) {
	m := sizedModel(t, 160, 45)
	ly := m.layout()
	y := ly.logH + 1 // the row of the border between the top row and the diff
	mouseDrag(m, 70, y, 70, y+4)
	if g := m.layout(); g.logH != ly.logH+4 || m.drag != 0 {
		t.Fatalf("drag down: %+v", g)
	}
	y = m.layout().logH + 1
	mouseDrag(m, 3, y, 3, 1) // on the branches' side of the border: far up stops at the minimum
	if g := m.layout(); g.logH != minTopH {
		t.Fatalf("drag up: %d", g.logH)
	}
	y = m.layout().logH + 1
	mouseDrag(m, 3, y, 3, 200)
	if g := m.layout(); g.diffH != minDiffH {
		t.Fatalf("drag down far: %+v", g)
	}
	// the vertical borders still drag in the top row, and not below it
	m.key("=")
	ly = m.layout()
	mouseDrag(m, ly.lw+1, 3, ly.lw+7, 3)
	if g := m.layout(); g.lw != ly.lw+6 {
		t.Fatalf("branches border: %+v", g)
	}
	before := m.layout()
	m.Update(tea.MouseMsg{X: before.lw + 1, Y: before.logH + 4, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	if m.drag != 0 {
		t.Error("a drag started on the diff")
	}
}

func TestResizeInfoFilesSplit(t *testing.T) {
	for _, c := range []struct {
		w, h int
		side bool
	}{{160, 45, true}, {100, 40, false}} {
		m := sizedModel(t, c.w, c.h)
		auto := m.layout()
		total := auto.infoH + 1 + auto.filesH
		if auto.side != c.side || auto.infoH < minInfoH || auto.filesH < minFilesH || total != map[bool]int{true: auto.logH, false: auto.detH}[c.side] {
			t.Fatalf("%dx%d auto: %+v", c.w, c.h, auto)
		}
		// + grows the files at the cost of the info, - the other way
		m.focus = focusFiles
		m.key("+")
		if g := m.layout(); g.filesH != auto.filesH+resizeStep || g.infoH != auto.infoH-resizeStep {
			t.Fatalf("%dx%d +: %+v, was %+v", c.w, c.h, g, auto)
		}
		m.key("=")
		m.key("-")
		if g := m.layout(); g.infoH != auto.infoH+resizeStep || g.filesH+1+g.infoH != total {
			t.Fatalf("%dx%d -: %+v", c.w, c.h, g)
		}
		for i := 0; i < 50; i++ {
			m.key("-")
		}
		if g := m.layout(); g.filesH != minFilesH || g.infoH+1+g.filesH != total {
			t.Fatalf("%dx%d files minimum: %+v", c.w, c.h, g)
		}
		for i := 0; i < 50; i++ {
			m.key("+")
		}
		if g := m.layout(); g.infoH != minInfoH || g.infoH+1+g.filesH != total {
			t.Fatalf("%dx%d info minimum: %+v", c.w, c.h, g)
		}
		m.key("=")
		if g := m.layout(); !reflect.DeepEqual(g, auto) {
			t.Fatalf("%dx%d reset: %+v", c.w, c.h, g)
		}
		// drag the divider between info and files
		y := auto.infoY + auto.infoH
		x := auto.commitX + 3
		mouseDrag(m, x, y, x, y+2)
		if g := m.layout(); g.infoH != auto.infoH+2 || g.infoH+1+g.filesH != total {
			t.Fatalf("%dx%d drag: %+v", c.w, c.h, g)
		}
		y = m.layout().infoY + m.layout().infoH
		mouseDrag(m, x, y, x, 0) // far up: the info keeps its minimum
		if g := m.layout(); g.infoH != minInfoH {
			t.Fatalf("%dx%d drag up: %+v", c.w, c.h, g)
		}
		// a terminal resize keeps both halves usable
		m.key("=")
		m.key("+")
		for _, h := range []int{40, 24, 16, 10, 8} {
			m.Update(tea.WindowSizeMsg{Width: c.w, Height: h})
			g := m.layout()
			for _, p := range g.panes {
				if p.w <= 0 || p.h <= 0 {
					t.Errorf("%dx%d: pane %+v", c.w, h, p)
				}
			}
			if g.infoH > 0 && (g.infoH < minInfoH || g.filesH < minFilesH) {
				t.Errorf("%dx%d: info %d files %d", c.w, h, g.infoH, g.filesH)
			}
			_ = m.View()
		}
	}
}

func TestZoomHasNothingToDrag(t *testing.T) {
	m := sizedModel(t, 160, 45)
	m.key("z")
	ly := m.layout()
	for _, p := range [][2]int{{ly.lw + 1, 3}, {5, ly.logH + 1}, {ly.commitX + 3, ly.infoY + ly.infoH}} {
		m.Update(tea.MouseMsg{X: p[0], Y: p[1], Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
		if m.drag != 0 {
			t.Errorf("a drag started at %v while zoomed", p)
		}
	}
	m.Update(tea.MouseMsg{X: 20, Y: 20, Button: tea.MouseButtonWheelDown})
}
