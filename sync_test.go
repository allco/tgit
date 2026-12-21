package main

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestSnapshot(t *testing.T) {
	dir := filesRepo(t)
	a, err := takeSnapshot(dir)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := takeSnapshot(dir); a != b {
		t.Fatal("an unchanged repository gave another snapshot")
	}
	write(t, dir, "new.txt", "x\n")
	b, _ := takeSnapshot(dir)
	if b.refs != a.refs || b.tree == a.tree {
		t.Errorf("an untracked file: refs same %v, tree same %v", b.refs == a.refs, b.tree == a.tree)
	}
	write(t, dir, "new.txt", "xyz\n") // edited again: same status line
	if c, _ := takeSnapshot(dir); c.tree == b.tree {
		t.Error("an edit of an already changed file went unnoticed")
	}
	run(t, dir, "branch", "topic")
	if c, _ := takeSnapshot(dir); c.refs == a.refs {
		t.Error("a new branch went unnoticed")
	}
	run(t, dir, "checkout", "-q", "topic")
	d, _ := takeSnapshot(dir)
	run(t, dir, "checkout", "-q", "main")
	if e, _ := takeSnapshot(dir); e.refs == d.refs {
		t.Error("a checkout went unnoticed")
	}
}

// syncOnce runs one check, as the tick would, and what follows from it.
func syncOnce(m *model) {
	_, cmd := m.Update(syncTickMsg{})
	drive(m, cmd)
}

func logSubjects(m *model) []string {
	var s []string
	for _, c := range m.log.commits {
		s = append(s, c.Subject)
	}
	return s
}

func TestSyncPicksUpOutsideChanges(t *testing.T) {
	dir := testRepo(t)
	m := readyModel(t, dir)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 45})
	n := len(m.log.commits)
	syncOnce(m)
	if m.sync.checks != 0 || m.sync.updates != 0 {
		t.Fatalf("an unchanged repository reloaded: %+v", m.sync)
	}
	run(t, dir, "branch", "fresh/branch")
	commit(t, dir, "outside commit")
	write(t, dir, "scratch.txt", "x\n")
	syncOnce(m)
	if m.sync.checks != 1 {
		t.Fatalf("checks %d", m.sync.checks)
	}
	if len(m.log.commits) != n+1 || m.log.commits[0].Subject != "outside commit" {
		t.Errorf("log: %v", logSubjects(m))
	}
	if !m.tree.moveTo("ref:refs/heads/fresh/branch") {
		t.Error("the new branch is not in the tree")
	}
	if !m.log.wipRow() || len(m.status.Untracked) != 1 {
		t.Errorf("uncommitted row: %+v", m.status)
	}
	// a file edit only refreshes the work tree
	write(t, dir, "scratch.txt", "xyz\n")
	write(t, dir, "other.txt", "y\n")
	syncOnce(m)
	if m.sync.checks != 1 || m.sync.updates != 1 || len(m.status.Untracked) != 2 {
		t.Errorf("sync %+v status %+v", m.sync, m.status)
	}
	// stage: still the same files, now staged
	run(t, dir, "add", "other.txt")
	syncOnce(m)
	if m.sync.updates != 2 || len(m.status.Staged) != 1 {
		t.Errorf("sync %+v status %+v", m.sync, m.status)
	}
	syncOnce(m)
	if m.sync.updates != 2 {
		t.Error("an unchanged work tree refreshed again")
	}
}

func TestSyncKeepsSelectionAndScroll(t *testing.T) {
	dir := testRepo(t)
	m := readyModel(t, dir)
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 12})
	m.focus = focusLog
	m.key("down")
	m.key("down")
	m.key("down")
	m.View()
	hash, cur, off := m.log.current().Hash, m.log.cursor, m.log.offset
	commit(t, dir, "outside one")
	commit(t, dir, "outside two")
	syncOnce(m)
	m.View()
	if c := m.log.current(); c == nil || c.Hash != hash {
		t.Fatalf("selection moved: %+v", c)
	}
	if m.log.cursor != cur+2 || m.log.offset < off {
		t.Errorf("cursor %d -> %d, offset %d -> %d", cur, m.log.cursor, off, m.log.offset)
	}
	if m.log.commits[0].Subject != "outside two" {
		t.Errorf("log: %v", logSubjects(m))
	}
}

func TestSyncSkips(t *testing.T) {
	dir := testRepo(t)
	m := readyModel(t, dir)
	commit(t, dir, "outside")
	// a filter box is being edited: no check at all
	m.logF.editing = true
	if _, cmd := m.Update(syncTickMsg{}); cmd != nil || m.sync.busy {
		t.Error("a check started while a filter was edited")
	}
	m.logF.editing = false
	// a check is running: no second one
	_, cmd := m.Update(syncTickMsg{})
	if cmd == nil || !m.sync.busy {
		t.Fatal("no check")
	}
	if _, second := m.Update(syncTickMsg{}); second != nil {
		t.Error("a second check started while one was running")
	}
	// its result arrives while a filter is edited: ignored, and retried
	m.logF.editing = true
	m.Update(cmd())
	if m.sync.checks != 0 || m.sync.busy {
		t.Errorf("applied while editing: %+v", m.sync)
	}
	m.logF.editing = false
	syncOnce(m)
	if m.sync.checks != 1 || m.log.commits[0].Subject != "outside" {
		t.Errorf("after editing: %+v %v", m.sync, logSubjects(m))
	}
}

func TestSyncFocus(t *testing.T) {
	dir := testRepo(t)
	m := readyModel(t, dir)
	m.Update(tea.BlurMsg{})
	commit(t, dir, "while away")
	if _, cmd := m.Update(syncTickMsg{}); cmd != nil {
		t.Error("checked while unfocused")
	}
	_, cmd := m.Update(tea.FocusMsg{})
	drive(m, cmd)
	if m.sync.checks != 1 || m.log.commits[0].Subject != "while away" {
		t.Errorf("after focus: %+v %v", m.sync, logSubjects(m))
	}
}
