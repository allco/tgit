package main

import "testing"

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
