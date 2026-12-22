package main

// The working tree and the diff of one file: `git status` for the uncommitted changes, and
// `git show` / `git diff` for what one file changed.

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Status is the uncommitted changes: what is staged, what is changed but not staged, and the
// files git doesn't track. A file changed both in the index and in the work tree is in both of
// the first two lists.
type Status struct {
	Staged    []FileChange
	Unstaged  []FileChange
	Untracked []FileChange
}

// Count is the number of files with changes (a file in two lists counts once).
func (s *Status) Count() int {
	if s == nil {
		return 0
	}
	seen := map[string]bool{}
	for _, l := range [][]FileChange{s.Staged, s.Unstaged, s.Untracked} {
		for _, f := range l {
			seen[f.Path] = true
		}
	}
	return len(seen)
}

func (s *Status) empty() bool { return s.Count() == 0 }

// loadStatus runs git status. Untracked files are listed one by one (not as folders), so the
// tree can show them.
func loadStatus(root string) (*Status, error) {
	out, err := git(root, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return nil, err
	}
	return parseStatus(string(out)), nil
}

// parseStatus reads `status --porcelain=v1 -z`: "XY path" ended by NUL; for a rename or copy
// the old path follows as one more NUL-ended field. X is the index, Y the work tree.
func parseStatus(out string) *Status {
	st := &Status{}
	f := strings.Split(out, "\x00")
	for i := 0; i < len(f); i++ {
		e := f[i]
		if len(e) < 4 {
			continue
		}
		x, y, p := e[0], e[1], e[3:]
		old := ""
		if x == 'R' || x == 'C' || y == 'R' || y == 'C' {
			if i+1 < len(f) {
				old = f[i+1]
				i++
			}
		}
		switch {
		case x == '?' && y == '?':
			st.Untracked = append(st.Untracked, FileChange{Status: "?", Path: p})
			continue
		case x == '!' && y == '!':
			continue
		case x == 'U' || y == 'U' || (x == 'A' && y == 'A') || (x == 'D' && y == 'D'):
			st.Unstaged = append(st.Unstaged, FileChange{Status: "U", Path: p})
			continue
		}
		if x != ' ' {
			c := FileChange{Status: string(x), Path: p}
			if x == 'R' || x == 'C' {
				c.Old = old
			}
			st.Staged = append(st.Staged, c)
		}
		if y != ' ' {
			c := FileChange{Status: string(y), Path: p}
			if y == 'R' || y == 'C' {
				c.Old = old
			}
			st.Unstaged = append(st.Unstaged, c)
		}
	}
	for _, l := range [][]FileChange{st.Staged, st.Unstaged, st.Untracked} {
		sort.SliceStable(l, func(i, j int) bool { return l[i].Path < l[j].Path })
	}
	return st
}

// ---- the diff of one file ----

type diffKind int

const (
	diffCommit    diffKind = iota // a file of a commit, against its first parent
	diffStaged                    // index against HEAD
	diffUnstaged                  // work tree against the index
	diffUntracked                 // a new file: all of it is added
)

// diffReq says which file's diff to load.
type diffReq struct {
	kind diffKind
	hash string // for diffCommit
	path string
	old  string // the path before a rename
	full bool   // the whole file, not only the changes with their context
	ext  string // the external renderer's command (words joined by \x1f); "" for the built-in one
}

func (r diffReq) key() string {
	return fmt.Sprintf("%d\x00%s\x00%s\x00%s\x00%t\x00%s", r.kind, r.hash, r.path, r.old, r.full, r.ext)
}

// wip is whether the diff is of an uncommitted change (it can change under us).
func (r diffReq) wip() bool { return r.kind != diffCommit }

const (
	diffCap      = 1 << 20 // bytes of a diff that are loaded
	diffMaxLines = 40000   // and lines
	binaryNote   = "binary file"
	wholeFile    = "-U1000000"
)

// diffResult is the text of one file's diff, as lines.
type diffResult struct {
	Lines     []string
	Binary    bool
	Truncated bool
	Ext       []extLine // the lines as the external renderer drew them; nil for the built-in one
	Note      string    // why the built-in renderer was used though an external one was asked for
}

// loadFileDiff loads the diff of one file, drawn by the external renderer when the request names
// one and it works; else the result has the raw lines only, and a note if the renderer failed.
func loadFileDiff(root string, r diffReq) (*diffResult, error) {
	res, err := loadRawDiff(root, r)
	if err != nil || r.ext == "" || res.Binary || len(res.Lines) == 0 {
		return res, err
	}
	cmd := strings.Split(r.ext, "\x1f")
	ext, xerr := runExt(cmd, res.Lines)
	if xerr != nil {
		res.Note = strings.TrimSuffix(filepath.Base(cmd[0]), filepath.Ext(cmd[0])) + " failed"
		return res, nil
	}
	res.Ext = ext
	return res, nil
}

func loadRawDiff(root string, r diffReq) (*diffResult, error) {
	paths := []string{"--", r.path}
	if r.old != "" {
		paths = []string{"--", r.old, r.path}
	}
	var args []string
	ctx := "-U3"
	if r.full {
		ctx = wholeFile // more context than any file has lines: git shows all of it
	}
	switch r.kind {
	case diffCommit:
		args = append([]string{"show", "--format=", "--no-ext-diff", "--no-textconv", "-M", "--diff-merges=first-parent", ctx, "-p", r.hash}, paths...)
	case diffStaged:
		args = append([]string{"diff", "--cached", "--no-ext-diff", "--no-textconv", "-M", ctx}, paths...)
	case diffUnstaged:
		args = append([]string{"diff", "--no-ext-diff", "--no-textconv", ctx}, paths[:2]...)
	case diffUntracked:
		return untrackedDiff(root, r.path)
	}
	out, truncated, err := gitCapped(root, diffCap, args...)
	if err != nil {
		return nil, err
	}
	return parseDiff(string(out), truncated), nil
}

// parseDiff cleans git's diff output and cuts it into lines.
func parseDiff(out string, truncated bool) *diffResult {
	res := &diffResult{Truncated: truncated}
	text := clean(strings.ToValidUTF8(out, "\uFFFD"))
	text = strings.TrimRight(text, "\n")
	if text == "" {
		return res
	}
	lines := strings.Split(text, "\n")
	if len(lines) > diffMaxLines {
		lines, res.Truncated = lines[:diffMaxLines], true
	}
	if truncated && len(lines) > 0 { // the last line was probably cut
		lines = lines[:len(lines)-1]
	}
	for i, l := range lines {
		if strings.HasPrefix(l, "Binary files ") || l == "GIT binary patch" {
			res.Binary = true
			lines = append(lines[:i:i], binaryNote)
			break
		}
	}
	res.Lines = lines
	return res
}

// untrackedDiff shows a file git doesn't know as a diff that adds all of it.
func untrackedDiff(root, path string) (*diffResult, error) {
	full := filepath.Join(root, path)
	fi, err := os.Lstat(full)
	if err != nil {
		return nil, err
	}
	head := []string{"diff --git a/" + path + " b/" + path, "new file", "--- /dev/null", "+++ b/" + path}
	res := &diffResult{}
	switch {
	case fi.Mode()&os.ModeSymlink != 0:
		target, _ := os.Readlink(full)
		res.Lines = append(head, "@@ -0,0 +1 @@", "+"+clean(strings.ToValidUTF8(target, "\uFFFD")), "\\ symbolic link")
		return res, nil
	case fi.IsDir():
		res.Lines = append(head[:1:1], "folder (a repository inside this one?)")
		return res, nil
	}
	f, err := os.Open(full)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, diffCap+1))
	if err != nil {
		return nil, err
	}
	if len(data) > diffCap {
		data, res.Truncated = data[:diffCap], true
	}
	probe := data[:min(len(data), 8000)]
	if bytes.IndexByte(probe, 0) >= 0 {
		res.Binary = true
		res.Lines = append(head[:3:3], binaryNote)
		return res, nil
	}
	text := clean(strings.ToValidUTF8(string(data), "\uFFFD"))
	noEOL := text != "" && !strings.HasSuffix(text, "\n")
	text = strings.TrimSuffix(text, "\n")
	if text == "" && len(data) == 0 {
		res.Lines = head[:1:1]
		res.Lines = append(res.Lines, "new empty file")
		return res, nil
	}
	lines := strings.Split(text, "\n")
	if res.Truncated && len(lines) > 0 {
		lines = lines[:len(lines)-1]
	}
	if len(lines) > diffMaxLines {
		lines, res.Truncated = lines[:diffMaxLines], true
	}
	res.Lines = append(head, fmt.Sprintf("@@ -0,0 +1,%d @@", len(lines)))
	for _, l := range lines {
		res.Lines = append(res.Lines, "+"+l)
	}
	if noEOL && !res.Truncated {
		res.Lines = append(res.Lines, "\\ No newline at end of file")
	}
	return res, nil
}
