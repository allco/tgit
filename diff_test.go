package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// loadDiffNow loads the diff of the selected file, without the debounce.
func loadDiffNow(t *testing.T, m *model) {
	t.Helper()
	m.Update(nil) // syncs the details, the files and the diff
	_, cmd := m.Update(diffWantMsg{m.diff.gen})
	drive(m, cmd)
	if m.diff.res == nil {
		t.Fatalf("no diff; want %q err %v", m.diff.want, m.diff.err)
	}
}

func diffModel(t *testing.T, w, h int) *model {
	m := readyModel(t, filesRepo(t))
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	loadSelected(t, m)
	loadDiffNow(t, m)
	return m
}

func TestDiffPaneWide(t *testing.T) {
	m := diffModel(t, 160, 45)
	ly := m.layout()
	if !ly.side || ly.diffW != 158 || ly.logH+1+ly.diffH != ly.h {
		t.Fatalf("layout %+v", ly)
	}
	v := ansi.Strip(m.View())
	for _, s := range []string{"Diff: docs/added.md", "+++ b/docs/added.md", "+# hi", "Files (4)", "Commit "} {
		if !strings.Contains(v, s) {
			t.Errorf("no %q in:\n%s", s, v)
		}
	}
	// The files tree drives the diff: the cursor moving to another file loads that one.
	m.focus = focusFiles
	for m.files.currentFile() == nil || m.files.currentFile().file.Path != "change.txt" {
		m.key("down")
	}
	loadDiffNow(t, m)
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Diff: change.txt") || !strings.Contains(v, "+two") || strings.Contains(v, "+# hi") {
		t.Errorf("diff of change.txt:\n%s", v)
	}
	// Back to the first file: served from the cache, with no load.
	for m.files.currentFile() == nil || m.files.currentFile().file.Path != "docs/added.md" {
		m.key("up")
	}
	if cmd := m.syncDiff(); cmd != nil || m.diff.res == nil || m.diff.loading {
		t.Errorf("not served from the cache: %+v", m.diff)
	}
}

func TestTabOrderAndZoom(t *testing.T) {
	m := diffModel(t, 160, 45)
	var order []focusPane
	for i := 0; i < 5; i++ {
		order = append(order, m.focus)
		m.key("tab")
	}
	if want := []focusPane{focusBranches, focusLog, focusFiles, focusDiff, focusBranches}; len(order) != 5 || order[1] != want[1] || order[2] != want[2] || order[3] != want[3] || order[4] != want[4] {
		t.Fatalf("tab order %v", order)
	}
	m.focus = focusBranches
	m.key("shift+tab")
	if m.focus != focusDiff {
		t.Fatalf("shift+tab from the branches: %d", m.focus)
	}
	// z maximises the diff, from any side; leaving the diff (or z again) brings the rest back.
	m.focus = focusLog
	m.key("z")
	ly := m.layout()
	if !m.zoom || m.focus != focusDiff || len(ly.panes) != 1 || ly.diffH != ly.h || ly.diffW != 158 {
		t.Fatalf("zoom: %+v", ly)
	}
	if v := ansi.Strip(m.View()); strings.Contains(v, "Branches") || !strings.Contains(v, "Diff: docs/added.md") {
		t.Errorf("zoomed view:\n%s", v)
	}
	m.key("z")
	if m.zoom || len(m.layout().panes) < 4 {
		t.Error("z didn't bring the sides back")
	}
	m.key("z")
	m.key("tab")
	if m.zoom {
		t.Error("tab left the diff and kept the zoom")
	}
}

func TestNarrowTabs(t *testing.T) {
	m := diffModel(t, 100, 40)
	m.focus = focusFiles
	ly := m.layout()
	if ly.side || ly.infoH == 0 || ly.diffW != 0 {
		t.Fatalf("commit tab: %+v", ly)
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Files (4)") || strings.Contains(v, "Diff:") {
		t.Errorf("commit tab:\n%s", v)
	}
	m.key("enter") // on a file: the diff tab
	ly = m.layout()
	if m.focus != focusDiff || ly.diffW == 0 || ly.infoH != 0 || ly.logH+1+ly.diffH != ly.h {
		t.Fatalf("diff tab: focus %d %+v", m.focus, ly)
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Diff: docs/added.md") || strings.Contains(v, "Files (4)") || !strings.Contains(v, "+# hi") {
		t.Errorf("diff tab:\n%s", v)
	}
	m.key("esc")
	if m.focus != focusFiles || m.layout().diffW != 0 {
		t.Error("esc didn't go back to the commit tab")
	}
	// scrolling keys stay in the diff
	m.key("enter")
	m.key("end")
	if m.diff.offset != max(m.diff.rows-ly.diffH, 0) {
		t.Errorf("offset %d of %d rows in %d", m.diff.offset, m.diff.rows, ly.diffH)
	}
}

func TestTooSmallStillFalls(t *testing.T) {
	m := diffModel(t, 160, 45)
	m.Update(tea.WindowSizeMsg{Width: 39, Height: 20})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "window too small") {
		t.Errorf("no fallback:\n%s", v)
	}
	// A wide but short window lays out like a narrow one, with no negative sizes.
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 12})
	for _, p := range m.layout().panes {
		if p.w <= 0 || p.h <= 0 {
			t.Errorf("pane %+v", p)
		}
	}
	_ = m.View()
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 8})
	_ = m.View()
}

func TestBinaryAndTruncatedRows(t *testing.T) {
	v := buildRows(&diffResult{Lines: []string{"diff --git a/x b/x", "index 1..2", binaryNote}, Binary: true, Truncated: true}, 60, false)
	if len(v.rows) != 4 || v.rows[2].kind != rowNote || !strings.Contains(v.rows[3].text, "truncated") {
		t.Errorf("rows %+v", v.rows)
	}
}

func TestDiffColors(t *testing.T) {
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(termenv.Ascii)
	res := &diffResult{Lines: []string{"diff --git a/x b/x", "--- a/x", "+++ b/x", "@@ -1,2 +1,2 @@", " same", "-old", "+new", `\ No newline at end of file`}}
	v := buildRows(res, 30, false)
	rows := v.rows
	want := []rowKind{rowHeader, rowHeader, rowHeader, rowHunk, rowCtx, rowDel, rowAdd, rowNote}
	for i, r := range rows {
		if r.kind != want[i] {
			t.Errorf("row %d %q is kind %d, want %d", i, r.text, r.kind, want[i])
		}
	}
	add, del := styleRow(rows[6], 30, v.gw), styleRow(rows[5], 30, v.gw)
	if !strings.Contains(add, "38;5;120") || !strings.Contains(add, "48;5;22") || !strings.Contains(del, "38;5;217") || !strings.Contains(del, "48;5;52") {
		t.Errorf("add %q del %q", add, del)
	}
	if lipgloss.Width(add) != 30 || lipgloss.Width(del) != 30 { // the tint runs to the right edge
		t.Errorf("widths %d %d", lipgloss.Width(add), lipgloss.Width(del))
	}
	if h := styleRow(rows[3], 30, v.gw); !strings.Contains(h, "38;5;44") {
		t.Errorf("hunk %q", h)
	}
	if h := styleRow(rows[0], 30, v.gw); !strings.Contains(h, "38;5;241") {
		t.Errorf("header %q", h)
	}
	// "+++ b/x" is a header, not an addition: the lines before the first hunk are headers.
	if rows[2].kind != rowHeader {
		t.Error("+++ line taken for an addition")
	}
	// Clipped and wrapped rows keep whole escape sequences and the width.
	long := &diffResult{Lines: []string{"@@ -1 +1 @@", "+" + strings.Repeat("wide 漢字 text ", 12), "-" + strings.Repeat("x", 100)}}
	for _, wrap := range []bool{false, true} {
		for _, w := range []int{7, 20, 33} {
			bv := buildRows(long, w, wrap)
			for _, r := range bv.rows {
				s := styleRow(r, w, bv.gw)
				if lipgloss.Width(s) > w {
					t.Errorf("wrap %v w %d: row of %d cells: %q", wrap, w, lipgloss.Width(s), s)
				}
				// every escape sequence that starts also ends (m): strip leaves no ESC
				if strings.Contains(ansi.Strip(s), "\x1b") {
					t.Errorf("cut escape in %q", s)
				}
			}
		}
	}
	// wrapping: a long line becomes several rows of the same kind
	wr := buildRows(long, 20, true).rows
	if len(wr) < 8 || wr[1].kind != rowAdd || wr[2].kind != rowAdd || !wr[2].cont || wr[1].cont {
		t.Errorf("wrapped rows: %+v", wr)
	}
	if len(buildRows(long, 20, false).rows) != 3 {
		t.Error("rows without wrap")
	}
}

// hunksRepo has a commit that changes two files; one of them in two places far apart.
func hunksRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run(t, dir, "init", "-q", "-b", "main")
	var lines []string
	for i := 1; i <= 60; i++ {
		lines = append(lines, "line "+strings.Repeat("x", i%7)+" "+string(rune('a'+i%26)))
	}
	write(t, dir, "a.txt", strings.Join(lines, "\n")+"\n")
	write(t, dir, "b.txt", "b\n")
	run(t, dir, "add", "-A")
	commit(t, dir, "first")
	lines[2] = "changed near the top " + strings.Repeat("long ", 30)
	lines[50] = "changed near the end"
	write(t, dir, "a.txt", strings.Join(lines, "\n")+"\n")
	write(t, dir, "b.txt", "b2\n")
	run(t, dir, "add", "-A")
	commit(t, dir, "second")
	return dir
}

func TestDiffKeys(t *testing.T) {
	m := readyModel(t, hunksRepo(t))
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 30}) // a short diff pane
	loadSelected(t, m)
	loadDiffNow(t, m)
	m.focus = focusDiff
	ly := m.layout()
	v := m.diffView(ly.diffW)
	if m.diff.req.path != "a.txt" || len(v.hunks) != 2 {
		t.Fatalf("diff of %s with %d hunks", m.diff.req.path, len(v.hunks))
	}
	_ = m.View() // sets the number of rows
	if m.diff.rows <= ly.diffH {
		t.Fatalf("the diff (%d rows) fits in %d rows", m.diff.rows, ly.diffH)
	}
	// ] goes to the next hunk, [ back; at the ends they stay
	m.key("]")
	if m.diff.offset != v.hunks[0] {
		t.Errorf("] -> %d, hunks %v", m.diff.offset, v.hunks)
	}
	m.key("]")
	want := min(v.hunks[1], max(m.diff.rows-ly.diffH, 0))
	if m.diff.offset != want {
		t.Errorf("] again -> %d, want %d", m.diff.offset, want)
	}
	m.key("]")
	if m.diff.offset != want {
		t.Errorf("] past the last hunk moved to %d", m.diff.offset)
	}
	m.key("[")
	if m.diff.offset != v.hunks[0] {
		t.Errorf("[ -> %d", m.diff.offset)
	}
	m.key("[")
	m.key("g")
	if m.diff.offset != 0 {
		t.Errorf("g -> %d", m.diff.offset)
	}

	// w wraps the long line: more rows, and the same line stays at the top
	before := m.diff.rows
	m.key("w")
	_ = m.View()
	if !m.diff.wrap || m.diff.rows <= before || !strings.Contains(ansi.Strip(m.View()), "· wrap") {
		t.Errorf("wrap: %v, rows %d -> %d", m.diff.wrap, before, m.diff.rows)
	}
	m.key("w")
	_ = m.View()
	if m.diff.wrap || m.diff.rows != before {
		t.Errorf("unwrap: %v rows %d", m.diff.wrap, m.diff.rows)
	}
	m.key("w") // wrap on: it stays on for the next file
	m.key("end")
	m.key("w")
	_ = m.View()
	if m.diff.offset > max(m.diff.rows-ly.diffH, 0) {
		t.Errorf("offset %d after unwrap, %d rows", m.diff.offset, m.diff.rows)
	}
	m.key("w")

	// n and p go to the next and previous file, in the diff and in the tree
	m.key("n")
	loadDiffNow(t, m)
	if m.diff.req.path != "b.txt" || m.files.currentFile().file.Path != "b.txt" {
		t.Errorf("n: diff of %s, tree on %+v", m.diff.req.path, m.files.current())
	}
	if !m.diff.wrap {
		t.Error("wrap not kept for the next file")
	}
	m.key("n") // no next file: stays
	if m.files.currentFile().file.Path != "b.txt" {
		t.Error("n past the last file moved")
	}
	m.key("p")
	loadDiffNow(t, m)
	if m.diff.req.path != "a.txt" || m.diff.offset != 0 {
		t.Errorf("p: diff of %s at %d", m.diff.req.path, m.diff.offset)
	}
	// the same keys work from the tree
	m.focus = focusFiles
	m.key("n")
	if m.files.currentFile().file.Path != "b.txt" {
		t.Error("n in the tree")
	}
}

func TestHunkStart(t *testing.T) {
	for _, c := range []struct {
		in       string
		old, new int
		ok       bool
	}{
		{"@@ -1,3 +1,4 @@", 1, 1, true},
		{"@@ -12 +30,2 @@ func x()", 12, 30, true},
		{"@@ -0,0 +1,5 @@", 0, 1, true},
		{"@@ -5,2 +0,0 @@", 5, 0, true},
		{"@@@ -1 -1 +1 @@@", 0, 0, false},
		{"diff --git", 0, 0, false},
	} {
		o, n, ok := hunkStart(c.in)
		if o != c.old || n != c.new || ok != c.ok {
			t.Errorf("%q: %d %d %v", c.in, o, n, ok)
		}
	}
}

func TestLineNumbers(t *testing.T) {
	lines := []string{
		"diff --git a/old.txt b/new.txt", "similarity index 90%", "rename from old.txt", "rename to new.txt",
		"--- a/old.txt", "+++ b/new.txt",
		"@@ -1,3 +1,3 @@", " a", "-b", "+B", " c",
		"@@ -10,2 +10,3 @@ ctx", " x", "+y1", "+y2", " z",
		"@@ -20,2 +21,1 @@", "-gone1", "-gone2", `\ No newline at end of file`, "+last", `\ No newline at end of file`,
	}
	o, n := lineNumbers(lines)
	wantO := []int{0, 0, 0, 0, 0, 0, 0, 1, 2, 0, 3, 0, 10, 0, 0, 11, 0, 20, 21, 0, 0, 0}
	wantN := []int{0, 0, 0, 0, 0, 0, 0, 1, 0, 2, 3, 0, 10, 11, 12, 13, 0, 0, 0, 0, 21, 0}
	for i := range lines {
		if o[i] != wantO[i] || n[i] != wantN[i] {
			t.Errorf("line %d %q: old %d new %d, want %d %d", i, lines[i], o[i], n[i], wantO[i], wantN[i])
		}
	}
}

func TestGutterAlignedAndWrapped(t *testing.T) {
	res := &diffResult{Lines: []string{"diff --git a/x b/x", "--- a/x", "+++ b/x", "@@ -998,2 +998,2 @@", " same", "-old", "+" + strings.Repeat("w", 60)}}
	v := buildRows(res, 30, true)
	if v.gw != 3 {
		t.Fatalf("gw %d", v.gw)
	}
	var plain []string
	for _, r := range v.rows {
		s := ansi.Strip(styleRow(r, 30, v.gw))
		plain = append(plain, s)
		if lipgloss.Width(s) > 30 {
			t.Errorf("too wide: %q", s)
		}
	}
	if !strings.HasPrefix(plain[4], " 998 998  same") || !strings.HasPrefix(plain[5], " 999     -old") || !strings.HasPrefix(plain[6], "     999 +www") {
		t.Errorf("gutter:\n%s", strings.Join(plain, "\n"))
	}
	if !v.rows[7].cont || !strings.HasPrefix(plain[7], strings.Repeat(" ", v.gutterW())+"w") {
		t.Errorf("continuation row %q", plain[7])
	}
	// no numbers: only the margin
	b := buildRows(&diffResult{Lines: []string{"diff --git a/x b/x", binaryNote}}, 30, false)
	if b.gw != 0 || b.gutterW() != 1 {
		t.Errorf("binary gutter %d", b.gw)
	}
}

// changed is the +/- lines of a diff, without their file headers.
func changed(res *diffResult) []string {
	var out []string
	in := false
	for _, l := range res.Lines {
		if strings.HasPrefix(l, "@@") {
			in = true
		} else if in && (strings.HasPrefix(l, "+") || strings.HasPrefix(l, "-")) {
			out = append(out, l)
		}
	}
	return out
}

func TestWholeFileDiff(t *testing.T) {
	dir := hunksRepo(t)
	head := strings.TrimSpace(run(t, dir, "rev-parse", "HEAD"))
	req := diffReq{kind: diffCommit, hash: head, path: "a.txt"}
	few, err := loadFileDiff(dir, req)
	if err != nil {
		t.Fatal(err)
	}
	req.full = true
	all, err := loadFileDiff(dir, req)
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Lines) <= len(few.Lines) || strings.Join(changed(all), "\n") != strings.Join(changed(few), "\n") {
		t.Errorf("changes only %d lines, whole file %d", len(few.Lines), len(all.Lines))
	}
	if req.key() == (diffReq{kind: diffCommit, hash: head, path: "a.txt"}).key() {
		t.Error("both modes share a cache key")
	}
	// the whole file in one hunk, numbered from 1 to 60
	v := buildRows(all, 100, false)
	if len(v.hunks) != 1 || len(v.runs) != 2 {
		t.Errorf("hunks %v runs %v", v.hunks, v.runs)
	}
	last := v.rows[len(v.rows)-1]
	if last.new != 60 || last.old != 60 {
		t.Errorf("last row %+v", last)
	}
}

func TestWholeFileWorkTree(t *testing.T) {
	dir := hunksRepo(t)
	b, _ := os.ReadFile(filepath.Join(dir, "a.txt"))
	write(t, dir, "a.txt", strings.Replace(string(b), "line", "LINE", 1)) // unstaged
	write(t, dir, "b.txt", "b3\n")
	run(t, dir, "add", "b.txt")
	for _, k := range []diffKind{diffUnstaged, diffStaged} {
		p := "a.txt"
		if k == diffStaged {
			p = "b.txt"
		}
		few, _ := loadFileDiff(dir, diffReq{kind: k, path: p})
		all, _ := loadFileDiff(dir, diffReq{kind: k, path: p, full: true})
		if strings.Join(changed(few), "|") != strings.Join(changed(all), "|") || len(changed(all)) == 0 {
			t.Errorf("kind %d: %v vs %v", k, changed(few), changed(all))
		}
		if k == diffUnstaged && len(all.Lines) <= len(few.Lines) {
			t.Errorf("unstaged: whole file %d lines, changes %d", len(all.Lines), len(few.Lines))
		}
	}
}

func TestNoNewlineNumbers(t *testing.T) {
	dir := t.TempDir()
	run(t, dir, "init", "-q", "-b", "main")
	write(t, dir, "n.txt", "one\ntwo")
	run(t, dir, "add", "-A")
	commit(t, dir, "first")
	write(t, dir, "n.txt", "one\ntwo\nthree")
	run(t, dir, "add", "-A")
	commit(t, dir, "second")
	head := strings.TrimSpace(run(t, dir, "rev-parse", "HEAD"))
	res, err := loadFileDiff(dir, diffReq{kind: diffCommit, hash: head, path: "n.txt", full: true})
	if err != nil {
		t.Fatal(err)
	}
	v := buildRows(res, 60, false)
	var got []string
	for _, r := range v.rows {
		if r.kind == rowNote {
			got = append(got, "note")
			if r.old != 0 || r.new != 0 {
				t.Errorf("a note with numbers: %+v", r)
			}
		} else if r.old > 0 || r.new > 0 {
			got = append(got, fmt.Sprintf("%d/%d", r.old, r.new))
		}
	}
	// one(1/1), -two (2/0), note, +two (0/2), note... then +three (0/3), note
	if s := strings.Join(got, " "); s != "1/1 2/0 note 0/2 0/3 note" {
		t.Errorf("numbers %s\n%s", s, strings.Join(res.Lines, "\n"))
	}
}

func TestMergeFirstParentNumbers(t *testing.T) {
	dir := t.TempDir()
	run(t, dir, "init", "-q", "-b", "main")
	write(t, dir, "m.txt", "1\n2\n3\n")
	run(t, dir, "add", "-A")
	commit(t, dir, "base")
	run(t, dir, "checkout", "-q", "-b", "side")
	write(t, dir, "s.txt", "side\n")
	write(t, dir, "m.txt", "1\n2\n3\n4\n5\n")
	run(t, dir, "add", "-A")
	commit(t, dir, "side")
	run(t, dir, "checkout", "-q", "main")
	write(t, dir, "o.txt", "other\n")
	run(t, dir, "add", "-A")
	commit(t, dir, "other")
	run(t, dir, "merge", "-q", "--no-ff", "-m", "merge", "side")
	head := strings.TrimSpace(run(t, dir, "rev-parse", "HEAD"))
	res, err := loadFileDiff(dir, diffReq{kind: diffCommit, hash: head, path: "m.txt"})
	if err != nil {
		t.Fatal(err)
	}
	o, n := lineNumbers(res.Lines)
	var adds []int
	for i, l := range res.Lines {
		if strings.HasPrefix(l, "+4") || strings.HasPrefix(l, "+5") {
			adds = append(adds, n[i])
			if o[i] != 0 {
				t.Errorf("old number on an addition: %d", o[i])
			}
		}
	}
	if len(adds) != 2 || adds[0] != 4 || adds[1] != 5 {
		t.Errorf("added lines numbered %v\n%s", adds, strings.Join(res.Lines, "\n"))
	}
}

func TestToggleFull(t *testing.T) {
	m := readyModel(t, hunksRepo(t))
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 18})
	loadSelected(t, m)
	loadDiffNow(t, m)
	m.focus = focusDiff
	ly := m.layout()
	few := m.diff.res
	if !strings.Contains(ansi.Strip(m.View()), "· changes") {
		t.Error("no mode in the title")
	}
	_ = m.View()
	m.key("end")
	top := m.topLine(ly.diffW)
	if top < 2 {
		t.Fatalf("top line %d at offset %d", top, m.diff.offset)
	}
	cmd := m.key("f")
	if !m.diffFull || m.diff.res != nil || !m.diff.loading || cmd == nil {
		t.Fatalf("toggled: full %v res %v loading %v cmd %v", m.diffFull, m.diff.res != nil, m.diff.loading, cmd != nil)
	}
	drive(m, cmd)
	if m.diff.res == nil || len(m.diff.res.Lines) <= len(few.Lines) {
		t.Fatalf("whole file not loaded")
	}
	if !strings.Contains(ansi.Strip(m.View()), "· whole file") {
		t.Error("no mode in the title")
	}
	// scroll anchoring: the same line of the file is at the top
	if got := m.topLine(ly.diffW); got != top {
		t.Errorf("top line %d after toggling, was %d", got, top)
	}
	// ] [ jump between runs of changed lines in the one hunk
	v := m.diffView(ly.diffW)
	if len(v.hunks) != 1 || len(v.runs) != 2 {
		t.Fatalf("hunks %v runs %v", v.hunks, v.runs)
	}
	m.key("g")
	m.key("]")
	_ = m.View()
	want := min(v.runs[0], max(m.diff.rows-ly.diffH, 0))
	if m.diff.offset != want {
		t.Errorf("] -> %d, want %d (runs %v)", m.diff.offset, want, v.runs)
	}
	m.key("]")
	want = min(v.runs[1], max(m.diff.rows-ly.diffH, 0))
	if m.diff.offset != want {
		t.Errorf("] again -> %d, want %d", m.diff.offset, want)
	}
	m.key("[")
	if m.diff.offset != min(v.runs[0], max(m.diff.rows-ly.diffH, 0)) {
		t.Errorf("[ -> %d", m.diff.offset)
	}
	// the mode stays for the next file, and the other mode of this file is cached
	m.key("n")
	loadDiffNow(t, m)
	if !m.diffFull || m.diff.req.path != "b.txt" || !m.diff.req.full {
		t.Errorf("mode lost on n: %+v", m.diff.req)
	}
	m.key("p")
	if cmd := m.syncDiff(); cmd != nil || m.diff.res == nil {
		t.Error("whole file of a.txt not cached")
	}
	// back to the changes: cached, so at once, near the same line
	top = m.topLine(ly.diffW)
	if cmd := m.key("f"); cmd != nil || m.diff.res != few {
		t.Errorf("changes-only not served from the cache (cmd %v)", cmd != nil)
	}
	if m.diffFull || strings.Contains(ansi.Strip(m.View()), "· whole file") {
		t.Error("still whole file")
	}
	if got := m.topLine(ly.diffW); top > 0 && got < top-3 {
		t.Errorf("top line %d, was %d", got, top)
	}
}

func TestShowDiffModes(t *testing.T) {
	if os.Getenv("TGIT_SHOW") == "" {
		t.Skip("TGIT_SHOW=1 prints the screen")
	}
	m := readyModel(t, hunksRepo(t))
	m.Update(tea.WindowSizeMsg{Width: 110, Height: 30})
	loadSelected(t, m)
	loadDiffNow(t, m)
	m.focus = focusDiff
	t.Logf("changes only\n%s", m.View())
	drive(m, m.key("f"))
	_ = m.View()
	m.key("]")
	t.Logf("whole file\n%s", m.View())
}
