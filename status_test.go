package main

import (
	"strings"
	"testing"
)

func TestParseStatus(t *testing.T) {
	out := "M  staged.go\x00 M both.go\x00MM both2.go\x00R  new.go\x00old.go\x00 D gone.go\x00?? new/file.txt\x00UU conflict.go\x00!! ignored\x00A  added.go\x00"
	st := parseStatus(out)
	got := func(l []FileChange) string {
		var s []string
		for _, f := range l {
			e := f.Status + ":" + f.Path
			if f.Old != "" {
				e += "<" + f.Old
			}
			s = append(s, e)
		}
		return strings.Join(s, " ")
	}
	if g := got(st.Staged); g != "A:added.go M:both2.go R:new.go<old.go M:staged.go" {
		t.Errorf("staged %q", g)
	}
	if g := got(st.Unstaged); g != "M:both.go M:both2.go U:conflict.go D:gone.go" {
		t.Errorf("unstaged %q", g)
	}
	if g := got(st.Untracked); g != "?:new/file.txt" {
		t.Errorf("untracked %q", g)
	}
	// both2.go is in two lists but counts once; ignored files don't count.
	if n := st.Count(); n != 8 {
		t.Errorf("count %d", n)
	}
	if !parseStatus("").empty() {
		t.Error("an empty status isn't empty")
	}
}

// dirtyRepo is filesRepo with every kind of uncommitted change.
func dirtyRepo(t *testing.T) string {
	t.Helper()
	dir := filesRepo(t)
	write(t, dir, "change.txt", "three\n")         // unstaged
	write(t, dir, "docs/added.md", "# hi\nmore\n") // staged, then changed again: both
	run(t, dir, "add", "docs/added.md")
	write(t, dir, "docs/added.md", "# hi\nmore\neven more\n")
	write(t, dir, "src/staged.go", "package main\n") // staged new file
	run(t, dir, "add", "src/staged.go")
	run(t, dir, "mv", "src/new.go", "src/renamed.go") // staged rename
	write(t, dir, "notes/todo.txt", "a\nb")           // untracked, no newline at the end
	write(t, dir, "blob.bin", "a\x00b")               // untracked binary
	return dir
}

func TestLoadStatus(t *testing.T) {
	dir := dirtyRepo(t)
	st, err := loadStatus(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Untracked) != 2 || st.Untracked[1].Path != "notes/todo.txt" { // not as a folder
		t.Errorf("untracked %+v", st.Untracked)
	}
	var renamed bool
	for _, f := range st.Staged {
		renamed = renamed || (f.Status == "R" && f.Old == "src/new.go" && f.Path == "src/renamed.go")
	}
	if !renamed {
		t.Errorf("staged %+v", st.Staged)
	}
	if len(st.Unstaged) != 2 { // change.txt and docs/added.md
		t.Errorf("unstaged %+v", st.Unstaged)
	}
}

func diffText(t *testing.T, dir string, r diffReq) *diffResult {
	t.Helper()
	res, err := loadFileDiff(dir, r)
	if err != nil {
		t.Fatalf("%+v: %v", r, err)
	}
	return res
}

func TestFileDiffs(t *testing.T) {
	dir := dirtyRepo(t)
	head := strings.TrimSpace(run(t, dir, "rev-parse", "HEAD"))
	text := func(r diffReq) string { return strings.Join(diffText(t, dir, r).Lines, "\n") }

	if d := text(diffReq{kind: diffCommit, hash: head, path: "change.txt"}); !strings.Contains(d, "-one") || !strings.Contains(d, "+two") {
		t.Errorf("commit diff:\n%s", d)
	}
	// a rename in a commit needs both paths to be seen as one
	if d := text(diffReq{kind: diffCommit, hash: head, path: "src/new.go", old: "src/old.go"}); !strings.Contains(d, "rename from src/old.go") {
		t.Errorf("rename diff:\n%s", d)
	}
	if d := text(diffReq{kind: diffCommit, hash: head, path: "gone.txt"}); !strings.Contains(d, "-bye") {
		t.Errorf("deleted:\n%s", d)
	}
	if d := text(diffReq{kind: diffUnstaged, path: "change.txt"}); !strings.Contains(d, "-two") || !strings.Contains(d, "+three") {
		t.Errorf("unstaged:\n%s", d)
	}
	// docs/added.md is in both: the staged diff adds "more", the unstaged one "even more"
	s, u := text(diffReq{kind: diffStaged, path: "docs/added.md"}), text(diffReq{kind: diffUnstaged, path: "docs/added.md"})
	if !strings.Contains(s, "+more") || strings.Contains(s, "even more") || !strings.Contains(u, "+even more") {
		t.Errorf("both:\nstaged:\n%s\nunstaged:\n%s", s, u)
	}
	if d := text(diffReq{kind: diffStaged, path: "src/renamed.go", old: "src/new.go"}); !strings.Contains(d, "rename to src/renamed.go") {
		t.Errorf("staged rename:\n%s", d)
	}
	d := text(diffReq{kind: diffUntracked, path: "notes/todo.txt"})
	for _, w := range []string{"+++ b/notes/todo.txt", "@@ -0,0 +1,2 @@", "+a", "+b", "No newline"} {
		if !strings.Contains(d, w) {
			t.Errorf("untracked has no %q:\n%s", w, d)
		}
	}
	if r := diffText(t, dir, diffReq{kind: diffUntracked, path: "blob.bin"}); !r.Binary || r.Lines[len(r.Lines)-1] != binaryNote {
		t.Errorf("untracked binary: %+v", r)
	}
	// a tracked binary file
	write(t, dir, "img.bin", "x\x00y")
	run(t, dir, "add", "img.bin")
	if r := diffText(t, dir, diffReq{kind: diffStaged, path: "img.bin"}); !r.Binary || r.Lines[len(r.Lines)-1] != binaryNote {
		t.Errorf("staged binary: %+v", r)
	}
	if _, err := loadFileDiff(dir, diffReq{kind: diffUntracked, path: "missing"}); err == nil {
		t.Error("no error for a missing file")
	}
}

func TestBigDiffIsCapped(t *testing.T) {
	dir := t.TempDir()
	run(t, dir, "init", "-q", "-b", "main")
	commit(t, dir, "empty")
	write(t, dir, "big.txt", strings.Repeat("a line of text in a big file\n", diffCap/20))
	r := diffText(t, dir, diffReq{kind: diffUntracked, path: "big.txt"})
	if !r.Truncated || len(r.Lines) > diffMaxLines+10 {
		t.Errorf("untracked: truncated %v, %d lines", r.Truncated, len(r.Lines))
	}
	run(t, dir, "add", "big.txt")
	r = diffText(t, dir, diffReq{kind: diffStaged, path: "big.txt"})
	if !r.Truncated || len(r.Lines) > diffMaxLines+10 {
		t.Errorf("staged: truncated %v, %d lines", r.Truncated, len(r.Lines))
	}
}

func TestDiffTextIsCleaned(t *testing.T) {
	r := parseDiff("+a\x1b[31mred\r\n+tab\there\xff\n", false)
	for _, l := range r.Lines {
		if strings.ContainsAny(l, "\x1b\r\t") || strings.Contains(l, "\xff") {
			t.Errorf("not clean: %q", l)
		}
	}
}
