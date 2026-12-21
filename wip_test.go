package main

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func wipModel(t *testing.T, dir string, w, h int) *model {
	t.Helper()
	m := readyModel(t, dir)
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return m
}

func TestWipRowOnHead(t *testing.T) {
	m := wipModel(t, dirtyRepo(t), 160, 70)
	l := &m.log
	if !l.wipRow() || l.cursor != 0 || !l.onWip() || l.current() != nil {
		t.Fatalf("no wip row: %+v cursor %d", l.wip, l.cursor)
	}
	if l.n() != len(l.commits)+1 || l.at(0) != -1 || l.at(1) != 0 {
		t.Errorf("rows: n %d at(0) %d at(1) %d", l.n(), l.at(0), l.at(1))
	}
	loadSelected(t, m)
	d := m.det.d
	if d.Wip == nil || d.Branch != "main" {
		t.Fatalf("details %+v", d)
	}
	v := ansi.Strip(m.View())
	for _, s := range []string{"◌", "Uncommitted changes (6 files)", "on branch main", "3 staged", "2 unstaged", "2 untracked",
		"▾ Staged (3)", "▾ Unstaged (2)", "▾ Untracked (2)", "Files (6)"} {
		if !strings.Contains(v, s) {
			t.Errorf("no %q in:\n%s", s, v)
		}
	}
	// the real commits follow: the cursor moves down onto the top commit, which has its own details
	m.focus = focusLog
	m.key("down")
	loadSelected(t, m)
	if m.det.d.Wip != nil || m.det.d.Message != "Rework files\n\nA body that explains why.\nSecond line." {
		t.Errorf("details of the top commit: %+v", m.det.d)
	}
	m.key("up")
	if !m.log.onWip() {
		t.Error("up from the first commit isn't the wip row")
	}
	m.Update(nil)
	if m.det.d == nil || m.det.d.Wip == nil {
		t.Error("details of the wip row not shown")
	}
	m.key("g")
	m.key("G")
	if m.log.cursor != m.log.n()-1 || m.log.current() == nil {
		t.Errorf("G -> %d of %d", m.log.cursor, m.log.n())
	}
}

func wipDiff(t *testing.T, m *model, group diffKind, path string) string {
	t.Helper()
	if !m.files.moveTo("f:" + string(rune('0'+group)) + ":" + path) {
		t.Fatalf("no file %s in group %d", path, group)
	}
	loadDiffNow(t, m)
	return strings.Join(m.diff.res.Lines, "\n")
}

func TestWipDiffs(t *testing.T) {
	m := wipModel(t, dirtyRepo(t), 160, 45)
	loadSelected(t, m)
	for _, c := range []struct {
		group diffKind
		path  string
		want  []string
	}{
		{diffStaged, "docs/added.md", []string{"+more"}},
		{diffUnstaged, "docs/added.md", []string{"+even more"}},
		{diffUnstaged, "change.txt", []string{"-two", "+three"}},
		{diffStaged, "src/renamed.go", []string{"rename to src/renamed.go"}},
		{diffUntracked, "notes/todo.txt", []string{"+a", "+b"}},
		{diffUntracked, "blob.bin", []string{binaryNote}},
	} {
		d := wipDiff(t, m, c.group, c.path)
		for _, w := range c.want {
			if !strings.Contains(d, w) {
				t.Errorf("group %d %s: no %q in\n%s", c.group, c.path, w, d)
			}
		}
	}
	// the title tells which file
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Diff: blob.bin") || !strings.Contains(v, binaryNote) {
		t.Errorf("view:\n%s", v)
	}
}

func TestWipHiddenElsewhere(t *testing.T) {
	dir := dirtyRepo(t)
	run(t, dir, "branch", "other", "HEAD~1")
	m := wipModel(t, dir, 160, 45)
	if !m.log.wipRow() {
		t.Fatal("no wip row on HEAD")
	}
	// the checked-out branch shows it too, another branch or a tag doesn't
	selectNode(t, m, "ref:refs/heads/main")
	if !m.log.wipRow() {
		t.Error("no wip row on the checked-out branch")
	}
	selectNode(t, m, "ref:refs/heads/other")
	if m.log.wipRow() || m.log.n() != len(m.log.commits) || m.log.current() == nil {
		t.Error("wip row on another branch")
	}
	m.Update(nil)
	if m.det.d != nil && m.det.d.Wip != nil {
		t.Error("wip details on another branch")
	}
	selectNode(t, m, "head")
	if !m.log.wipRow() || !m.log.onWip() {
		t.Error("no wip row back on HEAD")
	}
}

func TestWipHiddenWhenClean(t *testing.T) {
	m := wipModel(t, filesRepo(t), 160, 45)
	if m.log.wipRow() || m.log.n() != len(m.log.commits) || m.log.onWip() {
		t.Error("wip row in a clean work tree")
	}
	if strings.Contains(ansi.Strip(m.View()), "Uncommitted") {
		t.Error("clean work tree shows uncommitted changes")
	}
}

func TestWipDetached(t *testing.T) {
	dir := filesRepo(t)
	run(t, dir, "checkout", "-q", "--detach", "HEAD~1")
	write(t, dir, "new.txt", "x\n")
	m := wipModel(t, dir, 160, 45)
	if !m.log.wipRow() || m.log.rev != "HEAD" {
		t.Fatalf("rev %q wip %v", m.log.rev, m.log.wip)
	}
	loadSelected(t, m)
	if v := ansi.Strip(m.View()); !strings.Contains(v, "HEAD detached at") {
		t.Errorf("no detached info:\n%s", v)
	}
}

func TestWipFilter(t *testing.T) {
	m := wipModel(t, dirtyRepo(t), 160, 45)
	m.focus = focusLog
	m.key("/")
	typeText(m, "first")
	if m.log.wipRow() || m.log.n() != 1 || m.log.current() == nil || m.log.current().Subject != "first" {
		t.Errorf("filter first: n %d wip %v", m.log.n(), m.log.wipRow())
	}
	m.key("esc")
	if !m.log.wipRow() {
		t.Error("the row didn't come back with the filter cleared")
	}
	m.key("/")
	typeText(m, "unc")
	if !m.log.wipRow() || m.log.n() != 1 || !m.log.onWip() {
		t.Errorf("filter unc: n %d", m.log.n())
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Uncommitted changes") || strings.Contains(v, "Rework files  ") {
		t.Errorf("view:\n%s", v)
	}
}

func TestWipRefresh(t *testing.T) {
	dir := filesRepo(t)
	m := wipModel(t, dir, 160, 45)
	m.focus = focusLog
	m.key("down") // the second commit
	loadSelected(t, m)
	hash := m.log.current().Hash
	// a file changes behind our back; focus comes back
	write(t, dir, "fresh.txt", "x\n")
	_, cmd := m.Update(tea.FocusMsg{})
	drive(m, cmd)
	if !m.log.wipRow() || m.log.current() == nil || m.log.current().Hash != hash {
		t.Errorf("the selection moved off its commit: cursor %d current %+v", m.log.cursor, m.log.current())
	}
	m.key("home")
	m.Update(nil)
	loadSelected(t, m)
	if m.det.d.Wip == nil || len(m.det.d.Wip.Untracked) != 1 {
		t.Fatalf("details %+v", m.det.d)
	}
	// and more changes: r reloads, and the wip details follow
	write(t, dir, "second.txt", "y\n")
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'r'}})
	drive(m, cmd)
	m.Update(nil)
	loadSelected(t, m)
	if !m.log.onWip() || len(m.det.d.Wip.Untracked) != 2 {
		t.Errorf("after r: cursor %d details %+v", m.log.cursor, m.det.d.Wip)
	}
	// the work tree is clean again: the row goes, the cursor lands on the top commit
	run(t, dir, "add", "-A")
	commit(t, dir, "third")
	_, cmd = m.Update(tea.FocusMsg{})
	drive(m, cmd)
	if m.log.wipRow() || m.log.cursor != 0 || m.log.current() == nil {
		t.Errorf("clean: wip %v cursor %d", m.log.wip, m.log.cursor)
	}
}

func TestWipStaleDiffIsReloaded(t *testing.T) {
	dir := dirtyRepo(t)
	m := wipModel(t, dir, 160, 45)
	loadSelected(t, m)
	d := wipDiff(t, m, diffUnstaged, "change.txt")
	if !strings.Contains(d, "+three") {
		t.Fatal(d)
	}
	write(t, dir, "change.txt", "four\n")
	_, cmd := m.Update(tea.FocusMsg{})
	drive(m, cmd)
	loadDiffNow(t, m)
	if d := strings.Join(m.diff.res.Lines, "\n"); !strings.Contains(d, "+four") {
		t.Errorf("stale diff:\n%s", d)
	}
}

func TestGoHead(t *testing.T) {
	dir := dirtyRepo(t)
	run(t, dir, "branch", "feature/a", "HEAD~1")
	run(t, dir, "tag", "v1.0", "HEAD~1")
	m := wipModel(t, dir, 160, 45)
	// wander off: another branch, a commit down the log, a filter in each box
	selectNode(t, m, "ref:refs/heads/feature/a")
	m.focus = focusLog
	m.key("down")
	m.key("down")
	m.treeF.text = "feature"
	m.logF.text = "a"
	m.filterChanged()
	m.focus = focusBranches
	drive(m, m.key("H"))
	if n := m.tree.current(); n == nil || n.path != "ref:refs/heads/main" || m.log.rev != "refs/heads/main" {
		t.Errorf("tree on %+v, log of %s", m.tree.current(), m.log.rev)
	}
	if m.treeF.text != "" || m.logF.text != "" || m.log.match != nil || m.tree.match != nil {
		t.Error("filters kept")
	}
	if !m.log.onWip() || m.log.cursor != 0 || m.focus != focusBranches {
		t.Errorf("cursor %d on wip %v, focus %d", m.log.cursor, m.log.onWip(), m.focus)
	}
	// already there, cursor further down: only the cursor goes back
	m.focus = focusLog
	m.key("end")
	gen := m.log.gen
	drive(m, m.key("H"))
	if m.log.gen != gen || m.log.cursor != 0 {
		t.Errorf("same log: gen %d -> %d, cursor %d", gen, m.log.gen, m.log.cursor)
	}
	// a clean tree: the top commit
	run(t, dir, "add", "-A")
	commit(t, dir, "everything")
	drive(m, m.key("r"))
	selectNode(t, m, "ref:refs/tags/v1.0")
	drive(m, m.key("H"))
	if m.log.wipRow() || m.log.cursor != 0 || m.log.current() == nil || m.log.current().Subject != "everything" {
		t.Errorf("clean: cursor %d current %+v", m.log.cursor, m.log.current())
	}
}

func TestGoHeadDetached(t *testing.T) {
	dir := filesRepo(t)
	run(t, dir, "checkout", "-q", "--detach", "HEAD~1")
	m := wipModel(t, dir, 160, 45)
	selectNode(t, m, "ref:refs/heads/main")
	drive(m, m.key("H"))
	if n := m.tree.current(); n == nil || n.kind != nodeHead || m.log.rev != "HEAD" || m.log.cursor != 0 {
		t.Errorf("tree on %+v, log of %s at %d", m.tree.current(), m.log.rev, m.log.cursor)
	}
	if m.log.current() == nil || m.log.current().Subject != "first" {
		t.Errorf("top commit %+v", m.log.current())
	}
}
