package main

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func sampleFiles() []FileChange {
	return []FileChange{
		{Status: "M", Path: "README.md"},
		{Status: "A", Path: "src/main/java/App.java"},
		{Status: "M", Path: "src/main/java/util/Strings.java"},
		{Status: "R", Path: "src/test/New.java", Old: "src/test/Old.java"},
		{Status: "D", Path: "docs/gone.md"},
	}
}

func treeText(t *fileTree) string {
	var out []string
	for _, l := range t.lines(60, 100, true) {
		out = append(out, ansi.Strip(l))
	}
	return strings.Join(out, "\n")
}

func TestFileTree(t *testing.T) {
	ft := newFileTree()
	ft.set([]fileGroup{{kind: diffCommit, files: sampleFiles()}})
	got := treeText(ft)
	for _, s := range []string{"▾ docs", "D gone.md", "▾ src", "  ▾ main/java", "A App.java", "    ▾ util", "  ▾ test", "R New.java ← src/test/Old.java", "M README.md"} {
		if !strings.Contains(got, s) {
			t.Errorf("no %q in:\n%s", s, got)
		}
	}
	// folders come first, files after, by name
	if strings.Index(got, "docs") > strings.Index(got, "src") || strings.Index(got, "src") > strings.Index(got, "README") {
		t.Errorf("order:\n%s", got)
	}
	// the cursor starts on the first file
	if f := ft.currentFile(); f == nil || f.file.Path != "docs/gone.md" {
		t.Fatalf("cursor on %+v", ft.current())
	}
}

func TestFileTreeNavigation(t *testing.T) {
	ft := newFileTree()
	ft.set([]fileGroup{{kind: diffCommit, files: sampleFiles()}})
	var seen []string
	for {
		seen = append(seen, ft.currentFile().file.Path)
		if !ft.step(1) {
			break
		}
	}
	if len(seen) != 5 || seen[4] != "README.md" {
		t.Errorf("next file visited %v", seen)
	}
	if ft.step(1) || !ft.step(-1) || ft.currentFile().file.Path != "src/test/New.java" {
		t.Errorf("previous file: %+v", ft.current())
	}
	// close a folder: the files in it are skipped by the rows, but n/p opens it again
	ft.moveTo("d:0:docs")
	if !ft.left() || len(ft.rows) != 9 {
		t.Errorf("close: %d rows", len(ft.rows))
	}
	if !ft.step(1) || ft.currentFile().file.Path != "docs/gone.md" {
		t.Errorf("step from a closed folder: %+v", ft.current())
	}
	if strings.Contains(treeText(ft), "▸") {
		t.Error("the folder stayed closed")
	}
	// left on a file goes to the folder, left on an open top folder closes it, on a closed one: nowhere
	if !ft.left() || ft.current().kind != fnFolder {
		t.Errorf("left from a file: %+v", ft.current())
	}
	if !ft.left() || ft.left() {
		t.Error("left on a closed top folder should fail")
	}
	ft.right()
	ft.right()
	if ft.currentFile() == nil {
		t.Error("right twice should open and enter the folder")
	}
}

func TestFileTreeGroups(t *testing.T) {
	ft := newFileTree()
	groups := []fileGroup{
		{name: "Staged", kind: diffStaged, files: []FileChange{{Status: "M", Path: "a.go"}}},
		{name: "Unstaged", kind: diffUnstaged, files: []FileChange{{Status: "M", Path: "a.go"}, {Status: "D", Path: "x/b.go"}}},
		{name: "Untracked", kind: diffUntracked, files: []FileChange{{Status: "?", Path: "n.txt"}}},
	}
	ft.set(groups)
	got := treeText(ft)
	for _, s := range []string{"▾ Staged (1)", "▾ Unstaged (2)", "▾ Untracked (1)", "? n.txt"} {
		if !strings.Contains(got, s) {
			t.Errorf("no %q in:\n%s", s, got)
		}
	}
	// a.go is in two groups: two nodes, each knows its group
	var kinds []diffKind
	for _, f := range ft.all {
		if f.file != nil && f.file.Path == "a.go" {
			kinds = append(kinds, f.dk)
		}
	}
	if len(kinds) != 2 || kinds[0] != diffStaged || kinds[1] != diffUnstaged {
		t.Errorf("a.go groups %v", kinds)
	}
	// closing a group hides its files; the cursor survives a rebuild
	ft.moveTo("f:" + "2:x/b.go")
	ft.set(groups)
	if f := ft.currentFile(); f == nil || f.file.Path != "x/b.go" {
		t.Errorf("cursor after rebuild: %+v", ft.current())
	}
	ft.moveTo("g:1")
	ft.toggle()
	if strings.Contains(treeText(ft), "a.go") && strings.Count(treeText(ft), "a.go") != 1 {
		t.Errorf("closed group still shows its files:\n%s", treeText(ft))
	}
}
